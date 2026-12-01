// Package export writes scoped conversations, date ranges, and optionally
// decrypted attachments out of Cuimhne's encrypted store into portable
// .cuimhne encrypted bundles, offline HTML + Media, Markdown + Media, or JSON.
package export

// Format identifies one of Cuimhne's four supported export formats.
type Format string

const (
	FormatCuimhne  Format = "cuimhne"
	FormatHTML     Format = "html"
	FormatMarkdown Format = "markdown"
	FormatJSON     Format = "json"
)

// Request configures an export operation.
type Request struct {
	Scope              string `json:"scope"`              // "all" | "contact" | "date_range"
	ConversationID     string `json:"conversationId"`     // required for "contact", optional for "date_range"
	StartDate          string `json:"startDate"`          // optional YYYY-MM-DD (required for "date_range" unless EndDate set)
	EndDate            string `json:"endDate"`            // optional YYYY-MM-DD
	Format             Format `json:"format"`             // cuimhne | html | markdown | json
	IncludeAttachments bool   `json:"includeAttachments"` // copy/decrypt attachments
	RedactPII          bool   `json:"redactPII,omitempty"`
	DestinationDir     string `json:"destinationDir"`
	BundlePassphrase   string `json:"bundlePassphrase,omitempty"` // for .cuimhne export
}

// Estimate reports projected message/attachment counts and total bytes.
type Estimate struct {
	MessageCount        int   `json:"messageCount"`
	AttachmentCount     int   `json:"attachmentCount"`
	AttachmentSizeBytes int64 `json:"attachmentSizeBytes"`
}

// Result summarizes a completed export.
type Result struct {
	OutputPath        string `json:"outputPath"`
	Format            Format `json:"format"`
	MessageCount      int    `json:"messageCount"`
	AttachmentCount   int    `json:"attachmentCount"`
	TotalBytesWritten int64  `json:"totalBytesWritten"`
}
