package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GhandyP/credit-risk-analysis/adapters"
)

func impTestMarshalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	return string(b)
}

func TestLoadCreditFiles(t *testing.T) {
	cfA := impTestValidCreditFile("CF-0065-001", "SUBJ-0065-A")
	cfB := impTestValidCreditFile("CF-0065-002", "SUBJ-0065-B")

	tests := []struct {
		name      string
		input     string
		wantIDs   []string
		wantErr   string
		wantPII   bool
		noEchoVal string
	}{
		{
			name:    "single object",
			input:   impTestMarshalJSON(t, cfA),
			wantIDs: []string{"CF-0065-001"},
		},
		{
			name:    "array sorted by fileId",
			input:   impTestMarshalJSON(t, []CreditFile{cfB, cfA}),
			wantIDs: []string{"CF-0065-001", "CF-0065-002"},
		},
		{
			name:    "wrapper object sorted by fileId",
			input:   impTestMarshalJSON(t, map[string]any{"files": []CreditFile{cfB, cfA}}),
			wantIDs: []string{"CF-0065-001", "CF-0065-002"},
		},
		{
			name:    "duplicate fileId rejected",
			input:   impTestMarshalJSON(t, []CreditFile{cfA, cfA}),
			wantErr: "duplicate fileId",
		},
		{
			name: "invalid structure wraps index and fileId",
			input: func() string {
				bad := impTestValidCreditFile("CF-BAD-099", "SUBJ-0065-C")
				bad.Currency = "us"
				return impTestMarshalJSON(t, []CreditFile{cfA, bad})
			}(),
			wantErr: "credit file[1] (fileId=CF-BAD-099)",
		},
		{
			name: "protected data in second file returns ProtectedDataError with no partial results",
			input: func() string {
				dirty := impTestValidCreditFile("CF-DIRTY-002", "SUBJ-0065-D")
				dirty.Evidence[0].Description = "contact john.smith@example.com"
				return impTestMarshalJSON(t, []CreditFile{cfA, dirty})
			}(),
			wantPII:   true,
			noEchoVal: "john.smith@example.com",
		},
		{
			name: "protected data in fileId does not echo secret",
			input: func() string {
				dirty := impTestValidCreditFile("secret.user@example.com", "SUBJ-0065-E")
				return impTestMarshalJSON(t, dirty)
			}(),
			wantPII:   true,
			noEchoVal: "secret.user@example.com",
		},
		{
			name:    "empty input rejected",
			input:   "",
			wantErr: "empty",
		},
		{
			name:    "trailing garbage rejected",
			input:   impTestMarshalJSON(t, cfA) + " true",
			wantErr: "trailing",
		},
		{
			name:    "unknown field rejected",
			input:   `{"schemaVersion":"credit-file-v1","fileId":"CF-1","subjectRef":"SUBJ-01","currency":"USD","periods":[],"liabilities":[],"income":[],"evidence":[],"bogus":1}`,
			wantErr: "unknown field",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := LoadCreditFiles(adapters.ReaderSource{R: strings.NewReader(tc.input)})
			if tc.wantPII {
				if got != nil {
					t.Fatalf("expected nil result on protected data error, got %d files", len(got))
				}
				var piiErr *ProtectedDataError
				if !errors.As(err, &piiErr) {
					t.Fatalf("expected *ProtectedDataError, got %T: %v", err, err)
				}
				if tc.noEchoVal != "" && strings.Contains(err.Error(), tc.noEchoVal) {
					t.Fatalf("error echoed secret %q: %s", tc.noEchoVal, err.Error())
				}
				return
			}
			if tc.wantErr != "" {
				if got != nil {
					t.Fatalf("expected nil result on error, got %d files", len(got))
				}
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected error containing %q, got %q", tc.wantErr, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tc.wantIDs) {
				t.Fatalf("got %d files, want %d", len(got), len(tc.wantIDs))
			}
			for i, wantID := range tc.wantIDs {
				if got[i].FileID != wantID {
					t.Fatalf("file[%d].FileID = %q, want %q", i, got[i].FileID, wantID)
				}
			}
		})
	}
}

func TestLoadCreditFilesFixturesAndMissingFile(t *testing.T) {
	t.Run("protected_data.json fixture is rejected without echoing secrets", func(t *testing.T) {
		files, err := LoadCreditFiles(adapters.FileSource{Path: filepath.Join("testdata", "protected_data.json")})
		if files != nil {
			t.Fatalf("expected nil files, got %d", len(files))
		}
		var piiErr *ProtectedDataError
		if !errors.As(err, &piiErr) {
			t.Fatalf("expected *ProtectedDataError, got %T: %v", err, err)
		}
		if !impTestHasFinding(piiErr.Findings, "evidence[0].description", "email") {
			t.Fatalf("expected email finding, got %+v", piiErr.Findings)
		}
		if !impTestHasFinding(piiErr.Findings, "evidence[0].description", "phone") {
			t.Fatalf("expected phone finding, got %+v", piiErr.Findings)
		}
		msg := err.Error()
		for _, secret := range []string{"jane.doe@example.com", "+1 (555) 010-9999", "555"} {
			if strings.Contains(msg, secret) {
				t.Fatalf("error echoed secret %q: %s", secret, msg)
			}
		}
	})

	t.Run("invalid_unknown_field.json fixture is rejected", func(t *testing.T) {
		files, err := LoadCreditFiles(adapters.FileSource{Path: filepath.Join("testdata", "invalid_unknown_field.json")})
		if files != nil {
			t.Fatalf("expected nil files, got %d", len(files))
		}
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "unknown field") {
			t.Fatalf("expected unknown field error, got %v", err)
		}
	})

	t.Run("missing file returns wrapped os.ErrNotExist", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing.json")
		_, err := LoadCreditFiles(adapters.FileSource{Path: missing})
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected wrapped os.ErrNotExist, got %v", err)
		}
	})
}
