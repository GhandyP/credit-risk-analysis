package adapters

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileReviewerSource(t *testing.T) {
	var _ ReviewerSource = FileReviewerSource{}

	t.Run("reads existing file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "reviewers.json")
		want := `{"reviewers":[{"id":"a1","authority":"analyst","active":true}]}`
		if err := os.WriteFile(path, []byte(want), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		rc, err := (FileReviewerSource{Path: path}).Open()
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer rc.Close()
		got, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("ReadAll: %v", err)
		}
		if string(got) != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("missing file wraps error with path", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing.json")
		_, err := (FileReviewerSource{Path: path}).Open()
		if err == nil {
			t.Fatal("expected error for missing file")
		}
		if !strings.Contains(err.Error(), path) {
			t.Fatalf("error %q must include path %q", err.Error(), path)
		}
	})

	t.Run("empty path rejected", func(t *testing.T) {
		_, err := (FileReviewerSource{}).Open()
		if err == nil {
			t.Fatal("expected error for empty path")
		}
	})
}
