package export

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/crueber/cuimhne/internal/store"
)

var (
	windowsReservedNames = map[string]bool{
		"CON": true, "PRN": true, "AUX": true, "NUL": true,
		"COM1": true, "COM2": true, "COM3": true, "COM4": true,
		"COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
		"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true,
		"LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
	}

	reUUID     = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	rePhone    = regexp.MustCompile(`(?:\+\d(?:[\s().-]*\d){6,14}|\(\d{3}\)\s*\d{3}[-.\s]\d{4}|\b\d{3}[-.\s]\d{3}[-.\s]\d{4}\b)`)
	reEmail    = regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`)
	rePrefixID = regexp.MustCompile(`(?i)\b(?:phone|aci|pni|group):[^\s,;]+`)
	reMDRemote = regexp.MustCompile(`(?i)!\[([^\]]*)\]\(\s*((?:https?:)?//[^)\s]+)(?:\s+[^)]*)?\)`)
	reMDRefImg = regexp.MustCompile(`!\[([^\]]*)\]\[([^\]]*)\]`)
	reMDRefDef = regexp.MustCompile(`(?im)^([ \t]{0,3})\[([^\]]+)\]:[ \t]*<?((?:https?:)?//[^\s>]+)>?.*$`)
	reHTMLImg  = regexp.MustCompile(`(?i)<\s*img\b`)
)

// SanitizeFileName strips traversal components, control characters, OS-illegal
// characters, and Windows reserved device names so exported filenames are safe
// on Windows, macOS, and Linux.
func SanitizeFileName(raw string) string {
	// Normalize both POSIX and Windows separators before taking the basename.
	normalized := strings.ReplaceAll(raw, `\`, "/")
	base := normalized
	if idx := strings.LastIndex(normalized, "/"); idx >= 0 {
		base = normalized[idx+1:]
	}

	var b strings.Builder
	for _, r := range base {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			b.WriteByte('_')
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.TrimSpace(b.String())
	clean = strings.Trim(clean, ". ")
	if clean == "" || clean == "." || clean == ".." {
		clean = "file"
	}

	ext := filepath.Ext(clean)
	stem := strings.TrimSuffix(clean, ext)
	if windowsReservedNames[strings.ToUpper(stem)] {
		clean = "_" + clean
	}

	if len(clean) > 120 {
		if len(ext) > 0 && len(ext) < 20 {
			clean = truncateUTF8Bytes(stem, 120-len(ext)) + ext
		} else {
			clean = truncateUTF8Bytes(clean, 120)
		}
	}
	return clean
}

// truncateUTF8Bytes truncates s to at most maxBytes without splitting a multi-byte UTF-8 rune.
func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		if maxBytes <= 0 {
			return ""
		}
		return s
	}
	cut := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		cut = i
	}
	if cut == 0 {
		return "file"
	}
	return s[:cut]
}

// sanitizeMediaFileName strips traversal/OS-illegal characters AND any phone numbers,
// UUIDs, emails, or Signal prefix IDs from media attachment filenames regardless of RedactPII.
func sanitizeMediaFileName(raw string) string {
	clean := SanitizeFileName(raw)
	ext := filepath.Ext(clean)
	stem := strings.TrimSuffix(clean, ext)
	stem = rePrefixID.ReplaceAllString(stem, "")
	stem = reUUID.ReplaceAllString(stem, "")
	stem = reEmail.ReplaceAllString(stem, "")
	stem = rePhone.ReplaceAllString(stem, "")
	stem = strings.Trim(strings.TrimSpace(stem), "()-_ .")
	if stem == "" {
		stem = "media"
	}
	return SanitizeFileName(stem + ext)
}

// sanitizeSlug produces a clean filename stem for conversation pages that NEVER
// embeds raw phone numbers, emails, or UUIDs in exported filenames, and avoids
// Markdown link delimiters such as parentheses or brackets.
func sanitizeSlug(title, id string) string {
	stripped := rePrefixID.ReplaceAllString(title, "")
	stripped = reUUID.ReplaceAllString(stripped, "")
	stripped = reEmail.ReplaceAllString(stripped, "")
	stripped = rePhone.ReplaceAllString(stripped, "")
	stripped = strings.NewReplacer("(", "_", ")", "_", "[", "_", "]", "_").Replace(stripped)
	stripped = strings.Trim(strings.TrimSpace(stripped), "()-_ .")

	base := ""
	if stripped != "" {
		base = SanitizeFileName(stripped)
		base = strings.ReplaceAll(base, " ", "_")
	}
	if base == "" || base == "file" {
		base = "conversation"
	}

	suffix := id
	if len(suffix) > 10 {
		// Use the trailing random portion of ULIDs (not the leading 256ms timestamp bucket).
		suffix = suffix[len(suffix)-10:]
	}
	if suffix != "" {
		return base + "_" + SanitizeFileName(suffix)
	}
	return base
}

// allocateConversationSlugs assigns a guaranteed case-insensitively unique filename
// slug per conversation ID for an export run so same-title or nameless contacts created
// in the same millisecond can never overwrite each other.
func allocateConversationSlugs(convs []store.ConversationSummary) map[string]string {
	slugs := make(map[string]string, len(convs))
	used := make(map[string]int, len(convs))
	for _, c := range convs {
		if _, exists := slugs[c.ID]; exists {
			continue
		}
		cand := sanitizeSlug(c.Title, c.ID)
		key := strings.ToLower(cand)
		if count, taken := used[key]; taken {
			n := count + 1
			for {
				next := fmt.Sprintf("%s_%d", cand, n)
				nextKey := strings.ToLower(next)
				if _, exists := used[nextKey]; !exists {
					used[key] = n
					used[nextKey] = 1
					cand = next
					break
				}
				n++
			}
		} else {
			used[key] = 1
		}
		slugs[c.ID] = cand
	}
	return slugs
}

// sanitizeMarkdownBody prevents exported Markdown from triggering remote image loads
// (inline, protocol-relative, or reference-style) when opened in Markdown viewers and
// escapes inline HTML img tags.
func sanitizeMarkdownBody(body string) string {
	out := reMDRemote.ReplaceAllString(body, `\[remote image: $1\] ($2)`)
	out = reMDRefImg.ReplaceAllString(out, `\[image: $1\]`)
	out = reMDRefDef.ReplaceAllString(out, `$1\[remote ref $2\]: $3`)
	out = reHTMLImg.ReplaceAllString(out, "&lt;img")
	return out
}

// redactExportData pseudonymizes conversation titles, sender names, phone numbers,
// emails, UUIDs, and attachment filenames when the user enables optional PII redaction.
func redactExportData(convs []store.ConversationSummary, msgMap map[string][]store.Message) ([]store.ConversationSummary, map[string][]store.Message) {
	nameMap := make(map[string]string)
	contactIdx := 0
	groupIdx := 0

	aliasFor := func(raw string, isGroup bool) string {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.EqualFold(trimmed, "You") || strings.EqualFold(trimmed, "Unknown") {
			return trimmed
		}
		key := strings.ToLower(trimmed)
		if existing, ok := nameMap[key]; ok {
			return existing
		}
		var pseudo string
		if isGroup {
			groupIdx++
			pseudo = fmt.Sprintf("Group %d", groupIdx)
		} else {
			contactIdx++
			pseudo = fmt.Sprintf("Contact %d", contactIdx)
		}
		nameMap[key] = pseudo
		return pseudo
	}

	// Pass 1: register all conversation titles and sender names into deterministic pseudonyms.
	redactedConvs := make([]store.ConversationSummary, len(convs))
	for i, c := range convs {
		cp := c
		cp.Title = aliasFor(c.Title, c.IsGroup)
		cp.SignalUUID = "conv:" + c.ID
		redactedConvs[i] = cp
		for _, m := range msgMap[c.ID] {
			if !m.IsOutgoing && m.SenderName != "" {
				_ = aliasFor(m.SenderName, false)
			}
		}
	}

	redactText := func(s string) string {
		out := reEmail.ReplaceAllString(s, "[REDACTED-EMAIL]")
		out = reUUID.ReplaceAllString(out, "[REDACTED-ID]")
		out = rePhone.ReplaceAllString(out, "[REDACTED-PHONE]")
		return out
	}

	// Pass 2: clone and redact every message and attachment filename.
	redactedMsgs := make(map[string][]store.Message, len(msgMap))
	attCounter := 0
	for convID, list := range msgMap {
		cpList := make([]store.Message, len(list))
		for i, m := range list {
			cm := m
			if !cm.IsOutgoing {
				cm.SenderName = aliasFor(cm.SenderName, false)
			}
			cm.Body = redactText(cm.Body)
			if len(cm.Attachments) > 0 {
				cpAtts := make([]store.Attachment, len(cm.Attachments))
				for j, a := range cm.Attachments {
					attCounter++
					ext := filepath.Ext(SanitizeFileName(a.FileName))
					ca := a
					ca.FileName = fmt.Sprintf("attachment-%d%s", attCounter, ext)
					cpAtts[j] = ca
				}
				cm.Attachments = cpAtts
			}
			cpList[i] = cm
		}
		redactedMsgs[convID] = cpList
	}
	return redactedConvs, redactedMsgs
}
