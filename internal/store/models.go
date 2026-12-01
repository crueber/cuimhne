package store

// VaultSummary describes a discovered encrypted Cuimhne vault on disk.
type VaultSummary struct {
	VaultID          string `json:"vaultId"`
	Name             string `json:"name"`
	Dir              string `json:"dir"`
	KeyMode          string `json:"keyMode"`
	MessageCountHint int    `json:"messageCountHint"`
}

// Source represents a local Signal Desktop installation or an imported archive.
type Source struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	SourceType   string `json:"sourceType"` // "signal_desktop" | "imported_archive"
	OSPlatform   string `json:"osPlatform"` // "windows" | "macos" | "linux" | "unknown"
	LastSyncedAt int64  `json:"lastSyncedAt"`
	MessageCount int    `json:"messageCount"`
}

// Contact represents a normalized person or group.
type Contact struct {
	ID           string `json:"id"`
	SignalUUID   string `json:"signalUuid,omitempty"`
	PhoneE164    string `json:"phoneE164,omitempty"`
	ProfileName  string `json:"profileName"`
	CustomAlias  string `json:"customAlias,omitempty"`
	IsGroup      bool   `json:"isGroup"`
	AvatarSHA256 string `json:"avatarSha256,omitempty"`
	CreatedAt    int64  `json:"createdAt"`
}

// ConversationSummary powers the Activity Atlas left sidebar.
type ConversationSummary struct {
	ID           string `json:"id"`
	ContactID    string `json:"contactId"`
	SignalUUID   string `json:"signalUuid,omitempty"`
	Title        string `json:"title"`
	IsGroup      bool   `json:"isGroup"`
	AvatarSHA256 string `json:"avatarSha256,omitempty"`
	FirstMsgAt   int64  `json:"firstMsgAt"`
	LastMsgAt    int64  `json:"lastMsgAt"`
	MessageCount int    `json:"messageCount"`
}

// Attachment represents an encrypted attachment metadata record.
type Attachment struct {
	ID         string `json:"id"`
	MessageID  int64  `json:"messageId"`
	FileName   string `json:"fileName"`
	MimeType   string `json:"mimeType"`
	SizeBytes  int64  `json:"sizeBytes"`
	SHA256     string `json:"sha256"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

// Message represents a canonical decrypted message returned to the UI or exporter.
type Message struct {
	ID             int64        `json:"id"`
	ConversationID string       `json:"conversationId"`
	SenderID       string       `json:"senderId,omitempty"`
	SenderName     string       `json:"senderName"`
	SenderAvatar   string       `json:"senderAvatar,omitempty"`
	SourceID       string       `json:"sourceId"`
	SentAtMs       int64        `json:"sentAtMs"`
	LocalDate      string       `json:"localDate"`
	LocalHour      int          `json:"localHour"`
	IsOutgoing     bool         `json:"isOutgoing"`
	Body           string       `json:"body"`
	QuoteMsgID     int64        `json:"quoteMsgId,omitempty"`
	DedupHash      string       `json:"dedupHash"`
	Attachments    []Attachment `json:"attachments,omitempty"`
}

// IncomingAttachment is the write DTO supplied during ingest or import.
type IncomingAttachment struct {
	FileName   string
	MimeType   string
	SizeBytes  int64
	SHA256     string
	Width      int
	Height     int
	DurationMs int64
}

// IncomingMessage is the write DTO supplied during ingest or import.
type IncomingMessage struct {
	ConversationID  string
	ConversationKey string
	SenderID        string
	SenderKey       string
	SentAtMs        int64
	LocalDate       string
	LocalHour       int
	IsOutgoing      bool
	Body            string
	QuoteMsgID      int64
	DedupHash       string
	Attachments     []IncomingAttachment
}

// HeatmapData holds 52-week daily message and full-text character counts for a
// contact (or all chats) in a year.
type HeatmapData struct {
	ConversationID string         `json:"conversationId"`
	Year           int            `json:"year"`
	Days           map[string]int `json:"days"`
	DayChars       map[string]int `json:"dayChars"`
	TotalMessages  int            `json:"totalMessages"`
	TotalChars     int            `json:"totalChars"`
	MaxDayCount    int            `json:"maxDayCount"`
	MaxDayChars    int            `json:"maxDayChars"`
}

// DayTranscript holds chronological messages and the 24-hour scrubber histogram
// for one day or a selected multi-day range (when EndDate > LocalDate).
type DayTranscript struct {
	ConversationID   string    `json:"conversationId"`
	LocalDate        string    `json:"localDate"`
	EndDate          string    `json:"endDate,omitempty"`
	TotalDayMessages int       `json:"totalDayMessages"`
	HourlyCounts     [24]int   `json:"hourlyCounts"`
	Messages         []Message `json:"messages"`
	AnchorMessageID  int64     `json:"anchorMessageId,omitempty"`
}

// SearchRequest configures an FTS5 search and Hit Map query.
type SearchRequest struct {
	Query          string `json:"query"`
	ConversationID string `json:"conversationId"` // empty means All Chats
	StartDate      string `json:"startDate"`      // optional YYYY-MM-DD
	EndDate        string `json:"endDate"`        // optional YYYY-MM-DD
	HasFile        bool   `json:"hasFile"`
	HasLink        bool   `json:"hasLink"`
	FromMe         bool   `json:"fromMe"`
	Limit          int    `json:"limit"`
	Offset         int    `json:"offset"`
}

// SearchHit represents one matched message in FTS5 search results.
type SearchHit struct {
	MessageID         int64        `json:"messageId"`
	ConversationID    string       `json:"conversationId"`
	ConversationTitle string       `json:"conversationTitle"`
	SenderName        string       `json:"senderName"`
	SenderAvatar      string       `json:"senderAvatar,omitempty"`
	SentAtMs          int64        `json:"sentAtMs"`
	LocalDate         string       `json:"localDate"`
	IsOutgoing        bool         `json:"isOutgoing"`
	Body              string       `json:"body"`
	Attachments       []Attachment `json:"attachments,omitempty"`
}

// SearchResponse contains both the Hit Map daily density counts and matched hits.
type SearchResponse struct {
	Query         string         `json:"query"`
	Terms         []string       `json:"terms"`
	HitMap        map[string]int `json:"hitMap"`
	TotalMatches  int            `json:"totalMatches"`
	MatchDays     int            `json:"matchDays"`
	MatchContacts int            `json:"matchContacts"`
	Hits          []SearchHit    `json:"hits"`
}

// MediaRequest filters the Media & Files or Links view.
type MediaRequest struct {
	ConversationID string `json:"conversationId"` // empty means All Chats
	StartDate      string `json:"startDate"`
	EndDate        string `json:"endDate"`
	Limit          int    `json:"limit"`
	Offset         int    `json:"offset"`
}

// MediaItem is one attachment entry in the month-grouped Media & Files gallery.
type MediaItem struct {
	Attachment
	ConversationID    string `json:"conversationId"`
	ConversationTitle string `json:"conversationTitle"`
	SenderName        string `json:"senderName"`
	SentAtMs          int64  `json:"sentAtMs"`
	LocalDate         string `json:"localDate"`
	YearMonth         string `json:"yearMonth"` // YYYY-MM
}

// LinkItem is one extracted URL entry in the Links tab.
type LinkItem struct {
	MessageID         int64  `json:"messageId"`
	ConversationID    string `json:"conversationId"`
	ConversationTitle string `json:"conversationTitle"`
	SenderName        string `json:"senderName"`
	SentAtMs          int64  `json:"sentAtMs"`
	LocalDate         string `json:"localDate"`
	YearMonth         string `json:"yearMonth"`
	URL               string `json:"url"`
	Snippet           string `json:"snippet"`
}

// ExportFilter narrows messages exported from the store.
type ExportFilter struct {
	ConversationID string
	StartDate      string
	EndDate        string
}
