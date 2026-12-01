package ingest

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/tbvdm/sigtop/safestorage"
	"github.com/tbvdm/sigtop/signal"

	"github.com/crueber/cuimhne/internal/store"
)

// SignalSyncOptions configures a local Signal Desktop sync or Signal folder import.
type SignalSyncOptions struct {
	SignalDir  string
	BetaApp    bool
	SourceID   string
	Label      string
	SourceType string // "signal_desktop" | "imported_archive"
	OSPlatform string
	RawEncKey  *safestorage.RawEncryptionKey
}

// SyncSignalDesktop snapshots a Signal Desktop directory read-only, unlocks it
// in memory via sigtop's cross-platform safeStorage/SQLCipher logic, and merges
// all conversations, messages, and encrypted attachments into st idempotently.
func SyncSignalDesktop(st *store.Store, opts SignalSyncOptions, onProgress func(SyncProgress)) (SyncResult, error) {
	if st == nil {
		return SyncResult{}, errors.New("store is required")
	}
	dir := opts.SignalDir
	if dir == "" {
		dir = DefaultSignalDir(opts.BetaApp)
	}
	if dir == "" {
		return SyncResult{}, errors.New("could not determine Signal Desktop directory")
	}

	report := func(p SyncProgress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	report(SyncProgress{Stage: "Snapshotting Signal database (read-only)", Percent: 5})
	snapDir, cleanup, err := PrepareReadOnlySnapshot(dir)
	if err != nil {
		return SyncResult{}, err
	}
	defer cleanup()

	report(SyncProgress{Stage: "Unlocking Signal database", Percent: 15})
	sigCtx, err := signal.Open(opts.BetaApp, snapDir, opts.RawEncKey)
	if err != nil {
		return SyncResult{}, fmt.Errorf("open Signal Desktop snapshot: %w", err)
	}
	defer sigCtx.Close()

	sourceType := opts.SourceType
	if sourceType == "" {
		sourceType = "signal_desktop"
	}
	osPlatform := opts.OSPlatform
	if osPlatform == "" {
		osPlatform = CurrentOSPlatform()
	}
	label := opts.Label
	if label == "" {
		host, _ := os.Hostname()
		if host != "" {
			label = fmt.Sprintf("Signal Desktop (%s)", host)
		} else {
			label = "Local Signal Desktop"
		}
	}

	src, err := st.UpsertSource(store.Source{
		ID:         opts.SourceID,
		Label:      label,
		SourceType: sourceType,
		OSPlatform: osPlatform,
	})
	if err != nil {
		return SyncResult{}, fmt.Errorf("upsert source: %w", err)
	}

	convs, err := sigCtx.Conversations()
	if err != nil {
		return SyncResult{}, fmt.Errorf("read Signal conversations: %w", err)
	}

	result := SyncResult{
		SourceID: src.ID,
		Label:    src.Label,
	}

	contactCache := make(map[string]string) // canonical key -> store contact ID

	upsertRecipient := func(r *signal.Recipient, fallbackID string) (contactID, canonicalKey, displayTitle string, isGroup bool, err error) {
		if r == nil {
			key := fallbackID
			if key == "" {
				key = "unknown"
			}
			if cid, ok := contactCache[key]; ok {
				return cid, key, key, false, nil
			}
			c, err := st.UpsertContact(store.Contact{
				SignalUUID:  key,
				ProfileName: key,
			})
			if err != nil {
				return "", "", "", false, err
			}
			contactCache[key] = c.ID
			return c.ID, key, c.ProfileName, false, nil
		}

		isGroup = r.Type == signal.RecipientTypeGroup
		displayTitle = strings.TrimSpace(r.DisplayName())
		var phone string
		if isGroup {
			canonicalKey = "group:" + r.Group.ID
			if r.Group.ID == "" {
				canonicalKey = "group:" + fallbackID
			}
			if displayTitle == "" {
				displayTitle = r.Group.Name
			}
		} else {
			phone = r.Contact.Phone
			switch {
			case r.Contact.ACI != "":
				canonicalKey = "aci:" + strings.ToLower(r.Contact.ACI)
			case r.Contact.Phone != "":
				canonicalKey = "phone:" + r.Contact.Phone
			default:
				canonicalKey = "conv:" + fallbackID
			}
		}
		if displayTitle == "" {
			displayTitle = canonicalKey
		}

		if cid, ok := contactCache[canonicalKey]; ok {
			return cid, canonicalKey, displayTitle, isGroup, nil
		}

		var avatarSHA string
		if avtBytes, avtErr := readBestAvatar(sigCtx, r); avtErr == nil && len(avtBytes) > 0 {
			if sha, _, created, blobErr := st.PutBlob(avtBytes); blobErr == nil {
				avatarSHA = sha
				if created {
					result.BlobsStored++
				}
			}
		}

		c, err := st.UpsertContact(store.Contact{
			SignalUUID:   canonicalKey,
			PhoneE164:    phone,
			ProfileName:  displayTitle,
			IsGroup:      isGroup,
			AvatarSHA256: avatarSHA,
		})
		if err != nil {
			return "", "", "", false, err
		}
		contactCache[canonicalKey] = c.ID
		return c.ID, canonicalKey, displayTitle, isGroup, nil
	}

	const batchSize = 500
	totalConvs := len(convs)
	for idx := range convs {
		conv := &convs[idx]
		pct := 20
		if totalConvs > 0 {
			pct = 20 + (idx*75)/totalConvs
		}
		report(SyncProgress{
			Stage:            fmt.Sprintf("Syncing conversations (%d/%d)", idx+1, totalConvs),
			Conversations:    idx + 1,
			MessagesScanned:  result.MessagesScanned,
			MessagesImported: result.MessagesInserted,
			BlobsImported:    result.BlobsStored,
			Percent:          pct,
		})

		msgs, err := sigCtx.ConversationMessages(conv, signal.Interval{})
		if err != nil {
			return result, fmt.Errorf("read messages for conversation %s: %w", conv.ID, err)
		}
		if len(msgs) == 0 {
			continue
		}

		contactID, convKey, title, isGroup, err := upsertRecipient(conv.Recipient, conv.ID)
		if err != nil {
			return result, fmt.Errorf("upsert conversation contact: %w", err)
		}
		storeConvID, err := st.UpsertConversation("", contactID, title, isGroup)
		if err != nil {
			return result, fmt.Errorf("upsert conversation: %w", err)
		}

		batch := make([]store.IncomingMessage, 0, min(batchSize, len(msgs)))
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			ins, skip, err := st.InsertMessagesBatch(src.ID, batch)
			if err != nil {
				return err
			}
			result.MessagesInserted += ins
			result.MessagesSkipped += skip
			batch = batch[:0]
			return nil
		}

		for mi := range msgs {
			m := &msgs[mi]
			result.MessagesScanned++

			tsMs := m.TimeSent
			if tsMs <= 0 {
				tsMs = m.TimeRecv
			}
			if tsMs <= 0 {
				continue
			}

			isOutgoing := m.IsOutgoing()
			var senderID, senderKey string
			if isOutgoing {
				senderKey = "self"
			} else if m.Source != nil {
				sid, skey, _, _, err := upsertRecipient(m.Source, conv.ID)
				if err != nil {
					return result, err
				}
				senderID = sid
				senderKey = skey
			} else {
				senderID = contactID
				senderKey = convKey
			}

			body := strings.TrimSpace(m.Body.Text)
			var inAtts []store.IncomingAttachment
			for ai := range m.Attachments {
				att := &m.Attachments[ai]
				if att.Pending {
					continue
				}
				var buf bytes.Buffer
				if err := sigCtx.WriteAttachment(att, &buf); err != nil {
					// Skip missing/unreadable local attachment files without aborting text history.
					continue
				}
				if buf.Len() == 0 {
					continue
				}
				sha, sz, created, err := st.PutBlob(buf.Bytes())
				if err != nil {
					return result, fmt.Errorf("store encrypted attachment blob: %w", err)
				}
				if created {
					result.BlobsStored++
				}
				fname := strings.TrimSpace(att.FileName)
				if fname == "" {
					fname = defaultAttachmentName(att.ContentType, sha)
				}
				inAtts = append(inAtts, store.IncomingAttachment{
					FileName:  fname,
					MimeType:  att.ContentType,
					SizeBytes: sz,
					SHA256:    sha,
				})
			}

			if body == "" && len(inAtts) == 0 {
				continue
			}

			lt := time.UnixMilli(tsMs).Local()
			batch = append(batch, store.IncomingMessage{
				ConversationID:  storeConvID,
				ConversationKey: convKey,
				SenderID:        senderID,
				SenderKey:       senderKey,
				SentAtMs:        tsMs,
				LocalDate:       lt.Format("2006-01-02"),
				LocalHour:       lt.Hour(),
				IsOutgoing:      isOutgoing,
				Body:            body,
				DedupHash:       store.ComputeDedupHash(convKey, senderKey, tsMs, body),
				Attachments:     inAtts,
			})
			if len(batch) >= batchSize {
				if err := flush(); err != nil {
					return result, err
				}
			}
		}
		if err := flush(); err != nil {
			return result, err
		}
	}

	report(SyncProgress{
		Stage:            "Sync complete",
		Conversations:    totalConvs,
		MessagesScanned:  result.MessagesScanned,
		MessagesImported: result.MessagesInserted,
		BlobsImported:    result.BlobsStored,
		Percent:          100,
	})
	return result, nil
}

func readBestAvatar(sigCtx *signal.Context, r *signal.Recipient) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	if b, err := sigCtx.ReadAvatar(&r.Avatar); err == nil && len(b) > 0 {
		return b, nil
	}
	if b, err := sigCtx.ReadAvatar(&r.ProfileAvatar); err == nil && len(b) > 0 {
		return b, nil
	}
	return nil, nil
}

func defaultAttachmentName(mimeType, sha string) string {
	ext := ".bin"
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/jpeg", "image/jpg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	case "image/gif":
		ext = ".gif"
	case "application/pdf":
		ext = ".pdf"
	case "video/mp4":
		ext = ".mp4"
	case "audio/aac", "audio/mp4":
		ext = ".m4a"
	case "audio/ogg":
		ext = ".ogg"
	case "text/plain":
		ext = ".txt"
	}
	short := sha
	if len(short) > 12 {
		short = short[:12]
	}
	return "attachment_" + short + ext
}
