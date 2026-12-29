package main

import (
	"reflect"
	"strings"
	"testing"
)

func impTestValidCreditFile(fileID, subjectRef string) CreditFile {
	return CreditFile{
		SchemaVersion: SchemaVersion,
		FileID:        fileID,
		SubjectRef:    subjectRef,
		Currency:      "USD",
		Periods: []Statement{
			{
				Period:      "FY2023",
				EndDate:     "2023-12-31",
				Months:      12,
				Basis:       BasisAudited,
				Revision:    1,
				EvidenceIDs: []string{"EV-2023-001"},
				Revenue:     F(1200000),
			},
		},
		Liabilities: []Liability{
			{
				ID:          "LB-2023-001",
				Kind:        "term_loan",
				Lender:      "Regional Bank Corp",
				Outstanding: F(250000),
				EvidenceIDs: []string{"EV-2023-001"},
			},
		},
		Income: []IncomeItem{
			{
				ID:           "IN-2023-001",
				Description:  "Recurring commercial lease income",
				AnnualAmount: F(80000),
				Recurring:    true,
				EvidenceIDs:  []string{"EV-2023-001"},
			},
		},
		Evidence: []Evidence{
			{
				ID:          "EV-2023-001",
				Kind:        "financial_statement",
				Description: "Annual audited summary CF-0065-001 ref EV-2023-001 for FY2023",
				Period:      "FY2023",
				Source:      "auditor_portal",
				ReceivedAt:  "2024-02-10",
				SHA256:      "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			},
		},
	}
}

func impTestHasFinding(findings []ProtectedFinding, path, kind string) bool {
	for _, f := range findings {
		if f.Path == path && f.Kind == kind {
			return true
		}
	}
	return false
}

func impTestHasKind(findings []ProtectedFinding, kind string) bool {
	for _, f := range findings {
		if f.Kind == kind {
			return true
		}
	}
	return false
}

func TestScanProtectedDataCleanAndFalsePositives(t *testing.T) {
	t.Run("clean credit file with sha256, dates, amounts, and structured IDs produces no findings", func(t *testing.T) {
		cf := impTestValidCreditFile("CF-0065-001", "SUBJ-0065-A")
		cf.Evidence[0].SHA256 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		cf.Evidence[0].ReceivedAt = "2024-12-31"
		cf.Periods[0].EndDate = "2023-12-31"
		cf.Periods[0].Revenue = F(9876543210.25)
		cf.Periods[0].RestatementNote = "Adjusted FY2023 per CF-0065-001 and EV-2023-001; dates 2023-01-15 2024-01-15; amount 1,250,000.00"
		cf.Liabilities[0].MaturityDate = "2028-06-30"
		// Put a 64-hex sha256 digest in evidence.sha256 with a long digit run inside.
		cf.Evidence[0].SHA256 = "12345678901234567890123456789012abcdefabcdefabcdefabcdefabcdef12"

		findings := ScanProtectedData(cf)
		if len(findings) != 0 {
			t.Fatalf("expected no findings, got %+v", findings)
		}
	})

	t.Run("luhn failure is not classified as card", func(t *testing.T) {
		cf := impTestValidCreditFile("CF-0065-002", "SUBJ-0065-B")
		cf.Evidence[0].Description = "ref 4111-1111-1111-1112"

		findings := ScanProtectedData(cf)
		if impTestHasKind(findings, "card") {
			t.Fatalf("did not expect card finding for Luhn-failing number, got %+v", findings)
		}
	})

	t.Run("prose matching IBAN prefix is not classified as iban", func(t *testing.T) {
		cf := impTestValidCreditFile("CF-0065-003", "SUBJ-0065-C")
		cf.Evidence[0].Description = "IN20 23 revenue increased; FY20 24 REPORT SUMMARY"

		findings := ScanProtectedData(cf)
		if len(findings) != 0 {
			t.Fatalf("expected no findings for prose, got %+v", findings)
		}
	})

	t.Run("short and overlong digit runs do not trigger national_id", func(t *testing.T) {
		cf := impTestValidCreditFile("CF-0065-004", "SUBJ-0065-D")
		cf.Evidence[0].Description = "batch 12345678 ref EV-2023-001 id CF-0065-001"

		findings := ScanProtectedData(cf)
		if impTestHasKind(findings, "national_id") {
			t.Fatalf("did not expect national_id finding, got %+v", findings)
		}
	})

	t.Run("13 consecutive digits do not trigger national_id", func(t *testing.T) {
		cf := impTestValidCreditFile("CF-0065-005", "SUBJ-0065-E")
		cf.Evidence[0].Description = "tracking 1234567890123"

		findings := ScanProtectedData(cf)
		if impTestHasKind(findings, "national_id") {
			t.Fatalf("did not expect national_id finding for 13 digits, got %+v", findings)
		}
	})

	t.Run("64-hex sha256 value inside free text does not false-positive", func(t *testing.T) {
		cf := impTestValidCreditFile("CF-0065-006", "SUBJ-0065-F")
		cf.Evidence[0].Description = "digest e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

		findings := ScanProtectedData(cf)
		if len(findings) != 0 {
			t.Fatalf("expected no findings for 64-hex sha256, got %+v", findings)
		}
	})

	t.Run("evidence id and sha256 fields are not scanned", func(t *testing.T) {
		cf := impTestValidCreditFile("CF-0065-007", "SUBJ-0065-G")
		cf.Evidence[0].ID = "123456789"
		cf.Evidence[0].SHA256 = "1234567890123456789012345678901234567890123456789012345678901234"

		findings := ScanProtectedData(cf)
		if len(findings) != 0 {
			t.Fatalf("expected no findings for unscanned fields, got %+v", findings)
		}
	})
}

func TestScanProtectedDataKindsAndPaths(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(cf *CreditFile)
		wantPath string
		wantKind string
		secret   string
	}{
		{
			name: "email in evidence description",
			mutate: func(cf *CreditFile) {
				cf.Evidence[0].Description = "sent by jane.doe@example.com"
			},
			wantPath: "evidence[0].description",
			wantKind: "email",
			secret:   "jane.doe@example.com",
		},
		{
			name: "phone with separators and parens in evidence source",
			mutate: func(cf *CreditFile) {
				cf.Evidence[0].Source = "desk +1 (555) 010-9999"
			},
			wantPath: "evidence[0].source",
			wantKind: "phone",
			secret:   "+1 (555) 010-9999",
		},
		{
			name: "ssn in evidence kind",
			mutate: func(cf *CreditFile) {
				cf.Evidence[0].Kind = "tax_123-45-6789"
			},
			wantPath: "evidence[0].kind",
			wantKind: "ssn",
			secret:   "123-45-6789",
		},
		{
			name: "valid luhn card with dashes in liability lender",
			mutate: func(cf *CreditFile) {
				cf.Liabilities[0].Lender = "card 4111-1111-1111-1111"
			},
			wantPath: "liabilities[0].lender",
			wantKind: "card",
			secret:   "4111-1111-1111-1111",
		},
		{
			name: "valid luhn card with spaces in liability kind",
			mutate: func(cf *CreditFile) {
				cf.Liabilities[0].Kind = "acct 4242 4242 4242 4242"
			},
			wantPath: "liabilities[0].kind",
			wantKind: "card",
			secret:   "4242 4242 4242 4242",
		},
		{
			name: "iban compact in income description",
			mutate: func(cf *CreditFile) {
				cf.Income[0].Description = "payout DE89370400440532013000"
			},
			wantPath: "income[0].description",
			wantKind: "iban",
			secret:   "DE89370400440532013000",
		},
		{
			name: "iban spaced in income description",
			mutate: func(cf *CreditFile) {
				cf.Income[0].Description = "payout GB29 NWBK 6016 1331 9268 19"
			},
			wantPath: "income[0].description",
			wantKind: "iban",
			secret:   "GB29 NWBK 6016 1331 9268 19",
		},
		{
			name: "national id in second period restatementNote",
			mutate: func(cf *CreditFile) {
				cf.Periods = append(cf.Periods, Statement{
					Period:          "FY2024",
					EndDate:         "2024-12-31",
					Months:          12,
					Basis:           BasisAudited,
					Revision:        2,
					RestatementNote: "Updated signer 987654321",
					EvidenceIDs:     []string{"EV-2023-001"},
				})
			},
			wantPath: "periods[1].restatementNote",
			wantKind: "national_id",
			secret:   "987654321",
		},
		{
			name: "email in fileId",
			mutate: func(cf *CreditFile) {
				cf.FileID = "alice@example.org"
			},
			wantPath: "fileId",
			wantKind: "email",
			secret:   "alice@example.org",
		},
		{
			name: "non-pseudonymous subjectRef lowercase name",
			mutate: func(cf *CreditFile) {
				cf.SubjectRef = "Jane Doe"
			},
			wantPath: "subjectRef",
			wantKind: "subject_not_pseudonymous",
			secret:   "Jane Doe",
		},
		{
			name: "non-pseudonymous subjectRef too short",
			mutate: func(cf *CreditFile) {
				cf.SubjectRef = "AB"
			},
			wantPath: "subjectRef",
			wantKind: "subject_not_pseudonymous",
			secret:   "AB",
		},
		{
			name: "non-pseudonymous subjectRef starts with dash",
			mutate: func(cf *CreditFile) {
				cf.SubjectRef = "-SUBJ-01"
			},
			wantPath: "subjectRef",
			wantKind: "subject_not_pseudonymous",
			secret:   "-SUBJ-01",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cf := impTestValidCreditFile("CF-0065-001", "SUBJ-0065-A")
			tc.mutate(&cf)

			findings := ScanProtectedData(cf)
			if !impTestHasFinding(findings, tc.wantPath, tc.wantKind) {
				t.Fatalf("expected finding (%s, %s), got %+v", tc.wantPath, tc.wantKind, findings)
			}

			err := &ProtectedDataError{Findings: findings}
			msg := err.Error()
			if strings.Contains(msg, tc.secret) {
				t.Fatalf("ProtectedDataError.Error() leaked secret %q in %q", tc.secret, msg)
			}
			if !strings.Contains(msg, tc.wantPath+": "+tc.wantKind) {
				t.Fatalf("expected error message to include %q, got %q", tc.wantPath+": "+tc.wantKind, msg)
			}
		})
	}
}

func TestScanProtectedDataSortedAndSpacedIBANNoPhoneFalsePositive(t *testing.T) {
	t.Run("findings are sorted deterministically by path then kind", func(t *testing.T) {
		cf := impTestValidCreditFile("CF-0065-001", "john doe")
		cf.Periods = append(cf.Periods, Statement{
			Period:          "FY2024",
			EndDate:         "2024-12-31",
			Months:          12,
			Basis:           BasisAudited,
			Revision:        2,
			RestatementNote: "note 123-45-6789",
			EvidenceIDs:     []string{"EV-2023-001"},
		})
		cf.Evidence[0].Description = "callback +1 (555) 010-9999 or jane.doe@example.com"

		got := ScanProtectedData(cf)
		want := []ProtectedFinding{
			{Path: "evidence[0].description", Kind: "email"},
			{Path: "evidence[0].description", Kind: "phone"},
			{Path: "periods[1].restatementNote", Kind: "ssn"},
			{Path: "subjectRef", Kind: "subject_not_pseudonymous"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("spaced IBAN does not emit spurious phone finding", func(t *testing.T) {
		cf := impTestValidCreditFile("CF-0065-001", "SUBJ-0065-A")
		cf.Income[0].Description = "wire DE89 3704 0044 0532 0130 00"

		got := ScanProtectedData(cf)
		want := []ProtectedFinding{
			{Path: "income[0].description", Kind: "iban"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}

func TestProtectedDataErrorFormatting(t *testing.T) {
	err := &ProtectedDataError{
		Findings: []ProtectedFinding{
			{Path: "subjectRef", Kind: "subject_not_pseudonymous"},
			{Path: "evidence[0].description", Kind: "phone"},
			{Path: "evidence[0].description", Kind: "email"},
		},
	}
	want := "protected data detected (3 finding(s)): evidence[0].description: email; evidence[0].description: phone; subjectRef: subject_not_pseudonymous - remove or anonymize it before import"
	if got := err.Error(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
