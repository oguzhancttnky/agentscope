// Package snapshot captures file content before/after edits in the blob store.
package snapshot

import (
	"os"

	"github.com/agentscope/collector/internal/redact"
	"github.com/agentscope/collector/internal/store"
)

// Capturer captures file snapshots into the blob store.
type Capturer struct {
	db *store.DB
}

// New returns a Capturer backed by db.
func New(db *store.DB) *Capturer {
	return &Capturer{db: db}
}

// CaptureFile reads path from disk and stores it as a blob, applying redaction
// if the path is sensitive. Returns the content hash.
func (c *Capturer) CaptureFile(path string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		// File may not exist (deleted). Return empty-string hash for callers.
		return "", err
	}
	return c.Store(path, content)
}

// Store stores already-read content, applying redaction. Returns hash.
func (c *Capturer) Store(path string, content []byte) (string, error) {
	redacted := false
	if redact.IsSensitivePath(path) {
		var changed bool
		content, changed = redact.Content(content)
		redacted = changed
	}
	return c.db.PutBlob(content, redacted)
}

// StoreRaw stores arbitrary bytes without path-based redaction (e.g. command output).
// Still runs content-level redaction to catch env vars echoed to stdout.
func (c *Capturer) StoreRaw(data []byte) (string, error) {
	out, redacted := redact.Content(data)
	return c.db.PutBlob(out, redacted)
}
