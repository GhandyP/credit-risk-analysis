package adapters

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type impTestDoc struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type impTestRepeatReader struct {
	remaining int
}

func (r *impTestRepeatReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	n := len(p)
	if n > r.remaining {
		n = r.remaining
	}
	for i := 0; i < n; i++ {
		p[i] = 'a'
	}
	r.remaining -= n
	return n, nil
}

func TestReadAll(t *testing.T) {
	t.Run("nil source returns error", func(t *testing.T) {
		if _, err := ReadAll(nil); err == nil {
			t.Fatal("expected error for nil source")
		}
	})

	t.Run("file source reads existing file", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "sample.json")
		want := `{"id":"1","name":"ok"}`
		if err := os.WriteFile(path, []byte(want), 0o600); err != nil {
			t.Fatalf("write temp file: %v", err)
		}
		got, err := ReadAll(FileSource{Path: path})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(got) != want {
			t.Fatalf("got %q, want %q", string(got), want)
		}
	})

	t.Run("file source missing path returns wrapped error", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist.json")
		_, err := ReadAll(FileSource{Path: missing})
		if err == nil {
			t.Fatal("expected error for missing file")
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected error wrapping os.ErrNotExist, got %v", err)
		}
	})

	t.Run("reader source rejects nil reader", func(t *testing.T) {
		if _, err := ReadAll(ReaderSource{R: nil}); err == nil {
			t.Fatal("expected error for nil reader")
		}
	})

	t.Run("empty and whitespace inputs return error", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			input string
		}{
			{name: "empty", input: ""},
			{name: "whitespace only", input: " \t\r\n "},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := ReadAll(ReaderSource{R: strings.NewReader(tc.input)})
				if err == nil {
					t.Fatalf("expected error for %s input", tc.name)
				}
			})
		}
	})

	t.Run("input at exact limit succeeds", func(t *testing.T) {
		src := ReaderSource{R: &impTestRepeatReader{remaining: MaxInputBytes}}
		data, err := ReadAll(src)
		if err != nil {
			t.Fatalf("unexpected error at exact limit: %v", err)
		}
		if len(data) != MaxInputBytes {
			t.Fatalf("got len %d, want %d", len(data), MaxInputBytes)
		}
	})

	t.Run("oversize input returns clear limit error", func(t *testing.T) {
		src := ReaderSource{R: &impTestRepeatReader{remaining: MaxInputBytes + 1}}
		_, err := ReadAll(src)
		if err == nil {
			t.Fatal("expected error for oversize input")
		}
		if !strings.Contains(strings.ToLower(err.Error()), "exceed") {
			t.Fatalf("expected clear size-limit error, got %v", err)
		}
	})
}

func TestDecodeStrict(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    impTestDoc
		wantErr string
	}{
		{
			name:  "valid object",
			input: `{"id":"A1","name":"alpha"}`,
			want:  impTestDoc{ID: "A1", Name: "alpha"},
		},
		{
			name:  "valid object with surrounding whitespace",
			input: "  \n{\"id\":\"A2\",\"name\":\"beta\"}\n\t ",
			want:  impTestDoc{ID: "A2", Name: "beta"},
		},
		{
			name:    "empty input",
			input:   "   ",
			wantErr: "empty",
		},
		{
			name:    "unknown field rejected",
			input:   `{"id":"A3","name":"gamma","extra":true}`,
			wantErr: "unknown field",
		},
		{
			name:    "trailing garbage object rejected",
			input:   `{"id":"A4","name":"delta"}{"id":"A5"}`,
			wantErr: "trailing",
		},
		{
			name:    "trailing garbage token rejected",
			input:   `{"id":"A6","name":"epsilon"} garbage`,
			wantErr: "trailing",
		},
		{
			name:    "malformed json rejected",
			input:   `{"id":"A7"`,
			wantErr: "decode json",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got impTestDoc
			err := DecodeStrict([]byte(tc.input), &got)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErr)
				}
				if !strings.Contains(strings.ToLower(err.Error()), tc.wantErr) {
					t.Fatalf("expected error containing %q, got %q", tc.wantErr, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDecodeDocuments(t *testing.T) {
	tests := []struct {
		name       string
		wrapperKey string
		input      string
		want       []impTestDoc
		wantErr    string
	}{
		{
			name:       "single object",
			wrapperKey: "files",
			input:      `{"id":"1","name":"one"}`,
			want:       []impTestDoc{{ID: "1", Name: "one"}},
		},
		{
			name:       "array of objects",
			wrapperKey: "files",
			input:      `[{"id":"1","name":"one"},{"id":"2","name":"two"}]`,
			want:       []impTestDoc{{ID: "1", Name: "one"}, {ID: "2", Name: "two"}},
		},
		{
			name:       "wrapper object",
			wrapperKey: "files",
			input:      `{"files":[{"id":"1","name":"one"},{"id":"2","name":"two"}]}`,
			want:       []impTestDoc{{ID: "1", Name: "one"}, {ID: "2", Name: "two"}},
		},
		{
			name:       "empty array rejected",
			wrapperKey: "files",
			input:      `[]`,
			wantErr:    "empty",
		},
		{
			name:       "wrapper with empty array rejected",
			wrapperKey: "files",
			input:      `{"files":[]}`,
			wantErr:    "empty",
		},
		{
			name:       "wrapper with extra key rejected",
			wrapperKey: "files",
			input:      `{"files":[{"id":"1","name":"one"}],"extra":1}`,
			wantErr:    "unknown field",
		},
		{
			name:       "wrapper with non-array value rejected",
			wrapperKey: "files",
			input:      `{"files":{"id":"1","name":"one"}}`,
			wantErr:    "array",
		},
		{
			name:       "wrapper with null value rejected",
			wrapperKey: "files",
			input:      `{"files":null}`,
			wantErr:    "array",
		},
		{
			name:       "unknown field in single object rejected",
			wrapperKey: "files",
			input:      `{"id":"1","name":"one","extra":"nope"}`,
			wantErr:    "unknown field",
		},
		{
			name:       "unknown field in array element rejected",
			wrapperKey: "files",
			input:      `[{"id":"1","name":"one"},{"id":"2","name":"two","extra":true}]`,
			wantErr:    "unknown field",
		},
		{
			name:       "unknown field in wrapper element rejected",
			wrapperKey: "files",
			input:      `{"files":[{"id":"1","name":"one","extra":true}]}`,
			wantErr:    "unknown field",
		},
		{
			name:       "trailing garbage after array rejected",
			wrapperKey: "files",
			input:      `[{"id":"1","name":"one"}] []`,
			wantErr:    "trailing",
		},
		{
			name:       "trailing garbage after single object rejected",
			wrapperKey: "files",
			input:      `{"id":"1","name":"one"} {}`,
			wantErr:    "trailing",
		},
		{
			name:       "trailing garbage after wrapper rejected",
			wrapperKey: "files",
			input:      `{"files":[{"id":"1","name":"one"}]} 123`,
			wantErr:    "trailing",
		},
		{
			name:       "null item inside array rejected",
			wrapperKey: "files",
			input:      `[null]`,
			wantErr:    "object",
		},
		{
			name:       "empty input rejected",
			wrapperKey: "files",
			input:      "",
			wantErr:    "empty",
		},
		{
			name:       "scalar input rejected",
			wrapperKey: "files",
			input:      `"hello"`,
			wantErr:    "object or array",
		},
		{
			name:       "invalid unknown field fixture rejected",
			wrapperKey: "files",
			input:      string(bytes.TrimSpace(impTestReadFixture(t, "../testdata/invalid_unknown_field.json"))),
			wantErr:    "unknown field",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeDocuments[impTestDoc]([]byte(tc.input), tc.wrapperKey)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErr)
				}
				if !strings.Contains(strings.ToLower(err.Error()), tc.wantErr) {
					t.Fatalf("expected error containing %q, got %q", tc.wantErr, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func impTestReadFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return data
}
