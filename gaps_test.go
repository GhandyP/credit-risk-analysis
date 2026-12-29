package main

import (
	"testing"
	"time"
)

func anTestFindGapsByCode(gaps []Gap, code string) []Gap {
	var out []Gap
	for _, g := range gaps {
		if g.Code == code {
			out = append(out, g)
		}
	}
	return out
}

func TestGapsBlockingAndNonBlockingRules(t *testing.T) {
	asOf := time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name         string
		mutate       func(f *CreditFile)
		wantCode     string
		wantBlocking bool
		wantStatus   AnalysisStatus
	}{
		{
			name: "insufficient periods blocks",
			mutate: func(f *CreditFile) {
				f.Periods = f.Periods[1:] // only 2 periods
			},
			wantCode:     "insufficient_periods",
			wantBlocking: true,
			wantStatus:   StatusIncomplete,
		},
		{
			name: "missing input in latest period blocks",
			mutate: func(f *CreditFile) {
				f.Periods[2].Inventory = nil
			},
			wantCode:     "missing_input",
			wantBlocking: true,
			wantStatus:   StatusIncomplete,
		},
		{
			name: "missing input in older period does not block",
			mutate: func(f *CreditFile) {
				f.Periods[0].Inventory = nil
			},
			wantCode:     "missing_input",
			wantBlocking: false,
			wantStatus:   StatusReadyForReview,
		},
		{
			name: "missing evidence reference in latest blocks",
			mutate: func(f *CreditFile) {
				f.Periods[2].EvidenceIDs = nil
			},
			wantCode:     "missing_evidence_reference",
			wantBlocking: true,
			wantStatus:   StatusIncomplete,
		},
		{
			name: "missing evidence reference in older period does not block",
			mutate: func(f *CreditFile) {
				f.Periods[0].EvidenceIDs = nil
			},
			wantCode:     "missing_evidence_reference",
			wantBlocking: false,
			wantStatus:   StatusReadyForReview,
		},
		{
			name: "dangling evidence reference in latest blocks",
			mutate: func(f *CreditFile) {
				f.Periods[2].EvidenceIDs = append(f.Periods[2].EvidenceIDs, "EV-MISSING")
			},
			wantCode:     "dangling_evidence_reference",
			wantBlocking: true,
			wantStatus:   StatusIncomplete,
		},
		{
			name: "dangling evidence reference in older does not block",
			mutate: func(f *CreditFile) {
				f.Periods[0].EvidenceIDs = append(f.Periods[0].EvidenceIDs, "EV-MISSING")
			},
			wantCode:     "dangling_evidence_reference",
			wantBlocking: false,
			wantStatus:   StatusReadyForReview,
		},
		{
			name: "missing provenance for latest evidence blocks",
			mutate: func(f *CreditFile) {
				f.Evidence[2].Source = "" // EV-2023
			},
			wantCode:     "missing_provenance",
			wantBlocking: true,
			wantStatus:   StatusIncomplete,
		},
		{
			name: "missing provenance for older evidence does not block",
			mutate: func(f *CreditFile) {
				f.Evidence[0].ReceivedAt = "" // EV-2021
			},
			wantCode:     "missing_provenance",
			wantBlocking: false,
			wantStatus:   StatusReadyForReview,
		},
		{
			name: "stale financials blocks",
			mutate: func(f *CreditFile) {
				// 2022-12-29 is > 18 months before 2024-06-30 (cutoff 2022-12-30)
				f.Periods[2].EndDate = "2022-12-29"
				f.Periods[1].EndDate = "2021-12-31"
				f.Periods[0].EndDate = "2020-12-31"
			},
			wantCode:     "stale_financials",
			wantBlocking: true,
			wantStatus:   StatusIncomplete,
		},
		{
			name: "income not provided blocks",
			mutate: func(f *CreditFile) {
				f.Income = nil
			},
			wantCode:     "income_not_provided",
			wantBlocking: true,
			wantStatus:   StatusIncomplete,
		},
		{
			name: "liabilities not listed blocks",
			mutate: func(f *CreditFile) {
				f.Liabilities = nil
			},
			wantCode:     "liabilities_not_listed",
			wantBlocking: true,
			wantStatus:   StatusIncomplete,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := anTestLoadThreePeriod(t)
			tc.mutate(&f)
			review, err := Analyze(f, DefaultPolicy(), asOf)
			if err != nil {
				t.Fatalf("Analyze: %v", err)
			}
			if err := ValidateReview(review); err != nil {
				t.Fatalf("ValidateReview: %v", err)
			}
			matches := anTestFindGapsByCode(review.Gaps, tc.wantCode)
			if len(matches) == 0 {
				t.Fatalf("expected gap code %q, got gaps %+v", tc.wantCode, review.Gaps)
			}
			for _, g := range matches {
				if g.Blocking != tc.wantBlocking {
					t.Errorf("gap %s (%s) blocking = %v, want %v", g.ID, g.Code, g.Blocking, tc.wantBlocking)
				}
				// Every gap must have exactly one question referencing its ID.
				qCount := 0
				for _, q := range review.Questions {
					if q.GapID == g.ID {
						qCount++
					}
				}
				if qCount != 1 {
					t.Errorf("gap %s has %d questions, want 1", g.ID, qCount)
				}
			}
			if review.Conclusion.Status != tc.wantStatus {
				t.Errorf("conclusion status = %q, want %q", review.Conclusion.Status, tc.wantStatus)
			}
		})
	}
}

func TestRestatementsAndWarnings(t *testing.T) {
	asOf := time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC)

	t.Run("material restatement from zero old value uses deltaPct 1", func(t *testing.T) {
		f := anTestLoadThreePeriod(t)
		f.Periods[1].ShortTermDebt = F(0)
		rev2 := f.Periods[1]
		rev2.Revision = 2
		rev2.ShortTermDebt = F(250)
		rev2.RestatementNote = ""
		f.Periods = append(f.Periods, rev2)

		review, err := Analyze(f, DefaultPolicy(), asOf)
		if err != nil {
			t.Fatalf("Analyze: %v", err)
		}
		if len(review.Restatements) != 1 {
			t.Fatalf("len(Restatements) = %d, want 1", len(review.Restatements))
		}
		rs := review.Restatements[0]
		if !rs.Material || rs.Explained {
			t.Fatalf("restatement = %+v, want Material=true Explained=false", rs)
		}
		if len(rs.Changes) != 1 || rs.Changes[0].DeltaPct != 1 {
			t.Fatalf("changes = %+v, want single change with deltaPct=1", rs.Changes)
		}
		if len(anTestFindGapsByCode(review.Gaps, "restatement_unexplained")) != 1 {
			t.Fatalf("expected restatement_unexplained gap")
		}
		if len(review.Warnings) != 1 || review.Warnings[0].Code != "restated_period" {
			t.Fatalf("warnings = %+v, want single restated_period warning", review.Warnings)
		}
	})

	t.Run("immaterial restatement produces warning but no gap or material risk", func(t *testing.T) {
		f := anTestLoadThreePeriod(t)
		rev2 := f.Periods[1]
		rev2.Revision = 2
		rev2.Revenue = F(10600) // deltaPct = 100/10500 = 0.0095 < 0.10
		f.Periods = append(f.Periods, rev2)

		review, err := Analyze(f, DefaultPolicy(), asOf)
		if err != nil {
			t.Fatalf("Analyze: %v", err)
		}
		if len(review.Restatements) != 1 || review.Restatements[0].Material {
			t.Fatalf("restatements = %+v, want 1 non-material restatement", review.Restatements)
		}
		if len(anTestFindGapsByCode(review.Gaps, "restatement_unexplained")) != 0 {
			t.Fatalf("unexpected restatement_unexplained gap")
		}
		for _, r := range review.Risks {
			if r.Code == "material_restatement" {
				t.Fatalf("unexpected material_restatement risk: %+v", r)
			}
		}
	})

	t.Run("warnings limited to allowed codes", func(t *testing.T) {
		f := anTestLoadThreePeriod(t)
		f.Periods[1].Basis = BasisReviewed   // must NOT warn
		f.Periods[2].Basis = BasisManagement // MUST warn unaudited_statement
		f.Periods[2].Months = 9              // MUST warn period_length
		rev2 := f.Periods[0]
		rev2.Revision = 2
		rev2.Revenue = F(10100)
		f.Periods = append(f.Periods, rev2) // MUST warn restated_period

		review, err := Analyze(f, DefaultPolicy(), asOf)
		if err != nil {
			t.Fatalf("Analyze: %v", err)
		}
		got := map[string]int{}
		for _, w := range review.Warnings {
			got[w.Code]++
		}
		if len(got) != 3 || got["restated_period"] != 1 || got["unaudited_statement"] != 1 || got["period_length"] != 1 {
			t.Fatalf("warnings = %+v, got counts %v", review.Warnings, got)
		}
	})
}
