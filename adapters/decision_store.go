package adapters

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// JSONLStore persists append-only JSONL lines at Path with restricted
// permissions (directory 0700, file 0600).
type JSONLStore struct {
	Path string
}

// ReadAll returns the full contents of Path. A missing file returns empty data
// and a nil error; other read failures are wrapped with path context.
func (s JSONLStore) ReadAll() ([]byte, error) {
	data, err := os.ReadFile(s.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []byte{}, nil
		}
		return nil, fmt.Errorf("read JSONL store %q: %w", s.Path, err)
	}
	return data, nil
}

// Append appends lines to Path without truncating, ensuring a trailing newline
// and creating parent directories with mode 0700 and the file with mode 0600.
// Empty input is a no-op.
func (s JSONLStore) Append(lines []byte) error {
	if len(lines) == 0 {
		return nil
	}
	dir := filepath.Dir(s.Path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create JSONL store directory %q: %w", dir, err)
		}
	}
	payload := lines
	if payload[len(payload)-1] != '\n' {
		buf := make([]byte, len(lines)+1)
		copy(buf, lines)
		buf[len(lines)] = '\n'
		payload = buf
	}
	f, err := os.OpenFile(s.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open JSONL store %q: %w", s.Path, err)
	}
	_, writeErr := f.Write(payload)
	closeErr := f.Close()
	if writeErr != nil {
		return fmt.Errorf("append JSONL store %q: %w", s.Path, writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close JSONL store %q: %w", s.Path, closeErr)
	}
	return nil
}
