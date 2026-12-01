package ingest

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/crueber/cuimhne/internal/store"
)

// flexUint64 decodes protobuf3 JSON uint64 values whether serialized as strings ("1737900000000") or numbers.
type flexUint64 uint64

func (u *flexUint64) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*u = 0
		return nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	if s == "" {
		*u = 0
		return nil
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return err
	}
	*u = flexUint64(v)
	return nil
}

type signalJSONLFrame struct {
	// Line 0 BackupInfo header fields
	Version           string     `json:"version"`
	BackupTimeMs      flexUint64 `json:"backupTimeMs"`
	CurrentAppVersion string     `json:"currentAppVersion"`

	// Subsequent Frame oneof fields
	Account   *signalJSONLAccount   `json:"account"`
	Recipient *signalJSONLRecipient `json:"recipient"`
	Chat      *signalJSONLChat      `json:"chat"`
	ChatItem  *signalJSONLChatItem  `json:"chatItem"`
}

type signalJSONLAccount struct {
	GivenName  string `json:"givenName"`
	FamilyName string `json:"familyName"`
	Username   string `json:"username"`
}

type signalJSONLRecipient struct {
	ID             flexUint64          `json:"id"`
	Contact        *signalJSONLContact `json:"contact"`
	Group          *signalJSONLGroup   `json:"group"`
	Self           json.RawMessage     `json:"self"`
	ReleaseNotes   json.RawMessage     `json:"releaseNotes"`
	DeletedContact json.RawMessage     `json:"deletedContact"`
}

type signalJSONLName struct {
	Given  string `json:"given"`
	Family string `json:"family"`
}

type signalJSONLContact struct {
	ACI               string           `json:"aci"`
	PNI               string           `json:"pni"`
	Username          string           `json:"username"`
	E164              flexUint64       `json:"e164"`
	ProfileGivenName  string           `json:"profileGivenName"`
	ProfileFamilyName string           `json:"profileFamilyName"`
	Nickname          *signalJSONLName `json:"nickname"`
	SystemGivenName   string           `json:"systemGivenName"`
	SystemFamilyName  string           `json:"systemFamilyName"`
	SharedName        *signalJSONLName `json:"sharedName"`
}

type signalJSONLGroup struct {
	MasterKey string                    `json:"masterKey"`
	Snapshot  *signalJSONLGroupSnapshot `json:"snapshot"`
}

type signalJSONLGroupSnapshot struct {
	Title *struct {
		Title string `json:"title"`
	} `json:"title"`
}

type signalJSONLChat struct {
	ID          flexUint64 `json:"id"`
	RecipientID flexUint64 `json:"recipientId"`
}

type signalJSONLChatItem struct {
	ChatID                  flexUint64                   `json:"chatId"`
	AuthorID                flexUint64                   `json:"authorId"`
	DateSent                flexUint64                   `json:"dateSent"`
	Incoming                json.RawMessage              `json:"incoming"`
	Outgoing                json.RawMessage              `json:"outgoing"`
	StandardMessage         *signalJSONLStandardMessage  `json:"standardMessage"`
	DirectStoryReplyMessage *signalJSONLDirectStoryReply `json:"directStoryReplyMessage"`
	ContactMessage          *signalJSONLContactMessage   `json:"contactMessage"`
}

type signalJSONLText struct {
	Body string `json:"body"`
}

type signalJSONLStandardMessage struct {
	Text        *signalJSONLText        `json:"text"`
	Attachments []signalJSONLAttachment `json:"attachments"`
	LongText    *signalJSONLFilePointer `json:"longText"`
}

type signalJSONLDirectStoryReply struct {
	TextReply *struct {
		Text *signalJSONLText `json:"text"`
	} `json:"textReply"`
	Emoji string `json:"emoji"`
}

type signalJSONLContactMessage struct {
	Contact *struct {
		Name *struct {
			GivenName  string `json:"givenName"`
			FamilyName string `json:"familyName"`
		} `json:"name"`
	} `json:"contact"`
}

type signalJSONLAttachment struct {
	Pointer       *signalJSONLFilePointer `json:"pointer"`
	WasDownloaded *bool                   `json:"wasDownloaded"`
}

type signalJSONLFilePointer struct {
	ContentType          string                  `json:"contentType"`
	FileName             string                  `json:"fileName"`
	Width                int                     `json:"width"`
	Height               int                     `json:"height"`
	Caption              string                  `json:"caption"`
	AudioDurationSeconds float64                 `json:"audioDurationSeconds"`
	LocatorInfo          *signalJSONLLocatorInfo `json:"locatorInfo"`
}

type signalJSONLLocatorInfo struct {
	PlaintextHash   string     `json:"plaintextHash"`
	EncryptedDigest string     `json:"encryptedDigest"`
	Size            flexUint64 `json:"size"`
	LocalKey        string     `json:"localKey"`
}

type jsonlRecipientInfo struct {
	canonicalKey string
	phoneE164    string
	displayName  string
	isGroup      bool
	isSelf       bool
	storeID      string
	storeConvKey string
}

// importSignalJSONL streams Signal's native Backup.proto JSONL export (main.jsonl + files/)
// into Cuimhne's encrypted store with full idempotent deduplication against live Signal syncs.
func importSignalJSONL(dst *store.Store, jsonlPath, baseDir, label string, onProgress func(SyncProgress)) (SyncResult, error) {
	f, err := os.Open(jsonlPath)
	if err != nil {
		return SyncResult{}, fmt.Errorf("open Signal JSONL: %w", err)
	}
	defer f.Close()

	fi, _ := f.Stat()
	var totalFileBytes int64
	if fi != nil {
		totalFileBytes = fi.Size()
	}

	report := func(p SyncProgress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	srcRec, err := dst.UpsertSource(store.Source{
		Label:      label,
		SourceType: "imported_archive",
		OSPlatform: "unknown",
	})
	if err != nil {
		return SyncResult{}, fmt.Errorf("upsert source: %w", err)
	}

	res := SyncResult{
		SourceID: srcRec.ID,
		Label:    srcRec.Label,
	}

	recipients := make(map[uint64]*jsonlRecipientInfo)
	chatToRecipient := make(map[uint64]uint64)
	convStoreID := make(map[uint64]string)
	convKeyMap := make(map[uint64]string)

	// Lazy content-hash fallback index for files/ when filenames do not match plaintextHash directly.
	var hashFileIndex map[string]string
	buildHashFileIndex := func() map[string]string {
		if hashFileIndex != nil {
			return hashFileIndex
		}
		hashFileIndex = make(map[string]string)
		for _, sub := range []string{"files", "media"} {
			root := filepath.Join(baseDir, sub)
			if _, err := os.Stat(root); err != nil {
				continue
			}
			_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, wErr error) error {
				if wErr != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".") {
					return nil
				}
				if h, err := hashFileSHA256(p); err == nil {
					hashFileIndex[h] = p
				}
				return nil
			})
		}
		return hashFileIndex
	}

	findExportMediaFile := func(plaintextHashB64 string) string {
		if plaintextHashB64 == "" {
			return ""
		}
		rawHash, err := decodeBase64Flexible(plaintextHashB64)
		if err != nil || len(rawHash) == 0 {
			return ""
		}
		shaHex := hex.EncodeToString(rawHash)
		if len(shaHex) < 4 {
			return ""
		}
		checkCandidate := func(p string) string {
			safePath, err := verifyContainedPath(baseDir, p)
			if err != nil {
				return ""
			}
			return safePath
		}
		// 1. Direct Signal native export layout: files/<2hex>/<sha256-hex> or files/<2hex>/<sha256-hex>.<ext>
		filesPrefixDir := filepath.Join(baseDir, "files", shaHex[:2])
		if matches, err := filepath.Glob(filepath.Join(filesPrefixDir, shaHex+"*")); err == nil {
			for _, m := range matches {
				if okPath := checkCandidate(m); okPath != "" {
					return okPath
				}
			}
		}
		// 2. Fallback: files/<sha256-hex>* or media/<sha256-hex>*
		for _, sub := range []string{"files", "media"} {
			if matches, err := filepath.Glob(filepath.Join(baseDir, sub, shaHex+"*")); err == nil {
				for _, m := range matches {
					if okPath := checkCandidate(m); okPath != "" {
						return okPath
					}
				}
			}
		}
		// 3. Content-hash fallback scan (only executed if direct path lookup misses).
		idx := buildHashFileIndex()
		if p := idx[shaHex]; p != "" {
			return checkCandidate(p)
		}
		return ""
	}

	ensureRecipientContact := func(rec *jsonlRecipientInfo) (string, string, error) {
		if rec == nil {
			return "", "", nil
		}
		if rec.storeID != "" {
			return rec.storeID, rec.storeConvKey, nil
		}
		c, err := dst.UpsertContact(store.Contact{
			SignalUUID:  rec.canonicalKey,
			PhoneE164:   rec.phoneE164,
			ProfileName: rec.displayName,
			IsGroup:     rec.isGroup,
		})
		if err != nil {
			return "", "", err
		}
		rec.storeID = c.ID
		rec.storeConvKey = c.SignalUUID
		if rec.storeConvKey == "" {
			rec.storeConvKey = rec.canonicalKey
		}
		return rec.storeID, rec.storeConvKey, nil
	}

	ensureConversation := func(chatID uint64) (string, string, *jsonlRecipientInfo, error) {
		recID, ok := chatToRecipient[chatID]
		if !ok {
			return "", "", nil, nil
		}
		rec := recipients[recID]
		if rec == nil {
			return "", "", nil, nil
		}
		if cid, ok := convStoreID[chatID]; ok {
			return cid, convKeyMap[chatID], rec, nil
		}
		contactID, convKey, err := ensureRecipientContact(rec)
		if err != nil {
			return "", "", nil, err
		}
		title := rec.displayName
		if title == "" {
			title = convKey
		}
		cid, err := dst.UpsertConversation("", contactID, title, rec.isGroup)
		if err != nil {
			return "", "", nil, err
		}
		convStoreID[chatID] = cid
		convKeyMap[chatID] = convKey
		return cid, convKey, rec, nil
	}

	const batchSize = 500
	batch := make([]store.IncomingMessage, 0, batchSize)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		ins, skip, err := dst.InsertMessagesBatch(srcRec.ID, batch)
		if err != nil {
			return err
		}
		res.MessagesInserted += ins
		res.MessagesSkipped += skip
		batch = batch[:0]
		return nil
	}

	const maxJSONLLineBytes = 16 * 1024 * 1024 // up to 16 MiB per JSONL line
	br := bufio.NewReaderSize(f, 256*1024)

	var bytesRead int64
	lineNum := 0
	selfName := "Note to Self"

	report(SyncProgress{Stage: "Reading Signal main.jsonl", Percent: 5})

	for {
		lineStr, oversized, rErr := readLineBounded(br, maxJSONLLineBytes)
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return res, fmt.Errorf("scan Signal JSONL: %w", rErr)
		}
		lineNum++
		if oversized {
			res.LinesSkipped++
			continue
		}
		bytesRead += int64(len(lineStr)) + 1

		trimmed := strings.TrimSpace(lineStr)
		if trimmed == "" {
			continue
		}

		var frame signalJSONLFrame
		if err := json.Unmarshal([]byte(trimmed), &frame); err != nil {
			// Skip malformed lines without failing the entire multi-year archive.
			res.LinesSkipped++
			continue
		}

		if lineNum == 1 && frame.Version != "" && frame.Version != "1" {
			return res, fmt.Errorf("unsupported Signal JSONL backup version: %q", frame.Version)
		}

		if frame.Account != nil {
			if n := joinDisplayName(frame.Account.GivenName, frame.Account.FamilyName); n != "" {
				selfName = n
			}
			continue
		}

		if frame.Recipient != nil {
			rec := parseJSONLRecipient(frame.Recipient, selfName)
			if rec != nil {
				recipients[uint64(frame.Recipient.ID)] = rec
			}
			continue
		}

		if frame.Chat != nil {
			chatToRecipient[uint64(frame.Chat.ID)] = uint64(frame.Chat.RecipientID)
			continue
		}

		if frame.ChatItem == nil {
			continue
		}

		item := frame.ChatItem
		if item.DateSent == 0 {
			continue
		}
		isOutgoing := len(item.Outgoing) > 0 && string(item.Outgoing) != "null"
		isIncoming := len(item.Incoming) > 0 && string(item.Incoming) != "null"
		if !isOutgoing && !isIncoming {
			// Directionless update messages (group changes, call events, etc.) are skipped cleanly.
			continue
		}

		body, pointers := extractJSONLItemContent(item)
		if body == "" && len(pointers) == 0 {
			continue
		}

		storeConvID, convKey, convRec, err := ensureConversation(uint64(item.ChatID))
		if err != nil {
			return res, err
		}
		if storeConvID == "" {
			res.LinesSkipped++
			continue
		}

		res.MessagesScanned++

		var senderID, senderKey string
		if isOutgoing {
			senderKey = "self"
		} else {
			authorRec := recipients[uint64(item.AuthorID)]
			if authorRec == nil {
				authorRec = convRec
			}
			sid, skey, err := ensureRecipientContact(authorRec)
			if err != nil {
				return res, err
			}
			senderID = sid
			senderKey = skey
		}

		sentAtMs := int64(item.DateSent)
		lt := time.UnixMilli(sentAtMs).Local()

		var inAtts []store.IncomingAttachment
		for ai, ptr := range pointers {
			if ptr == nil || ptr.LocatorInfo == nil {
				continue
			}
			mediaPath := findExportMediaFile(ptr.LocatorInfo.PlaintextHash)
			if mediaPath == "" {
				continue
			}
			rawBytes, rErr := readFileBounded(mediaPath, maxBlobBytes)
			if rErr != nil || len(rawBytes) == 0 {
				continue
			}
			sha, sz, created, putErr := dst.PutBlob(rawBytes)
			if putErr != nil {
				return res, fmt.Errorf("store encrypted JSONL attachment: %w", putErr)
			}
			if created {
				res.BlobsStored++
			}
			fname := strings.TrimSpace(ptr.FileName)
			if fname == "" {
				ext := filepath.Ext(mediaPath)
				if ext == "" {
					ext = extFromMime(ptr.ContentType)
				}
				suffix := ""
				if ai > 0 {
					suffix = fmt.Sprintf("-%d", ai+1)
				}
				fname = fmt.Sprintf("signal-%s%s%s", lt.Format("2006-01-02-150405"), suffix, ext)
			}
			inAtts = append(inAtts, store.IncomingAttachment{
				FileName:   fname,
				MimeType:   ptr.ContentType,
				SizeBytes:  sz,
				SHA256:     sha,
				Width:      ptr.Width,
				Height:     ptr.Height,
				DurationMs: int64(ptr.AudioDurationSeconds * 1000),
			})
		}

		if body == "" && len(inAtts) == 0 {
			continue
		}

		batch = append(batch, store.IncomingMessage{
			ConversationID:  storeConvID,
			ConversationKey: convKey,
			SenderID:        senderID,
			SenderKey:       senderKey,
			SentAtMs:        sentAtMs,
			LocalDate:       lt.Format("2006-01-02"),
			LocalHour:       lt.Hour(),
			IsOutgoing:      isOutgoing,
			Body:            body,
			DedupHash:       store.ComputeDedupHash(convKey, senderKey, sentAtMs, body),
			Attachments:     inAtts,
		})

		if len(batch) >= batchSize {
			if err := flush(); err != nil {
				return res, err
			}
			pct := 15
			if totalFileBytes > 0 {
				pct = min(95, 10+int((bytesRead*85)/totalFileBytes))
			}
			report(SyncProgress{
				Stage:            fmt.Sprintf("Importing Signal JSONL (%d messages)", res.MessagesScanned),
				Conversations:    len(convStoreID),
				MessagesScanned:  res.MessagesScanned,
				MessagesImported: res.MessagesInserted,
				BlobsImported:    res.BlobsStored,
				Percent:          pct,
			})
		}
	}

	if err := flush(); err != nil {
		return res, err
	}

	report(SyncProgress{
		Stage:            "Signal JSONL import complete",
		Conversations:    len(convStoreID),
		MessagesScanned:  res.MessagesScanned,
		MessagesImported: res.MessagesInserted,
		BlobsImported:    res.BlobsStored,
		Percent:          100,
	})
	return res, nil
}

func parseJSONLRecipient(r *signalJSONLRecipient, selfName string) *jsonlRecipientInfo {
	if r == nil {
		return nil
	}
	if r.Contact != nil {
		c := r.Contact
		var phone string
		if c.E164 > 0 {
			phone = "+" + strconv.FormatUint(uint64(c.E164), 10)
		}
		aciUUID := decodeUUIDFromBase64OrString(c.ACI)
		var canonicalKey string
		switch {
		case aciUUID != "":
			canonicalKey = "aci:" + aciUUID
		case phone != "":
			canonicalKey = "phone:" + phone
		case c.Username != "":
			canonicalKey = "user:" + strings.ToLower(c.Username)
		default:
			canonicalKey = fmt.Sprintf("jsonl-recipient:%d", uint64(r.ID))
		}

		name := pickContactDisplayName(c, phone, aciUUID)
		return &jsonlRecipientInfo{
			canonicalKey: canonicalKey,
			phoneE164:    phone,
			displayName:  name,
			isGroup:      false,
		}
	}

	if r.Group != nil {
		g := r.Group
		title := ""
		if g.Snapshot != nil && g.Snapshot.Title != nil {
			title = strings.TrimSpace(g.Snapshot.Title.Title)
		}
		var key string
		if mk, err := decodeBase64Flexible(g.MasterKey); err == nil && len(mk) > 0 {
			sum := sha256.Sum256(mk)
			key = "group-mk:" + hex.EncodeToString(sum[:])
		} else {
			key = fmt.Sprintf("group-jsonl:%d", uint64(r.ID))
		}
		if title == "" {
			title = "Unnamed Group"
		}
		return &jsonlRecipientInfo{
			canonicalKey: key,
			displayName:  title,
			isGroup:      true,
		}
	}

	if len(r.Self) > 0 && string(r.Self) != "null" {
		name := "Note to Self"
		if selfName != "" && selfName != "Note to Self" {
			name = "Note to Self (" + selfName + ")"
		}
		return &jsonlRecipientInfo{
			canonicalKey: "self",
			displayName:  name,
			isSelf:       true,
		}
	}

	if len(r.ReleaseNotes) > 0 && string(r.ReleaseNotes) != "null" {
		return &jsonlRecipientInfo{
			canonicalKey: "release-notes",
			displayName:  "Signal",
		}
	}

	return nil
}

func extractJSONLItemContent(item *signalJSONLChatItem) (string, []*signalJSONLFilePointer) {
	if item.StandardMessage != nil {
		sm := item.StandardMessage
		var body string
		if sm.Text != nil {
			body = strings.TrimSpace(sm.Text.Body)
		}
		var ptrs []*signalJSONLFilePointer
		for i := range sm.Attachments {
			att := &sm.Attachments[i]
			if att.WasDownloaded != nil && !*att.WasDownloaded {
				continue
			}
			if att.Pointer != nil {
				ptrs = append(ptrs, att.Pointer)
				if body == "" && strings.TrimSpace(att.Pointer.Caption) != "" {
					body = strings.TrimSpace(att.Pointer.Caption)
				}
			}
		}
		if sm.LongText != nil {
			ptrs = append(ptrs, sm.LongText)
		}
		return body, ptrs
	}

	if item.DirectStoryReplyMessage != nil {
		ds := item.DirectStoryReplyMessage
		if ds.TextReply != nil && ds.TextReply.Text != nil {
			return strings.TrimSpace(ds.TextReply.Text.Body), nil
		}
		return strings.TrimSpace(ds.Emoji), nil
	}

	if item.ContactMessage != nil && item.ContactMessage.Contact != nil && item.ContactMessage.Contact.Name != nil {
		n := joinDisplayName(item.ContactMessage.Contact.Name.GivenName, item.ContactMessage.Contact.Name.FamilyName)
		if n != "" {
			return "[Shared Contact: " + n + "]", nil
		}
	}

	return "", nil
}

func pickContactDisplayName(c *signalJSONLContact, phone, aciUUID string) string {
	candidates := []string{
		func() string {
			if c.Nickname != nil {
				return joinDisplayName(c.Nickname.Given, c.Nickname.Family)
			}
			return ""
		}(),
		joinDisplayName(c.SystemGivenName, c.SystemFamilyName),
		joinDisplayName(c.ProfileGivenName, c.ProfileFamilyName),
		func() string {
			if c.SharedName != nil {
				return joinDisplayName(c.SharedName.Given, c.SharedName.Family)
			}
			return ""
		}(),
		strings.TrimSpace(c.Username),
		phone,
		aciUUID,
	}
	for _, cand := range candidates {
		if cand != "" {
			return cand
		}
	}
	return "Unknown Contact"
}

func joinDisplayName(given, family string) string {
	g := strings.TrimSpace(given)
	f := strings.TrimSpace(family)
	switch {
	case g != "" && f != "":
		return g + " " + f
	case g != "":
		return g
	default:
		return f
	}
}

func decodeBase64Flexible(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("empty base64")
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawURLEncoding.DecodeString(s)
}

func decodeUUIDFromBase64OrString(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Already hyphenated UUID string (36 chars)?
	if len(s) == 36 && s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-' {
		return strings.ToLower(s)
	}
	raw, err := decodeBase64Flexible(s)
	if err != nil || len(raw) != 16 {
		return ""
	}
	h := hex.EncodeToString(raw)
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
}

func hashFileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extFromMime(mimeType string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "application/pdf":
		return ".pdf"
	case "video/mp4":
		return ".mp4"
	case "audio/aac", "audio/mp4":
		return ".m4a"
	case "audio/ogg", "audio/opus":
		return ".ogg"
	case "text/plain":
		return ".txt"
	default:
		return ".bin"
	}
}
