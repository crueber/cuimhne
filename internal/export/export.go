package export

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/crueber/cuimhne/internal/store"
)

const (
	// BundleManifestVersion is the public versioned manifest for .cuimhne bundles.
	BundleManifestVersion = 1
	// JSONSchemaVersion is the public versioned schema for JSON exports.
	JSONSchemaVersion = 1
)

type bundleManifest struct {
	Version         int    `json:"version"`
	ExportedAt      string `json:"exported_at"`
	Scope           string `json:"scope"`
	MessageCount    int    `json:"message_count"`
	AttachmentCount int    `json:"attachment_count"`
}

type jsonExportDoc struct {
	SchemaVersion int                    `json:"schema_version"`
	ExportedAt    string                 `json:"exported_at"`
	Scope         string                 `json:"scope"`
	Conversations []jsonExportConv       `json:"conversations"`
	MediaManifest map[string]jsonMediaMD `json:"media_manifest,omitempty"`
}

type jsonMediaMD struct {
	RelPath   string `json:"rel_path"`
	FileName  string `json:"file_name"`
	MimeType  string `json:"mime_type"`
	SizeBytes int64  `json:"size_bytes"`
}

type jsonExportConv struct {
	ID       string          `json:"id"`
	Title    string          `json:"title"`
	IsGroup  bool            `json:"is_group"`
	Messages []jsonExportMsg `json:"messages"`
}

type jsonExportMsg struct {
	ID          int64           `json:"id"`
	SenderName  string          `json:"sender_name"`
	SentAtMs    int64           `json:"sent_at_ms"`
	SentAtISO   string          `json:"sent_at_iso"`
	LocalDate   string          `json:"local_date"`
	LocalHour   int             `json:"local_hour"`
	IsOutgoing  bool            `json:"is_outgoing"`
	Body        string          `json:"body"`
	DedupHash   string          `json:"dedup_hash"`
	Attachments []jsonExportAtt `json:"attachments,omitempty"`
}

type jsonExportAtt struct {
	FileName  string `json:"file_name"`
	MimeType  string `json:"mime_type"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
	RelPath   string `json:"rel_path,omitempty"`
}

func toFilter(req Request) (store.ExportFilter, error) {
	f := store.ExportFilter{}
	switch strings.TrimSpace(req.Scope) {
	case "contact":
		if strings.TrimSpace(req.ConversationID) == "" {
			return store.ExportFilter{}, errors.New("conversationId is required for contact-scoped export")
		}
		f.ConversationID = req.ConversationID
		f.StartDate = req.StartDate
		f.EndDate = req.EndDate
	case "date_range":
		if strings.TrimSpace(req.StartDate) == "" && strings.TrimSpace(req.EndDate) == "" {
			return store.ExportFilter{}, errors.New("startDate or endDate is required for date_range export")
		}
		f.ConversationID = req.ConversationID
		f.StartDate = req.StartDate
		f.EndDate = req.EndDate
	case "", "all":
		f.StartDate = req.StartDate
		f.EndDate = req.EndDate
	default:
		return store.ExportFilter{}, fmt.Errorf("unsupported export scope: %q", req.Scope)
	}
	return f, nil
}

// allocateUniqueOutputPath picks a non-colliding output path inside destDir so
// back-to-back exports within the same second never silently overwrite each other.
func allocateUniqueOutputPath(destDir, baseName, ext string) (string, error) {
	candidate := filepath.Join(destDir, baseName+ext)
	if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate, nil
	}
	for i := 2; i <= 10000; i++ {
		candidate = filepath.Join(destDir, fmt.Sprintf("%s-%d%s", baseName, i, ext))
		if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		}
	}
	return "", errors.New("could not allocate unique export output path")
}

// EstimateExport calculates projected message count, unique attachment count,
// and total decrypted attachment bytes for the requested scope.
func EstimateExport(st *store.Store, req Request) (Estimate, error) {
	if st == nil {
		return Estimate{}, errors.New("store is required")
	}
	filter, err := toFilter(req)
	if err != nil {
		return Estimate{}, err
	}
	convs, msgMap, err := st.QueryExportData(filter)
	if err != nil {
		return Estimate{}, err
	}
	est := Estimate{}
	seenSHA := make(map[string]bool)
	for _, c := range convs {
		msgs := msgMap[c.ID]
		est.MessageCount += len(msgs)
		for _, m := range msgs {
			for _, att := range m.Attachments {
				if !seenSHA[att.SHA256] {
					seenSHA[att.SHA256] = true
					est.AttachmentCount++
					est.AttachmentSizeBytes += att.SizeBytes
				}
			}
		}
	}
	return est, nil
}

// Run executes a scoped export from st into req.DestinationDir in the requested format.
func Run(st *store.Store, req Request) (Result, error) {
	if st == nil {
		return Result{}, errors.New("store is required")
	}
	if strings.TrimSpace(req.DestinationDir) == "" {
		return Result{}, errors.New("destination directory is required")
	}
	filter, err := toFilter(req)
	if err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(req.DestinationDir, 0o700); err != nil {
		return Result{}, fmt.Errorf("ensure destination dir: %w", err)
	}

	convs, msgMap, err := st.QueryExportData(filter)
	if err != nil {
		return Result{}, err
	}
	if req.RedactPII {
		convs, msgMap = redactExportData(convs, msgMap)
	}

	stamp := time.Now().UTC().Format("20060102-150405")
	switch req.Format {
	case FormatCuimhne:
		return exportCuimhneBundle(st, req, convs, msgMap, stamp)
	case FormatHTML:
		return exportHTML(st, req, convs, msgMap, stamp)
	case FormatMarkdown:
		return exportMarkdown(st, req, convs, msgMap, stamp)
	case FormatJSON:
		return exportJSON(st, req, convs, msgMap, stamp)
	default:
		return Result{}, fmt.Errorf("unsupported export format: %q", req.Format)
	}
}

func exportCuimhneBundle(st *store.Store, req Request, convs []store.ConversationSummary, msgMap map[string][]store.Message, stamp string) (Result, error) {
	if strings.TrimSpace(req.BundlePassphrase) == "" {
		return Result{}, errors.New("a passphrase is required to encrypt portable .cuimhne bundles")
	}

	tmpDir, err := os.MkdirTemp("", "cuimhne-export-bundle-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(tmpDir)
	_ = os.Chmod(tmpDir, 0o700)

	bundleVault, err := store.CreateVault(tmpDir, "Cuimhne Export", req.BundlePassphrase, nil)
	if err != nil {
		return Result{}, fmt.Errorf("create export bundle vault: %w", err)
	}

	srcRec, err := bundleVault.UpsertSource(store.Source{
		Label:      "Cuimhne Bundle Export",
		SourceType: "imported_archive",
		OSPlatform: "unknown",
	})
	if err != nil {
		_ = bundleVault.Close()
		return Result{}, err
	}

	totalMsgs := 0
	attBlobs := make(map[string]bool)
	senderCache := make(map[string]string)

	for _, c := range convs {
		convKey := strings.TrimSpace(c.SignalUUID)
		if convKey == "" {
			convKey = "conv:" + c.ID
		}
		contact, err := bundleVault.UpsertContact(store.Contact{
			SignalUUID:  convKey,
			ProfileName: c.Title,
			IsGroup:     c.IsGroup,
		})
		if err != nil {
			_ = bundleVault.Close()
			return Result{}, err
		}
		dstConvID, err := bundleVault.UpsertConversation("", contact.ID, c.Title, c.IsGroup)
		if err != nil {
			_ = bundleVault.Close()
			return Result{}, err
		}

		msgs := msgMap[c.ID]
		batch := make([]store.IncomingMessage, 0, len(msgs))
		for _, m := range msgs {
			var senderID string
			if !m.IsOutgoing && m.SenderName != "" {
				if id, ok := senderCache[m.SenderName]; ok {
					senderID = id
				} else {
					sc, err := bundleVault.UpsertContact(store.Contact{
						SignalUUID:  "sender:" + m.SenderName,
						ProfileName: m.SenderName,
					})
					if err != nil {
						_ = bundleVault.Close()
						return Result{}, err
					}
					senderCache[m.SenderName] = sc.ID
					senderID = sc.ID
				}
			}

			var inAtts []store.IncomingAttachment
			if req.IncludeAttachments {
				for _, att := range m.Attachments {
					raw, bErr := st.GetBlob(att.SHA256)
					if bErr != nil {
						continue
					}
					sha, sz, _, pErr := bundleVault.PutBlob(raw)
					if pErr != nil {
						_ = bundleVault.Close()
						return Result{}, pErr
					}
					attBlobs[sha] = true
					inAtts = append(inAtts, store.IncomingAttachment{
						FileName:   att.FileName,
						MimeType:   att.MimeType,
						SizeBytes:  sz,
						SHA256:     sha,
						Width:      att.Width,
						Height:     att.Height,
						DurationMs: att.DurationMs,
					})
				}
			}

			batch = append(batch, store.IncomingMessage{
				ConversationID:  dstConvID,
				ConversationKey: convKey,
				SenderID:        senderID,
				SenderKey:       m.SenderName,
				SentAtMs:        m.SentAtMs,
				LocalDate:       m.LocalDate,
				LocalHour:       m.LocalHour,
				IsOutgoing:      m.IsOutgoing,
				Body:            m.Body,
				DedupHash:       m.DedupHash,
				Attachments:     inAtts,
			})
		}

		ins, _, err := bundleVault.InsertMessagesBatch(srcRec.ID, batch)
		if err != nil {
			_ = bundleVault.Close()
			return Result{}, err
		}
		totalMsgs += ins
	}

	if err := bundleVault.Close(); err != nil {
		return Result{}, err
	}

	manifest := bundleManifest{
		Version:         BundleManifestVersion,
		ExportedAt:      time.Now().UTC().Format(time.RFC3339),
		Scope:           req.Scope,
		MessageCount:    totalMsgs,
		AttachmentCount: len(attBlobs),
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "manifest.json"), manifestBytes, 0o600); err != nil {
		return Result{}, err
	}

	outPath, err := allocateUniqueOutputPath(req.DestinationDir, fmt.Sprintf("cuimhne-export-%s", stamp), ".cuimhne")
	if err != nil {
		return Result{}, err
	}
	tmpOut, err := os.CreateTemp(req.DestinationDir, ".cuimhne-bundle-*.tmp")
	if err != nil {
		return Result{}, err
	}
	tmpOutPath := tmpOut.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpOutPath)
		}
	}()
	if err := tmpOut.Chmod(0o600); err != nil {
		_ = tmpOut.Close()
		return Result{}, err
	}
	zw := zip.NewWriter(tmpOut)

	walkErr := filepath.WalkDir(tmpDir, func(path string, d fs.DirEntry, wErr error) error {
		if wErr != nil || d.IsDir() {
			return wErr
		}
		// Skip transient WAL/SHM files after clean Close().
		name := d.Name()
		if strings.HasSuffix(name, "-wal") || strings.HasSuffix(name, "-shm") {
			return nil
		}
		rel, err := filepath.Rel(tmpDir, path)
		if err != nil {
			return err
		}
		w, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, f)
		_ = f.Close()
		return copyErr
	})
	closeZipErr := zw.Close()
	syncErr := tmpOut.Sync()
	closeFileErr := tmpOut.Close()
	if walkErr != nil {
		return Result{}, walkErr
	}
	if closeZipErr != nil {
		return Result{}, closeZipErr
	}
	if syncErr != nil {
		return Result{}, syncErr
	}
	if closeFileErr != nil {
		return Result{}, closeFileErr
	}
	if err := os.Rename(tmpOutPath, outPath); err != nil {
		return Result{}, err
	}
	committed = true

	fi, _ := os.Stat(outPath)
	var totalBytes int64
	if fi != nil {
		totalBytes = fi.Size()
	}
	return Result{
		OutputPath:        outPath,
		Format:            FormatCuimhne,
		MessageCount:      totalMsgs,
		AttachmentCount:   len(attBlobs),
		TotalBytesWritten: totalBytes,
	}, nil
}

// writeDecryptedMedia extracts unique referenced attachments into <outDir>/media/
// with strictly sanitized filenames and returns map[sha256]relativePath.
func writeDecryptedMedia(st *store.Store, outDir string, convs []store.ConversationSummary, msgMap map[string][]store.Message) (map[string]string, int64, error) {
	mediaDir := filepath.Join(outDir, "media")
	relPaths := make(map[string]string)
	var bytesWritten int64
	cleanMediaRoot := filepath.Clean(mediaDir) + string(os.PathSeparator)

	for _, c := range convs {
		for _, m := range msgMap[c.ID] {
			for _, att := range m.Attachments {
				if _, ok := relPaths[att.SHA256]; ok {
					continue
				}
				data, err := st.GetBlob(att.SHA256)
				if err != nil {
					continue
				}
				if err := os.MkdirAll(mediaDir, 0o700); err != nil {
					return nil, 0, err
				}
				shortSHA := att.SHA256
				if len(shortSHA) > 12 {
					shortSHA = shortSHA[:12]
				}
				safeName := shortSHA + "_" + sanitizeMediaFileName(att.FileName)
				target := filepath.Join(mediaDir, safeName)
				if !strings.HasPrefix(target, cleanMediaRoot) {
					return nil, 0, fmt.Errorf("sanitized attachment path escaped media directory: %q", safeName)
				}
				if err := os.WriteFile(target, data, 0o600); err != nil {
					return nil, 0, err
				}
				relPaths[att.SHA256] = "media/" + safeName
				bytesWritten += int64(len(data))
			}
		}
	}
	return relPaths, bytesWritten, nil
}

var htmlIndexTmpl = template.Must(template.New("index").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>Cuimhne Export Index</title>
<style>
body{background:#0F1117;color:#E6EDF3;font-family:system-ui,-apple-system,sans-serif;margin:0;padding:24px;}
main{max-width:860px;margin:0 auto;}
h1{font-size:22px;margin:0 0 8px;}
.meta{color:#8B949E;font-size:13px;margin-bottom:20px;}
ul{list-style:none;padding:0;margin:0;display:grid;gap:10px;}
li{background:#161B22;border:1px solid #2A313D;border-radius:10px;padding:14px 16px;display:flex;justify-content:space-between;align-items:center;}
a{color:#58A6FF;text-decoration:none;font-weight:600;}
a:hover{text-decoration:underline;}
.count{font-family:ui-monospace,monospace;color:#8B949E;font-size:13px;}
</style>
</head>
<body>
<main>
<h1>Cuimhne Chat Archive Export</h1>
<p class="meta">Exported {{.ExportedAt}} · {{.TotalMessages}} messages across {{len .Conversations}} conversations</p>
<ul>
{{range .Conversations}}
<li><a href="conversations/{{.Slug}}.html">{{.Title}}</a><span class="count">{{.MessageCount}} msgs</span></li>
{{end}}
</ul>
</main>
</body>
</html>
`))

var htmlConvTmpl = template.Must(template.New("conv").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>{{.Title}} — Cuimhne Export</title>
<style>
body{background:#0F1117;color:#E6EDF3;font-family:system-ui,-apple-system,sans-serif;margin:0;padding:24px;}
main{max-width:860px;margin:0 auto;}
header{display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid #2A313D;padding-bottom:12px;margin-bottom:20px;}
a{color:#58A6FF;text-decoration:none;}
.day{margin-top:20px;margin-bottom:10px;color:#8B949E;font-size:12px;text-transform:uppercase;letter-spacing:.06em;font-family:ui-monospace,monospace;}
.msg{margin-bottom:10px;display:flex;flex-direction:column;align-items:flex-start;}
.msg.out{align-items:flex-end;}
.sender{font-size:12px;color:#8B949E;margin-bottom:4px;}
.bubble{background:#161B22;border:1px solid #2A313D;border-radius:12px;padding:10px 14px;max-width:75%;white-space:pre-wrap;word-break:break-word;}
.msg.out .bubble{background:#3A76F0;border-color:#3A76F0;color:#FFFFFF;}
.ts{font-family:ui-monospace,monospace;font-size:11px;color:#8B949E;margin-top:4px;}
.att{margin-top:8px;padding:6px 10px;background:rgba(0,0,0,0.22);border-radius:8px;font-size:12px;}
.att a{color:#D2E5FF;}
</style>
</head>
<body>
<main>
<header>
  <h1>{{.Title}}</h1>
  <a href="../index.html">← All Conversations</a>
</header>
{{range .Groups}}
  <div class="day">{{.Date}}</div>
  {{range .Messages}}
  <div class="msg {{if .IsOutgoing}}out{{end}}">
    <div class="sender">{{.SenderName}}</div>
    <div class="bubble">{{.Body}}{{range .Attachments}}<div class="att">{{if .RelPath}}<a href="../{{.RelPath}}">{{.FileName}}</a>{{else}}{{.FileName}}{{end}}</div>{{end}}</div>
    <div class="ts">{{.TimeLabel}}</div>
  </div>
  {{end}}
{{end}}
</main>
</body>
</html>
`))

func exportHTML(st *store.Store, req Request, convs []store.ConversationSummary, msgMap map[string][]store.Message, stamp string) (Result, error) {
	finalDir, err := allocateUniqueOutputPath(req.DestinationDir, fmt.Sprintf("cuimhne-html-%s", stamp), "")
	if err != nil {
		return Result{}, err
	}
	outDir, err := os.MkdirTemp(req.DestinationDir, ".cuimhne-html-stage-*")
	if err != nil {
		return Result{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(outDir)
		}
	}()
	_ = os.Chmod(outDir, 0o700)
	convDir := filepath.Join(outDir, "conversations")
	if err := os.MkdirAll(convDir, 0o700); err != nil {
		return Result{}, err
	}

	var mediaMap map[string]string
	var totalBytes int64
	if req.IncludeAttachments {
		var err error
		mediaMap, totalBytes, err = writeDecryptedMedia(st, outDir, convs, msgMap)
		if err != nil {
			return Result{}, err
		}
	}

	type indexItem struct {
		Title        string
		Slug         string
		MessageCount int
	}
	type htmlAtt struct {
		FileName string
		RelPath  string
	}
	type htmlMsg struct {
		SenderName  string
		Body        string
		TimeLabel   string
		IsOutgoing  bool
		Attachments []htmlAtt
	}
	type dayGroup struct {
		Date     string
		Messages []htmlMsg
	}

	var idxItems []indexItem
	totalMsgs := 0
	slugs := allocateConversationSlugs(convs)

	for _, c := range convs {
		slug := slugs[c.ID]
		msgs := msgMap[c.ID]
		totalMsgs += len(msgs)
		idxItems = append(idxItems, indexItem{
			Title:        c.Title,
			Slug:         slug,
			MessageCount: len(msgs),
		})

		var groups []dayGroup
		for _, m := range msgs {
			if len(groups) == 0 || groups[len(groups)-1].Date != m.LocalDate {
				groups = append(groups, dayGroup{Date: m.LocalDate})
			}
			var atts []htmlAtt
			for _, a := range m.Attachments {
				atts = append(atts, htmlAtt{
					FileName: a.FileName,
					RelPath:  mediaMap[a.SHA256],
				})
			}
			groups[len(groups)-1].Messages = append(groups[len(groups)-1].Messages, htmlMsg{
				SenderName:  m.SenderName,
				Body:        m.Body,
				TimeLabel:   time.UnixMilli(m.SentAtMs).Local().Format("15:04"),
				IsOutgoing:  m.IsOutgoing,
				Attachments: atts,
			})
		}

		p := filepath.Join(convDir, slug+".html")
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
		if err != nil {
			return Result{}, err
		}
		err = htmlConvTmpl.Execute(f, map[string]any{
			"Title":  c.Title,
			"Groups": groups,
		})
		closeErr := f.Close()
		if err != nil {
			return Result{}, err
		}
		if closeErr != nil {
			return Result{}, closeErr
		}
		if fi, _ := os.Stat(p); fi != nil {
			totalBytes += fi.Size()
		}
	}

	idxPath := filepath.Join(outDir, "index.html")
	idxFile, err := os.OpenFile(idxPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return Result{}, err
	}
	err = htmlIndexTmpl.Execute(idxFile, map[string]any{
		"ExportedAt":    time.Now().UTC().Format(time.RFC3339),
		"TotalMessages": totalMsgs,
		"Conversations": idxItems,
	})
	closeErr := idxFile.Close()
	if err != nil {
		return Result{}, err
	}
	if closeErr != nil {
		return Result{}, closeErr
	}
	if fi, _ := os.Stat(idxPath); fi != nil {
		totalBytes += fi.Size()
	}

	if err := os.Rename(outDir, finalDir); err != nil {
		return Result{}, err
	}
	committed = true

	return Result{
		OutputPath:        finalDir,
		Format:            FormatHTML,
		MessageCount:      totalMsgs,
		AttachmentCount:   len(mediaMap),
		TotalBytesWritten: totalBytes,
	}, nil
}

func exportMarkdown(st *store.Store, req Request, convs []store.ConversationSummary, msgMap map[string][]store.Message, stamp string) (Result, error) {
	finalDir, err := allocateUniqueOutputPath(req.DestinationDir, fmt.Sprintf("cuimhne-markdown-%s", stamp), "")
	if err != nil {
		return Result{}, err
	}
	outDir, err := os.MkdirTemp(req.DestinationDir, ".cuimhne-md-stage-*")
	if err != nil {
		return Result{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(outDir)
		}
	}()
	_ = os.Chmod(outDir, 0o700)

	var mediaMap map[string]string
	var totalBytes int64
	if req.IncludeAttachments {
		var err error
		mediaMap, totalBytes, err = writeDecryptedMedia(st, outDir, convs, msgMap)
		if err != nil {
			return Result{}, err
		}
	}

	var readme strings.Builder
	readme.WriteString("# Cuimhne Chat Archive Export\n\n")
	totalMsgs := 0
	slugs := allocateConversationSlugs(convs)

	for _, c := range convs {
		slug := slugs[c.ID]
		msgs := msgMap[c.ID]
		totalMsgs += len(msgs)
		fmt.Fprintf(&readme, "- [%s](%s.md) (%d messages)\n", escapeMD(c.Title), slug, len(msgs))

		var md strings.Builder
		fmt.Fprintf(&md, "# %s\n\n", escapeMD(c.Title))
		curDate := ""
		for _, m := range msgs {
			if m.LocalDate != curDate {
				curDate = m.LocalDate
				fmt.Fprintf(&md, "\n## %s\n\n", curDate)
			}
			ts := time.UnixMilli(m.SentAtMs).Local().Format("15:04")
			fmt.Fprintf(&md, "**%s** `%s`: %s\n", escapeMD(m.SenderName), ts, sanitizeMarkdownBody(m.Body))
			for _, a := range m.Attachments {
				if rel := mediaMap[a.SHA256]; rel != "" {
					fmt.Fprintf(&md, "  - Attachment: [%s](%s)\n", escapeMD(a.FileName), rel)
				} else {
					fmt.Fprintf(&md, "  - Attachment: `%s`\n", a.FileName)
				}
			}
			md.WriteByte('\n')
		}

		p := filepath.Join(outDir, slug+".md")
		data := []byte(md.String())
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
		if err != nil {
			return Result{}, err
		}
		_, wErr := f.Write(data)
		cErr := f.Close()
		if wErr != nil {
			return Result{}, wErr
		}
		if cErr != nil {
			return Result{}, cErr
		}
		totalBytes += int64(len(data))
	}

	readmeBytes := []byte(readme.String())
	if err := os.WriteFile(filepath.Join(outDir, "README.md"), readmeBytes, 0o600); err != nil {
		return Result{}, err
	}
	totalBytes += int64(len(readmeBytes))

	if err := os.Rename(outDir, finalDir); err != nil {
		return Result{}, err
	}
	committed = true

	return Result{
		OutputPath:        finalDir,
		Format:            FormatMarkdown,
		MessageCount:      totalMsgs,
		AttachmentCount:   len(mediaMap),
		TotalBytesWritten: totalBytes,
	}, nil
}

func exportJSON(st *store.Store, req Request, convs []store.ConversationSummary, msgMap map[string][]store.Message, stamp string) (Result, error) {
	finalDir, err := allocateUniqueOutputPath(req.DestinationDir, fmt.Sprintf("cuimhne-json-%s", stamp), "")
	if err != nil {
		return Result{}, err
	}
	outDir, err := os.MkdirTemp(req.DestinationDir, ".cuimhne-json-stage-*")
	if err != nil {
		return Result{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(outDir)
		}
	}()
	_ = os.Chmod(outDir, 0o700)

	var mediaMap map[string]string
	var totalBytes int64
	if req.IncludeAttachments {
		var err error
		mediaMap, totalBytes, err = writeDecryptedMedia(st, outDir, convs, msgMap)
		if err != nil {
			return Result{}, err
		}
	}

	doc := jsonExportDoc{
		SchemaVersion: JSONSchemaVersion,
		ExportedAt:    time.Now().UTC().Format(time.RFC3339),
		Scope:         req.Scope,
		Conversations: make([]jsonExportConv, 0, len(convs)),
	}
	if len(mediaMap) > 0 {
		doc.MediaManifest = make(map[string]jsonMediaMD, len(mediaMap))
	}

	totalMsgs := 0
	for _, c := range convs {
		msgs := msgMap[c.ID]
		totalMsgs += len(msgs)
		jConv := jsonExportConv{
			ID:       c.ID,
			Title:    c.Title,
			IsGroup:  c.IsGroup,
			Messages: make([]jsonExportMsg, 0, len(msgs)),
		}
		for _, m := range msgs {
			var jAtts []jsonExportAtt
			for _, a := range m.Attachments {
				rel := mediaMap[a.SHA256]
				jAtts = append(jAtts, jsonExportAtt{
					FileName:  a.FileName,
					MimeType:  a.MimeType,
					SizeBytes: a.SizeBytes,
					SHA256:    a.SHA256,
					RelPath:   rel,
				})
				if rel != "" && doc.MediaManifest != nil {
					doc.MediaManifest[a.SHA256] = jsonMediaMD{
						RelPath:   rel,
						FileName:  a.FileName,
						MimeType:  a.MimeType,
						SizeBytes: a.SizeBytes,
					}
				}
			}
			jConv.Messages = append(jConv.Messages, jsonExportMsg{
				ID:          m.ID,
				SenderName:  m.SenderName,
				SentAtMs:    m.SentAtMs,
				SentAtISO:   time.UnixMilli(m.SentAtMs).UTC().Format(time.RFC3339),
				LocalDate:   m.LocalDate,
				LocalHour:   m.LocalHour,
				IsOutgoing:  m.IsOutgoing,
				Body:        m.Body,
				DedupHash:   m.DedupHash,
				Attachments: jAtts,
			})
		}
		doc.Conversations = append(doc.Conversations, jConv)
	}

	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return Result{}, err
	}
	raw = append(raw, '\n')
	jsonPath := filepath.Join(outDir, "export.json")
	if err := os.WriteFile(jsonPath, raw, 0o600); err != nil {
		return Result{}, err
	}
	totalBytes += int64(len(raw))

	if err := os.Rename(outDir, finalDir); err != nil {
		return Result{}, err
	}
	committed = true

	return Result{
		OutputPath:        finalDir,
		Format:            FormatJSON,
		MessageCount:      totalMsgs,
		AttachmentCount:   len(mediaMap),
		TotalBytesWritten: totalBytes,
	}, nil
}

func escapeMD(s string) string {
	r := strings.NewReplacer(
		`\`, `\\`,
		"[", `\[`,
		"]", `\]`,
		"(", `\(`,
		")", `\)`,
	)
	return r.Replace(s)
}
