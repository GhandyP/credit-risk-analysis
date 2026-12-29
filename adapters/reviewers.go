package adapters

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// ReviewerSource opens a serialized reviewer registry stream.
type ReviewerSource interface {
	Open() (io.ReadCloser, error)
}

// FileReviewerSource reads a reviewer registry from a local file path.
type FileReviewerSource struct {
	Path string
}

// Open opens the file at s.Path and wraps errors with path context.
func (s FileReviewerSource) Open() (io.ReadCloser, error) {
	if strings.TrimSpace(s.Path) == "" {
		return nil, fmt.Errorf("open reviewer registry: path is required")
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return nil, fmt.Errorf("open reviewer registry %q: %w", s.Path, err)
	}
	return f, nil
}
