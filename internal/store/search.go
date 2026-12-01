package store

import (
	"errors"
	"fmt"
	"strings"
)

type parsedSearch struct {
	terms     []string
	hasFile   bool
	hasLink   bool
	fromMe    bool
	startDate string
	endDate   string
}

// ParseSearchQuery parses structured tokens (has:file, has:link, from:me, after:YYYY-MM-DD, before:YYYY-MM-DD)
// and extracts safe FTS5 terms.
func parseSearchQuery(raw string, req SearchRequest) parsedSearch {
	p := parsedSearch{
		hasFile:   req.HasFile,
		hasLink:   req.HasLink,
		fromMe:    req.FromMe,
		startDate: req.StartDate,
		endDate:   req.EndDate,
	}

	// Tokenize respecting double quotes.
	var tokens []string
	var cur strings.Builder
	inQuote := false
	for _, r := range raw {
		switch r {
		case '"':
			inQuote = !inQuote
		case ' ', '\t', '\n':
			if inQuote {
				cur.WriteRune(r)
			} else if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}

	for _, tok := range tokens {
		low := strings.ToLower(tok)
		switch {
		case low == "has:file" || low == "has:attachment":
			p.hasFile = true
		case low == "has:link":
			p.hasLink = true
		case low == "from:me":
			p.fromMe = true
		case strings.HasPrefix(low, "after:") && len(tok) == 16:
			p.startDate = tok[6:]
		case strings.HasPrefix(low, "before:") && len(tok) == 17:
			p.endDate = tok[7:]
		default:
			clean := strings.TrimSpace(tok)
			if clean != "" {
				p.terms = append(p.terms, clean)
			}
		}
	}
	return p
}

// buildFTSMatchExpr wraps every user term in double quotes with prefix matching
// so arbitrary punctuation or FTS5 operators cannot trigger syntax errors.
func buildFTSMatchExpr(terms []string) string {
	quoted := make([]string, 0, len(terms))
	for _, t := range terms {
		escaped := strings.ReplaceAll(t, `"`, `""`)
		if strings.ContainsAny(escaped, " \t") {
			quoted = append(quoted, `"`+escaped+`"`)
		} else {
			quoted = append(quoted, `"`+escaped+`"*`)
		}
	}
	return strings.Join(quoted, " ")
}

// Search executes an FTS5 + attachment filename search and returns both the
// daily Hit Map density counts and paginated message hits.
func (s *Store) Search(req SearchRequest) (SearchResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return SearchResponse{}, errors.New("store is closed")
	}

	p := parseSearchQuery(req.Query, req)
	if req.Limit <= 0 || req.Limit > 500 {
		req.Limit = 100
	}
	if req.Offset < 0 {
		req.Offset = 0
	}

	resp := SearchResponse{
		Query:  req.Query,
		Terms:  p.terms,
		HitMap: make(map[string]int),
		Hits:   []SearchHit{},
	}
	if resp.Terms == nil {
		resp.Terms = []string{}
	}

	// Empty query with no filters returns empty result cleanly.
	if len(p.terms) == 0 && !p.hasFile && !p.hasLink && !p.fromMe && p.startDate == "" && p.endDate == "" {
		return resp, nil
	}

	var conds []string
	var args []any

	if len(p.terms) > 0 {
		ftsExpr := buildFTSMatchExpr(p.terms)
		// Match either FTS5 message body OR attachment filename.
		var attConds []string
		var attArgs []any
		for _, term := range p.terms {
			attConds = append(attConds, `LOWER(a.file_name) LIKE LOWER(?) ESCAPE '\'`)
			attArgs = append(attArgs, "%"+escapeLike(term)+"%")
		}
		conds = append(conds, fmt.Sprintf(
			"m.id IN (SELECT rowid FROM messages_fts WHERE messages_fts MATCH ? UNION SELECT a.message_id FROM attachments a WHERE %s)",
			strings.Join(attConds, " AND "),
		))
		args = append(args, ftsExpr)
		args = append(args, attArgs...)
	}

	if req.ConversationID != "" {
		conds = append(conds, "m.conversation_id = ?")
		args = append(args, req.ConversationID)
	}
	if p.hasFile {
		conds = append(conds, "EXISTS (SELECT 1 FROM attachments af WHERE af.message_id = m.id)")
	}
	if p.hasLink {
		conds = append(conds, "EXISTS (SELECT 1 FROM message_links ml WHERE ml.message_id = m.id)")
	}
	if p.fromMe {
		conds = append(conds, "m.is_outgoing = 1")
	}
	if p.startDate != "" {
		conds = append(conds, "m.local_date >= ?")
		args = append(args, p.startDate)
	}
	if p.endDate != "" {
		conds = append(conds, "m.local_date <= ?")
		args = append(args, p.endDate)
	}

	whereClause := "WHERE " + strings.Join(conds, " AND ")

	// Pass 1: Aggregate Hit Map by local_date + distinct contact count in one scan.
	hmQuery := fmt.Sprintf(`
		SELECT m.local_date, COUNT(*)
		FROM messages m
		%s
		GROUP BY m.local_date
		ORDER BY m.local_date ASC
	`, whereClause)
	hmStmt, _, err := s.db.Prepare(hmQuery)
	if err != nil {
		return SearchResponse{}, fmt.Errorf("prepare hit map: %w", err)
	}
	if err := bindStmt(hmStmt, args...); err != nil {
		return SearchResponse{}, err
	}
	for hmStmt.Step() {
		d := hmStmt.ColumnText(0)
		c := hmStmt.ColumnInt(1)
		resp.HitMap[d] = c
		resp.TotalMatches += c
		resp.MatchDays++
	}
	if err := hmStmt.Finalize(); err != nil {
		return SearchResponse{}, err
	}

	if resp.TotalMatches == 0 {
		return resp, nil
	}

	// Count distinct matched conversations for All Chats summary ("9 matches across 4 contacts, 6 days").
	mcQuery := fmt.Sprintf("SELECT COUNT(DISTINCT m.conversation_id) FROM messages m %s", whereClause)
	mcCount, err := s.querySingleInt64(mcQuery, args...)
	if err != nil {
		return SearchResponse{}, err
	}
	resp.MatchContacts = int(mcCount)

	// Pass 2: Fetch paginated hits newest-first.
	hitsQuery := fmt.Sprintf(`
		SELECT m.id, m.conversation_id, c.title,
		       COALESCE(NULLIF(ct.custom_alias, ''), NULLIF(ct.profile_name, ''), CASE WHEN m.is_outgoing = 1 THEN 'You' ELSE 'Unknown' END),
		       COALESCE(ct.avatar_sha256, ''),
		       m.sent_at_ms, m.local_date, m.is_outgoing, m.body
		FROM messages m
		JOIN conversations c ON c.id = m.conversation_id
		LEFT JOIN contacts ct ON ct.id = m.sender_id
		%s
		ORDER BY m.sent_at_ms DESC, m.id DESC
		LIMIT ? OFFSET ?
	`, whereClause)
	hitsStmt, _, err := s.db.Prepare(hitsQuery)
	if err != nil {
		return SearchResponse{}, fmt.Errorf("prepare search hits: %w", err)
	}
	hitArgs := make([]any, 0, len(args)+2)
	hitArgs = append(hitArgs, args...)
	hitArgs = append(hitArgs, req.Limit, req.Offset)
	if err := bindStmt(hitsStmt, hitArgs...); err != nil {
		return SearchResponse{}, err
	}

	var msgIDs []int64
	for hitsStmt.Step() {
		hit := SearchHit{
			MessageID:         hitsStmt.ColumnInt64(0),
			ConversationID:    hitsStmt.ColumnText(1),
			ConversationTitle: hitsStmt.ColumnText(2),
			SenderName:        hitsStmt.ColumnText(3),
			SenderAvatar:      hitsStmt.ColumnText(4),
			SentAtMs:          hitsStmt.ColumnInt64(5),
			LocalDate:         hitsStmt.ColumnText(6),
			IsOutgoing:        hitsStmt.ColumnInt(7) != 0,
			Body:              hitsStmt.ColumnText(8),
		}
		resp.Hits = append(resp.Hits, hit)
		msgIDs = append(msgIDs, hit.MessageID)
	}
	if err := hitsStmt.Finalize(); err != nil {
		return SearchResponse{}, err
	}

	attMap, err := s.loadAttachmentsByMessageIDsLocked(msgIDs)
	if err != nil {
		return SearchResponse{}, err
	}
	for i := range resp.Hits {
		if atts := attMap[resp.Hits[i].MessageID]; len(atts) > 0 {
			resp.Hits[i].Attachments = atts
		}
	}

	return resp, nil
}
