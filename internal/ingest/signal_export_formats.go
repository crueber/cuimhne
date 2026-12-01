package ingest

import (
	"bufio"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/crueber/cuimhne/internal/store"
)

const maxChatLineBytes = 4 * 1024 * 1024

// readLineBounded reads one newline-delimited line up to maxBytes. If a single line
// exceeds maxBytes, it drains the remainder of that line up to '\n' and returns
// oversized=true so callers skip only the offending line without aborting the file.
func readLineBounded(br *bufio.Reader, maxBytes int) (line string, oversized bool, err error) {
	var buf []byte
	for {
		chunk, isPrefix, rErr := br.ReadLine()
		if len(chunk) > 0 && !oversized {
			if len(buf)+len(chunk) > maxBytes {
				oversized = true
				buf = nil
			} else {
				buf = append(buf, chunk...)
			}
		}
		if rErr != nil {
			if rErr == io.EOF && (len(buf) > 0 || oversized) {
				return string(buf), oversized, nil
			}
			return "", oversized, rErr
		}
		if !isPrefix {
			return string(buf), oversized, nil
		}
	}
}

// Non-chat auxiliary files commonly found inside export directories that must be ignored.
var ignoredAuxFilenames = map[string]bool{
	"metadata.json":   true,
	"manifest.json":   true,
	"unique.json":     true,
	"description.txt": true,
	"results.txt":     true,
	"readme.txt":      true,
	"readme.md":       true,
	"license.txt":     true,
	"template.html":   true,
	"index.html":      true,
}

type parsedChatMessage struct {
	SenderName      string
	IsOutgoing      bool
	SentAtMs        int64
	Body            string
	AttachmentPaths []string // relative paths to media files if referenced
}

var (
	// Matches filenames like "Jane Doe (+15550101).txt", "Jane Doe (00000000-0000-4000-8000-000000000001).txt",
	// or bare/trailing-UUID filenames like "00000000-0000-4000-8000-000000000001.html" or "Alice_00000000-...md"
	// (never matching a UUID embedded mid-title).
	reFilePhone    = regexp.MustCompile(`\(\s*(\+\d{7,15})\s*\)`)
	reFileUUID     = regexp.MustCompile(`\(\s*([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\s*\)`)
	reFileBareUUID = regexp.MustCompile(`(?i)(?:^|[\s_-])([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$`)

	// Bracketed text/markdown lines:
	// [2026-10-14 10:14:00] Sarah Chen: Hello
	// [2026-10-14, 10:14] Sarah Chen: Hello
	reBracketedLine = regexp.MustCompile(`^\[(\d{4}-\d{2}-\d{2})[, T](\d{2}:\d{2}(?::\d{2})?)\]\s+([^:]+):\s*(.*)$`)

	// Dash-delimited text lines:
	// 2026-10-14 10:14:00 - Sarah Chen: Hello
	reDashLine = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})[, T](\d{2}:\d{2}(?::\d{2})?)\s*[-–]\s*([^:]+):\s*(.*)$`)

	// Cuimhne Markdown export:
	// ## 2026-10-14
	// **Sarah Chen** `10:14`: Hello
	reCuimhneMDDate = regexp.MustCompile(`^##\s+(\d{4}-\d{2}-\d{2})\s*$`)
	reCuimhneMDLine = regexp.MustCompile(`^\*\*(.+?)\*\*\s+\x60(\d{2}:\d{2}(?::\d{2})?)\x60:\s*(.*)$`)

	// Markdown inline media links: ![alt](media/foo.jpg) or [name](media/foo.pdf)
	reMDLink = regexp.MustCompile(`!?\[[^\]]*\]\(([^)]+)\)`)

	// HTML helpers (used on untrusted export files only to extract text content; never rendered as HTML).
	reHTMLDay     = regexp.MustCompile(`(?is)<div[^>]*class="[^"]*\b(?:day|date-divider)\b[^"]*"[^>]*>(.*?)</div>`)
	reHTMLMsgOpen = regexp.MustCompile(`(?is)<div[^>]*class="[^"]*\bmsg\b([^"]*)"[^>]*>`)
	reHTMLSender  = regexp.MustCompile(`(?is)<(?:div|span)[^>]*class="[^"]*\b(?:sender|name|author)\b[^"]*"[^>]*>(.*?)</(?:div|span)>`)
	reHTMLBody    = regexp.MustCompile(`(?is)<(?:div|span|p)[^>]*class="[^"]*\b(?:bubble|body|text)\b[^"]*"[^>]*>(.*?)</(?:div|span|p)>`)
	reHTMLTime    = regexp.MustCompile(`(?is)<(?:div|span|time)[^>]*class="[^"]*\b(?:ts|time|date)\b[^"]*"[^>]*>(.*?)</(?:div|span|time)>`)
	reHTMLHref    = regexp.MustCompile(`(?is)(?:href|src)="([^"]+)"`)
	reHTMLTags    = regexp.MustCompile(`<[^>]+>`)
	reDateISO     = regexp.MustCompile(`\b(\d{4}-\d{2}-\d{2})\b`)
	reTimeHM      = regexp.MustCompile(`\b(\d{1,2}:\d{2}(?::\d{2})?)\b`)
)

// parseContactMetaFromPath derives display name, canonical key, and optional phone/UUID
// from either a filename ("Sarah Chen (+15550101).txt") or parent chat folder ("Sarah Chen/chat.md").
func parseContactMetaFromPath(filePath string) (title, canonicalKey, phone string) {
	base := filepath.Base(filePath)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	lowStem := strings.ToLower(stem)

	// Per-conversation folder convention (e.g. "Sarah Chen/chat.md", "Sarah Chen/index.html", "Sarah Chen/data.json").
	if lowStem == "chat" || lowStem == "index" || lowStem == "data" || lowStem == "messages" {
		stem = filepath.Base(filepath.Dir(filePath))
	}

	var uuidStr string
	if m := reFileUUID.FindStringSubmatch(stem); len(m) == 2 {
		uuidStr = strings.ToLower(m[1])
		stem = strings.TrimSpace(reFileUUID.ReplaceAllString(stem, ""))
	} else if m := reFileBareUUID.FindStringSubmatch(stem); len(m) == 2 {
		uuidStr = strings.ToLower(m[1])
		stem = strings.Trim(strings.TrimSpace(reFileBareUUID.ReplaceAllString(stem, "")), " _-()")
	}
	if m := reFilePhone.FindStringSubmatch(stem); len(m) == 2 {
		phone = m[1]
		stem = strings.TrimSpace(reFilePhone.ReplaceAllString(stem, ""))
	}

	title = strings.TrimSpace(stem)
	if title == "" {
		if phone != "" {
			title = phone
		} else if uuidStr != "" {
			title = uuidStr
		} else {
			title = "Imported Conversation"
		}
	}

	canonicalKey = canonicalConvKey(uuidStr, phone, title)
	return title, canonicalKey, phone
}

// importMultiFormatExportDir scans an export directory (that does not contain main.jsonl)
// for .jsonl, .json, .md, .html, and .txt chat exports across root and immediate subdirectories,
// importing them all into one source with full dedup_hash deduplication.
func importMultiFormatExportDir(dst *store.Store, rootDir, label string, onProgress func(SyncProgress)) (SyncResult, error) {
	var files []string

	// Collect candidate files from root and depth-1 subdirectories (e.g., carderne/signal-export layout).
	addDir := func(dir string, allowIndexHTML bool) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			low := strings.ToLower(e.Name())
			if ignoredAuxFilenames[low] && !(allowIndexHTML && low == "index.html") {
				continue
			}
			ext := strings.ToLower(filepath.Ext(low))
			switch ext {
			case ".jsonl", ".json", ".md", ".html", ".htm", ".txt":
				files = append(files, filepath.Join(dir, e.Name()))
			}
		}
	}

	addDir(rootDir, false)
	if entries, err := os.ReadDir(rootDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			low := strings.ToLower(e.Name())
			if low == "files" || low == "media" || low == "sql" || low == "blobs" {
				continue
			}
			addDir(filepath.Join(rootDir, e.Name()), true)
		}
	}

	if len(files) == 0 {
		return SyncResult{}, fmt.Errorf("no supported Signal export files (.jsonl, .json, .md, .html, .txt) found in %q", rootDir)
	}

	// Sort structured formats before plaintext/HTML so richer metadata wins first and duplicates skip cleanly.
	extPriority := func(p string) int {
		switch strings.ToLower(filepath.Ext(p)) {
		case ".jsonl":
			return 0
		case ".json":
			return 1
		case ".md":
			return 2
		case ".html", ".htm":
			return 3
		default:
			return 4
		}
	}
	sort.Slice(files, func(i, j int) bool {
		pi, pj := extPriority(files[i]), extPriority(files[j])
		if pi != pj {
			return pi < pj
		}
		return files[i] < files[j]
	})

	srcRec, err := dst.UpsertSource(store.Source{
		Label:      label,
		SourceType: "imported_archive",
		OSPlatform: "unknown",
	})
	if err != nil {
		return SyncResult{}, err
	}

	totalRes := SyncResult{SourceID: srcRec.ID, Label: srcRec.Label}
	for i, filePath := range files {
		ext := strings.ToLower(filepath.Ext(filePath))
		var r SyncResult
		var impErr error
		switch ext {
		case ".jsonl":
			r, impErr = importSignalJSONL(dst, filePath, filepath.Dir(filePath), label, nil)
		case ".json":
			r, impErr = importGenericOrCuimhneJSON(dst, srcRec.ID, filePath, filepath.Dir(filePath))
		case ".md":
			r, impErr = importMarkdownChatFile(dst, srcRec.ID, filePath)
		case ".html", ".htm":
			r, impErr = importHTMLChatFile(dst, srcRec.ID, filePath)
		case ".txt":
			r, impErr = importTextChatFile(dst, srcRec.ID, filePath)
		}
		if impErr != nil {
			totalRes.FilesFailed++
			if len(totalRes.Warnings) < 20 {
				totalRes.Warnings = append(totalRes.Warnings, fmt.Sprintf("%s: %v", filepath.Base(filePath), impErr))
			}
			continue
		}
		totalRes.MessagesScanned += r.MessagesScanned
		totalRes.MessagesInserted += r.MessagesInserted
		totalRes.MessagesSkipped += r.MessagesSkipped
		totalRes.LinesSkipped += r.LinesSkipped
		totalRes.FilesFailed += r.FilesFailed
		if len(r.Warnings) > 0 && len(totalRes.Warnings) < 20 {
			rem := 20 - len(totalRes.Warnings)
			if len(r.Warnings) < rem {
				rem = len(r.Warnings)
			}
			totalRes.Warnings = append(totalRes.Warnings, r.Warnings[:rem]...)
		}
		totalRes.BlobsStored += r.BlobsStored

		if onProgress != nil {
			onProgress(SyncProgress{
				Stage:            fmt.Sprintf("Importing export files (%d/%d)", i+1, len(files)),
				Conversations:    i + 1,
				MessagesScanned:  totalRes.MessagesScanned,
				MessagesImported: totalRes.MessagesInserted,
				BlobsImported:    totalRes.BlobsStored,
				Percent:          ((i + 1) * 100) / len(files),
			})
		}
	}

	if totalRes.MessagesScanned == 0 {
		if len(totalRes.Warnings) > 0 {
			return totalRes, fmt.Errorf("no recognizable chat messages imported across %d files (%d failed: %s)", len(files), totalRes.FilesFailed, totalRes.Warnings[0])
		}
		return totalRes, fmt.Errorf("no recognizable chat messages found across %d files in %q", len(files), rootDir)
	}
	return totalRes, nil
}

func importGenericOrCuimhneJSON(dst *store.Store, sourceID, jsonPath, baseDir string) (SyncResult, error) {
	raw, err := readFileBounded(jsonPath, maxTextFileBytes)
	if err != nil {
		return SyncResult{}, err
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return SyncResult{}, nil
	}

	// Check if Cuimhne JSON export (schema_version: 1); avoid decoding the file twice.
	var probe struct {
		SchemaVersion int `json:"schema_version"`
	}
	if json.Unmarshal(raw, &probe) == nil && probe.SchemaVersion == 1 {
		return importCuimhneJSONBytes(dst, raw, baseDir, filepath.Base(jsonPath), nil)
	}

	// Generic / carderne/signal-export array of message objects.
	type genericMsg struct {
		Date        string     `json:"date"`
		Timestamp   flexUint64 `json:"timestamp"`
		SentAt      flexUint64 `json:"sent_at"`
		DateSent    flexUint64 `json:"dateSent"`
		Sender      string     `json:"sender"`
		Author      string     `json:"author"`
		Body        string     `json:"body"`
		Text        string     `json:"text"`
		IsOutgoing  bool       `json:"is_outgoing"`
		Type        string     `json:"type"`
		Attachments []string   `json:"attachments"`
	}
	var items []genericMsg
	if err := json.Unmarshal(raw, &items); err != nil {
		return SyncResult{}, err
	}

	var parsed []parsedChatMessage
	for _, it := range items {
		ts := int64(it.Timestamp)
		if ts == 0 {
			ts = int64(it.SentAt)
		}
		if ts == 0 {
			ts = int64(it.DateSent)
		}
		if ts == 0 && it.Date != "" {
			ts = parseFlexibleTimestamp(it.Date)
		}
		if ts <= 0 {
			continue
		}
		body := strings.TrimSpace(it.Body)
		if body == "" {
			body = strings.TrimSpace(it.Text)
		}
		sender := strings.TrimSpace(it.Sender)
		if sender == "" {
			sender = strings.TrimSpace(it.Author)
		}
		isOut := it.IsOutgoing || strings.EqualFold(it.Type, "outgoing") || isSelfLabel(sender)
		if body == "" && len(it.Attachments) == 0 {
			continue
		}
		parsed = append(parsed, parsedChatMessage{
			SenderName:      sender,
			IsOutgoing:      isOut,
			SentAtMs:        ts,
			Body:            body,
			AttachmentPaths: it.Attachments,
		})
	}
	return persistParsedChatMessages(dst, sourceID, jsonPath, parsed)
}

func importMarkdownChatFile(dst *store.Store, sourceID, mdPath string) (SyncResult, error) {
	f, err := os.Open(mdPath)
	if err != nil {
		return SyncResult{}, err
	}
	defer f.Close()

	var parsed []parsedChatMessage
	curDate := ""
	linesSkipped := 0
	br := bufio.NewReaderSize(f, 64*1024)

	for {
		rawLine, oversized, rErr := readLineBounded(br, maxChatLineBytes)
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return SyncResult{}, fmt.Errorf("read markdown export %q: %w", filepath.Base(mdPath), rErr)
		}
		if oversized {
			linesSkipped++
			continue
		}
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if m := reCuimhneMDDate.FindStringSubmatch(line); len(m) == 2 {
			curDate = m[1]
			continue
		}
		if m := reCuimhneMDLine.FindStringSubmatch(line); len(m) == 4 && curDate != "" {
			ts := parseDateAndTime(curDate, m[2])
			sender := strings.TrimSpace(m[1])
			body, atts := extractMDLinks(m[3])
			if ts > 0 && (body != "" || len(atts) > 0) {
				parsed = append(parsed, parsedChatMessage{
					SenderName:      sender,
					IsOutgoing:      isSelfLabel(sender),
					SentAtMs:        ts,
					Body:            body,
					AttachmentPaths: atts,
				})
			}
			continue
		}
		if m := reBracketedLine.FindStringSubmatch(line); len(m) == 5 {
			ts := parseDateAndTime(m[1], m[2])
			sender := strings.TrimSpace(m[3])
			body, atts := extractMDLinks(m[4])
			if ts > 0 && (body != "" || len(atts) > 0) {
				parsed = append(parsed, parsedChatMessage{
					SenderName:      sender,
					IsOutgoing:      isSelfLabel(sender),
					SentAtMs:        ts,
					Body:            body,
					AttachmentPaths: atts,
				})
			}
			continue
		}
		// Attachment continuation line in Cuimhne Markdown export ("- Attachment: [name](media/...)").
		if strings.HasPrefix(line, "- Attachment:") && len(parsed) > 0 {
			_, atts := extractMDLinks(line)
			if len(atts) > 0 {
				parsed[len(parsed)-1].AttachmentPaths = append(parsed[len(parsed)-1].AttachmentPaths, atts...)
			}
			continue
		}
		// Top-level Markdown title/divider headings are expected structure; anything else is counted as skipped.
		if strings.HasPrefix(line, "#") || line == "---" {
			continue
		}
		linesSkipped++
	}
	res, err := persistParsedChatMessages(dst, sourceID, mdPath, parsed)
	res.LinesSkipped += linesSkipped
	return res, err
}

func importTextChatFile(dst *store.Store, sourceID, txtPath string) (SyncResult, error) {
	f, err := os.Open(txtPath)
	if err != nil {
		return SyncResult{}, err
	}
	defer f.Close()

	var parsed []parsedChatMessage
	linesSkipped := 0
	br := bufio.NewReaderSize(f, 64*1024)

	// Supports:
	// 1) [YYYY-MM-DD HH:MM:SS] Sender: body  /  [YYYY-MM-DD, HH:MM] Sender: body
	// 2) YYYY-MM-DD HH:MM - Sender: body
	// 3) sigtop text export blocks:
	//    From: ...
	//    Sent: ...
	//    <body lines>
	var sigtopFrom string
	var sigtopSent int64
	var sigtopBody []string
	flushSigtop := func() {
		if sigtopSent > 0 {
			body := strings.TrimSpace(strings.Join(sigtopBody, "\n"))
			if body != "" {
				parsed = append(parsed, parsedChatMessage{
					SenderName: sigtopFrom,
					IsOutgoing: isSelfLabel(sigtopFrom),
					SentAtMs:   sigtopSent,
					Body:       body,
				})
			}
		}
		sigtopFrom = ""
		sigtopSent = 0
		sigtopBody = nil
	}

	for {
		line, oversized, rErr := readLineBounded(br, maxChatLineBytes)
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return SyncResult{}, fmt.Errorf("read text export %q: %w", filepath.Base(txtPath), rErr)
		}
		if oversized {
			linesSkipped++
			flushSigtop()
			continue
		}
		trimmed := strings.TrimSpace(line)

		if m := reBracketedLine.FindStringSubmatch(trimmed); len(m) == 5 {
			flushSigtop()
			ts := parseDateAndTime(m[1], m[2])
			sender := strings.TrimSpace(m[3])
			body := strings.TrimSpace(m[4])
			if ts > 0 && body != "" {
				parsed = append(parsed, parsedChatMessage{
					SenderName: sender,
					IsOutgoing: isSelfLabel(sender),
					SentAtMs:   ts,
					Body:       body,
				})
			}
			continue
		}
		if m := reDashLine.FindStringSubmatch(trimmed); len(m) == 5 {
			flushSigtop()
			ts := parseDateAndTime(m[1], m[2])
			sender := strings.TrimSpace(m[3])
			body := strings.TrimSpace(m[4])
			if ts > 0 && body != "" {
				parsed = append(parsed, parsedChatMessage{
					SenderName: sender,
					IsOutgoing: isSelfLabel(sender),
					SentAtMs:   ts,
					Body:       body,
				})
			}
			continue
		}

		// sigtop export-messages plain format
		if strings.HasPrefix(line, "From: ") {
			flushSigtop()
			sigtopFrom = strings.TrimSpace(strings.TrimPrefix(line, "From: "))
			continue
		}
		if strings.HasPrefix(line, "Sent: ") && sigtopFrom != "" {
			sigtopSent = parseFlexibleTimestamp(strings.TrimSpace(strings.TrimPrefix(line, "Sent: ")))
			continue
		}
		if strings.HasPrefix(line, "Conversation: ") || strings.HasPrefix(line, "Received: ") || strings.HasPrefix(line, "Type: ") {
			continue
		}
		if sigtopSent > 0 {
			if trimmed == "" && len(sigtopBody) > 0 {
				flushSigtop()
			} else if trimmed != "" {
				sigtopBody = append(sigtopBody, trimmed)
			}
			continue
		}
		if trimmed != "" {
			linesSkipped++
		}
	}
	flushSigtop()

	res, err := persistParsedChatMessages(dst, sourceID, txtPath, parsed)
	res.LinesSkipped += linesSkipped
	return res, err
}

func importHTMLChatFile(dst *store.Store, sourceID, htmlPath string) (SyncResult, error) {
	raw, err := readFileBounded(htmlPath, maxTextFileBytes)
	if err != nil {
		return SyncResult{}, err
	}
	doc := string(raw)

	// Split roughly by day dividers if present (matches Cuimhne HTML & signal-export HTML).
	dayMatches := reHTMLDay.FindAllStringSubmatchIndex(doc, -1)
	type segment struct {
		dayDate string
		chunk   string
	}
	var segments []segment
	if len(dayMatches) == 0 {
		segments = []segment{{dayDate: "", chunk: doc}}
	} else {
		for i, dm := range dayMatches {
			dayText := stripHTML(doc[dm[2]:dm[3]])
			iso := ""
			if m := reDateISO.FindStringSubmatch(dayText); len(m) == 2 {
				iso = m[1]
			}
			start := dm[1]
			end := len(doc)
			if i+1 < len(dayMatches) {
				end = dayMatches[i+1][0]
			}
			segments = append(segments, segment{dayDate: iso, chunk: doc[start:end]})
		}
	}

	var parsed []parsedChatMessage
	linesSkipped := 0
	for _, seg := range segments {
		// Find each <div class="msg ..."> block up to the next <div class="msg
		idxMatches := reHTMLMsgOpen.FindAllStringSubmatchIndex(seg.chunk, -1)
		for i, im := range idxMatches {
			clsTail := strings.ToLower(seg.chunk[im[2]:im[3]])
			isOut := strings.Contains(clsTail, "out") || strings.Contains(clsTail, "sent")
			start := im[1]
			end := len(seg.chunk)
			if i+1 < len(idxMatches) {
				end = idxMatches[i+1][0]
			}
			block := seg.chunk[start:end]

			var sender, body, timeText string
			if m := reHTMLSender.FindStringSubmatch(block); len(m) == 2 {
				sender = stripHTML(m[1])
			}
			if m := reHTMLBody.FindStringSubmatch(block); len(m) == 2 {
				body = stripHTML(m[1])
			}
			if m := reHTMLTime.FindStringSubmatch(block); len(m) == 2 {
				timeText = stripHTML(m[1])
			}

			var atts []string
			for _, hm := range reHTMLHref.FindAllStringSubmatch(block, -1) {
				if len(hm) == 2 && (strings.Contains(hm[1], "media/") || strings.Contains(hm[1], "files/")) {
					atts = append(atts, hm[1])
				}
			}

			ts := parseFlexibleTimestamp(timeText)
			if ts == 0 && seg.dayDate != "" {
				if tm := reTimeHM.FindStringSubmatch(timeText); len(tm) == 2 {
					ts = parseDateAndTime(seg.dayDate, tm[1])
				}
			}
			if ts <= 0 || (body == "" && len(atts) == 0) {
				linesSkipped++
				continue
			}
			if !isOut && isSelfLabel(sender) {
				isOut = true
			}
			parsed = append(parsed, parsedChatMessage{
				SenderName:      sender,
				IsOutgoing:      isOut,
				SentAtMs:        ts,
				Body:            body,
				AttachmentPaths: atts,
			})
		}
	}

	res, err := persistParsedChatMessages(dst, sourceID, htmlPath, parsed)
	res.LinesSkipped += linesSkipped
	return res, err
}

func persistParsedChatMessages(dst *store.Store, sourceID, filePath string, msgs []parsedChatMessage) (SyncResult, error) {
	if len(msgs) == 0 {
		return SyncResult{SourceID: sourceID}, nil
	}

	title, canonicalKey, phone := parseContactMetaFromPath(filePath)

	// Only classify a file export as a group when the canonical key explicitly marks a group
	// or >= 2 distinct non-self senders participate. Never guess from a single sender's name
	// vs filename (which misclassifies 1:1 DMs like "Bestie.html") and never absorb a DM into
	// an existing group by title alone.
	isGroup := strings.HasPrefix(canonicalKey, "group:")
	if !isGroup {
		nonSelfSenders := make(map[string]struct{})
		for _, m := range msgs {
			if m.IsOutgoing {
				continue
			}
			s := strings.ToLower(strings.TrimSpace(m.SenderName))
			if s != "" && !isSelfLabel(s) {
				nonSelfSenders[s] = struct{}{}
			}
		}
		if len(nonSelfSenders) >= 2 {
			isGroup = true
		}
	}

	// Avoid clobbering an existing human profile_name/title when the filename was a bare UUID only,
	// and never store a raw UUID as the human display title when no sender name is available.
	profileName := title
	convTitle := title
	if reBareUUID.MatchString(strings.ToLower(strings.TrimSpace(title))) {
		profileName = ""
		for _, m := range msgs {
			if !m.IsOutgoing && strings.TrimSpace(m.SenderName) != "" && !isSelfLabel(m.SenderName) {
				profileName = strings.TrimSpace(m.SenderName)
				break
			}
		}
		if profileName != "" {
			convTitle = profileName
		} else {
			convTitle = ""
		}
	}

	contact, err := dst.UpsertContact(store.Contact{
		SignalUUID:  canonicalKey,
		PhoneE164:   phone,
		ProfileName: profileName,
		IsGroup:     isGroup,
	})
	if err != nil {
		return SyncResult{}, err
	}
	convKey := contact.SignalUUID
	if convKey == "" {
		convKey = canonicalKey
	}
	if convTitle == "" {
		if contact.ProfileName != "" {
			convTitle = contact.ProfileName
		} else {
			convTitle = "Unknown Contact"
		}
	}
	convID, err := dst.UpsertConversation("", contact.ID, convTitle, contact.IsGroup)
	if err != nil {
		return SyncResult{}, err
	}

	baseDir := filepath.Dir(filePath)
	senderCache := make(map[string]store.Contact)

	res := SyncResult{SourceID: sourceID, Label: title}
	batch := make([]store.IncomingMessage, 0, len(msgs))

	for _, m := range msgs {
		res.MessagesScanned++
		var senderID, senderKey string
		if m.IsOutgoing {
			senderKey = "self"
		} else if isGroup && strings.TrimSpace(m.SenderName) != "" {
			sc, sErr := resolveGroupSender(dst, senderCache, m.SenderName)
			if sErr != nil {
				return res, sErr
			}
			senderID = sc.ID
			senderKey = sc.SignalUUID
		} else {
			senderID = contact.ID
			senderKey = convKey
		}

		var inAtts []store.IncomingAttachment
		for _, rel := range m.AttachmentPaths {
			resolved, cErr := resolveContainedFile(baseDir, rel)
			if cErr != nil {
				continue
			}
			data, rErr := readFileBounded(resolved, maxBlobBytes)
			if rErr != nil || len(data) == 0 {
				continue
			}
			sha, sz, created, putErr := dst.PutBlob(data)
			if putErr != nil {
				return res, putErr
			}
			if created {
				res.BlobsStored++
			}
			inAtts = append(inAtts, store.IncomingAttachment{
				FileName:  filepath.Base(resolved),
				MimeType:  mimeFromExt(filepath.Ext(resolved)),
				SizeBytes: sz,
				SHA256:    sha,
			})
		}

		lt := time.UnixMilli(m.SentAtMs).Local()
		body := strings.TrimSpace(m.Body)
		batch = append(batch, store.IncomingMessage{
			ConversationID:  convID,
			ConversationKey: convKey,
			SenderID:        senderID,
			SenderKey:       senderKey,
			SentAtMs:        m.SentAtMs,
			LocalDate:       lt.Format("2006-01-02"),
			LocalHour:       lt.Hour(),
			IsOutgoing:      m.IsOutgoing,
			Body:            body,
			DedupHash:       store.ComputeDedupHash(convKey, senderKey, m.SentAtMs, body),
			Attachments:     inAtts,
		})
	}

	ins, skip, err := dst.InsertMessagesBatch(sourceID, batch)
	if err != nil {
		return res, err
	}
	res.MessagesInserted = ins
	res.MessagesSkipped = skip
	return res, nil
}

func isSelfLabel(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	return low == "you" || low == "me" || low == "self"
}

func parseDateAndTime(dateISO, hm string) int64 {
	if len(hm) == 5 {
		hm += ":00"
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", dateISO+" "+hm, time.Local)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

func parseFlexibleTimestamp(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	layouts := []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02, 15:04:05",
		"2006-01-02, 15:04",
		"2006-01-02T15:04:05",
		"Mon, 02 Jan 2006 15:04:05 -0700",
		"Mon, 02 Jan 2006 15:04:05 MST",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

func extractMDLinks(text string) (string, []string) {
	var paths []string
	cleaned := reMDLink.ReplaceAllStringFunc(text, func(match string) string {
		sub := reMDLink.FindStringSubmatch(match)
		if len(sub) == 2 && (strings.Contains(sub[1], "media/") || strings.Contains(sub[1], "files/")) {
			paths = append(paths, sub[1])
			return ""
		}
		return match
	})
	return strings.TrimSpace(cleaned), paths
}

func stripHTML(s string) string {
	noTags := reHTMLTags.ReplaceAllString(s, " ")
	unescaped := html.UnescapeString(noTags)
	return strings.TrimSpace(strings.Join(strings.Fields(unescaped), " "))
}

func mimeFromExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".pdf":
		return "application/pdf"
	case ".mp4":
		return "video/mp4"
	case ".m4a", ".aac":
		return "audio/mp4"
	case ".ogg", ".oga", ".opus":
		return "audio/ogg"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".txt", ".csv":
		return "text/plain"
	default:
		return "application/octet-stream"
	}
}
