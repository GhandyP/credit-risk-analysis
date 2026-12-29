package adapters

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestJSONLStore(t *testing.T) {
	t.Run("missing file reads empty with nil error", func(t *testing.T) {
		s := JSONLStore{Path: filepath.Join(t.TempDir(), "absent", "audit.jsonl")}
		got, err := s.ReadAll()
		if err != nil {
			t.Fatalf("ReadAll: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("got %q, want empty", got)
		}
	})

	t.Run("empty append is a no-op", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "never", "audit.jsonl")
		s := JSONLStore{Path: path}
		if err := s.Append(nil); err != nil {
			t.Fatalf("Append(nil): %v", err)
		}
		if err := s.Append([]byte{}); err != nil {
			t.Fatalf("Append(empty): %v", err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("empty Append must not create file, stat err = %v", err)
		}
	})

	t.Run("append twice without truncation and adds trailing newline", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "nested", "audit")
		path := filepath.Join(dir, "decisions.jsonl")
		s := JSONLStore{Path: path}

		first := []byte(`{"seq":1}`)
		if err := s.Append(first); err != nil {
			t.Fatalf("Append first: %v", err)
		}
		second := []byte("{\"seq\":2}\n")
		if err := s.Append(second); err != nil {
			t.Fatalf("Append second: %v", err)
		}
		got, err := s.ReadAll()
		if err != nil {
			t.Fatalf("ReadAll: %v", err)
		}
		want := "{\"seq\":1}\n{\"seq\":2}\n"
		if string(got) != want {
			t.Fatalf("ReadAll() = %q, want %q", got, want)
		}

		if runtime.GOOS != "windows" {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatalf("Stat file: %v", err)
			}
			if perm := info.Mode().Perm(); perm != 0o600 {
				t.Fatalf("file mode = %04o, want 0600", perm)
			}
			dirInfo, err := os.Stat(dir)
			if err != nil {
				t.Fatalf("Stat dir: %v", err)
			}
			if perm := dirInfo.Mode().Perm(); perm != 0o700 {
				t.Fatalf("dir mode = %04o, want 0700", perm)
			}
		}
	})

	t.Run("read error on directory wraps path", func(t *testing.T) {
		dir := t.TempDir()
		_, err := (JSONLStore{Path: dir}).ReadAll()
		if err == nil || !strings.Contains(err.Error(), dir) {
			t.Fatalf("err = %v, want containing %q", err, dir)
		}
	})

	t.Run("append error on directory wraps path", func(t *testing.T) {
		dir := t.TempDir()
		err := (JSONLStore{Path: dir}).Append([]byte(`{"seq":1}`))
		if err == nil || !strings.Contains(err.Error(), dir) {
			t.Fatalf("err = %v, want containing %q", err, dir)
		}
	})
}
