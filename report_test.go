package main

import (
	"errors"
	"strings"
	"testing"
)

func narTestMergeReview() CreditReview {
	return CreditReview{
		FileID:         "CF-MERGE-1",
		SubjectRef:     "SUBJ-BETA",
		Currency:       "USD",
		AsOf:           "2026-03-31",
		Version:        ReviewVersion,
		PolicyVersion:  "policy-v1",
		SchemaVersion:  SchemaVersion,
		ReviewRequired: true,
		Ratios: []Ratio{
			{
				ID:      "R-1",
				Code:    "current_ratio",
				Name:    "Current Ratio",
				Period:  "FY2025",
				Formula: "currentAssets / currentLiabilities",
				Unit:    "x",
				Status:  RatioComputed,
				Value:   F(1.5),
				Inputs: []InputRef{
					{Field: "currentAssets", Period: "FY2025", Value: 300, EvidenceIDs: []string{"EV-1"}},
					{Field: "currentLiabilities", Period: "FY2025", Value: 200, EvidenceIDs: []string{"EV-1"}},
				},
			},
			{
				ID:      "R-2",
				Code:    "margin",
				Name:    "Operating Margin",
				Period:  "FY2025",
				Formula: "ebit / revenue",
				Unit:    "ratio",
				Status:  RatioComputed,
				Value:   F(0.125),
				Inputs: []InputRef{
					{Field: "ebit", Period: "FY2025", Value: 125, EvidenceIDs: []string{"EV-1"}},
					{Field: "revenue", Period: "FY2025", Value: 1000, EvidenceIDs: []string{"EV-1"}},
				},
			},
		},
		Risks: []Risk{
			{
				ID:          "RK-1",
				Code:        "low_liquidity",
				Severity:    SeverityWatch,
				Period:      "FY2025",
				Summary:     "Liquidity is 1.5 with benchmark 1.25.",
				RatioIDs:    []string{"R-1"},
				EvidenceIDs: []string{"EV-1"},
				GapIDs:      []string{"G-1"},
			},
			{
				ID:          "RK-2",
				Code:        "thin_margin",
				Severity:    SeverityElevated,
				Period:      "FY2025",
				Summary:     "Operating margin dropped 12.5% YoY.",
				RatioIDs:    []string{"R-2"},
				EvidenceIDs: []string{"EV-1"},
			},
		},
		Gaps: []Gap{
			{
				ID:          "G-1",
				Code:        "missing_tax",
				Period:      "FY2025",
				Field:       "taxReturn",
				Blocking:    true,
				Description: "Tax return missing for FY2025; threshold is 0.5.",
			},
		},
		Conclusion: Conclusion{
			Status:         StatusIncomplete,
			BlockingGapIDs: []string{"G-1"},
			Statement:      "Review is incomplete pending gap G-1; reserve ratio is 0.25.",
		},
	}
}

func narTestMergeNarrative() Narrative {
	return Narrative{
		Summary: "This explanation does not approve or deny credit and makes no credit decision. Current ratio is 1.5 (150%).",
		RatioNotes: []Note{
			{ID: "R-1", Text: "Current ratio equals 1.50 against benchmark 1.25."},
		},
		RiskNotes: []Note{
			{ID: "RK-1", Text: "Risk RK-1 tracks liquidity relative to the 1.25 benchmark."},
			{ID: "RK-2", Text: "Risk RK-2 reflects operating margin of 12.5%."},
		},
		GapNotes: []Note{
			{ID: "G-1", Text: "Gap G-1 blocks completion while the FY2025 tax return is absent; threshold 0.5."},
		},
		Uncertainty:       "Without the tax return, net obligations remain unknown. This review does not recommend approving.",
		ProposedQuestions: []string{"When will the FY2025 tax return be provided?"},
	}
}

func TestMergeAcceptPath(t *testing.T) {
	rev := narTestMergeReview()
	nar := narTestMergeNarrative()

	rep, err := Merge(rev, nar)
	if err != nil {
		t.Fatalf("Merge returned unexpected error: %v", err)
	}
	if rep.Narrative == nil {
		t.Fatal("Report.Narrative must be set")
	}
	if rep.Review.FileID != rev.FileID {
		t.Fatalf("Report.Review.FileID = %q, want %q", rep.Review.FileID, rev.FileID)
	}
	if rep.Review.Questions == nil {
		t.Fatal("Report.Review must be normalized (non-nil Questions slice)")
	}
	if rep.Narrative.RatioNotes == nil || len(rep.Narrative.RiskNotes) != 2 {
		t.Fatalf("unexpected merged narrative: %+v", rep.Narrative)
	}
}

func TestMergeRejectsInvalidReview(t *testing.T) {
	rev := narTestMergeReview()
	rev.ReviewRequired = false
	rep, err := Merge(rev, narTestMergeNarrative())
	if err == nil {
		t.Fatal("expected error for invalid review")
	}
	if !errors.Is(err, ErrReviewInvalid) {
		t.Fatalf("expected ErrReviewInvalid, got %v", err)
	}
	if rep.Narrative != nil {
		t.Fatal("Merge must not return a partial Report on error")
	}
}

func TestMergeRejections(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*Narrative)
		wantErr error
		wantMsg string
	}{
		{
			name:    "blank summary",
			mutate:  func(n *Narrative) { n.Summary = "   " },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "blank uncertainty",
			mutate:  func(n *Narrative) { n.Uncertainty = "" },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "unknown ratio note id",
			mutate:  func(n *Narrative) { n.RatioNotes = append(n.RatioNotes, Note{ID: "R-999", Text: "x"}) },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "duplicate ratio note id",
			mutate:  func(n *Narrative) { n.RatioNotes = append(n.RatioNotes, Note{ID: "R-1", Text: "dup"}) },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "unknown risk note id",
			mutate:  func(n *Narrative) { n.RiskNotes = append(n.RiskNotes, Note{ID: "RK-999", Text: "x"}) },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "duplicate risk note id",
			mutate:  func(n *Narrative) { n.RiskNotes = append(n.RiskNotes, Note{ID: "RK-1", Text: "dup"}) },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "missing risk note",
			mutate:  func(n *Narrative) { n.RiskNotes = n.RiskNotes[:1] },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "unknown gap note id",
			mutate:  func(n *Narrative) { n.GapNotes = append(n.GapNotes, Note{ID: "G-999", Text: "x"}) },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "duplicate gap note id",
			mutate:  func(n *Narrative) { n.GapNotes = append(n.GapNotes, Note{ID: "G-1", Text: "dup"}) },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "missing gap note",
			mutate:  func(n *Narrative) { n.GapNotes = nil },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "blank ratio note text",
			mutate:  func(n *Narrative) { n.RatioNotes[0].Text = "  " },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "blank risk note text",
			mutate:  func(n *Narrative) { n.RiskNotes[0].Text = "" },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "blank gap note text",
			mutate:  func(n *Narrative) { n.GapNotes[0].Text = "\t" },
			wantErr: ErrNarrativeInvalid,
		},
		{
			name:    "unverified decimal figure",
			mutate:  func(n *Narrative) { n.Summary = "Current ratio is 2.7." },
			wantErr: ErrUnverifiedNumber,
			wantMsg: "2.7",
		},
		{
			name:    "unverified percent figure",
			mutate:  func(n *Narrative) { n.Uncertainty = "Margin could drop 33.4% next year." },
			wantErr: ErrUnverifiedNumber,
			wantMsg: "33.4%",
		},
		{
			name:    "unverified ratio times 100 without percent sign",
			mutate:  func(n *Narrative) { n.Summary = "Value is 150.0 overall." },
			wantErr: ErrUnverifiedNumber,
			wantMsg: "150.0",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nar := narTestMergeNarrative()
			tc.mutate(&nar)
			rep, err := Merge(narTestMergeReview(), nar)
			if err == nil {
				t.Fatalf("expected error %v, got nil", tc.wantErr)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantMsg != "" && !strings.Contains(err.Error(), tc.wantMsg) {
				t.Fatalf("error %q must name figure %q", err.Error(), tc.wantMsg)
			}
			if tc.wantErr == ErrUnverifiedNumber && !strings.Contains(err.Error(), "unverified_number") {
				t.Fatalf("error %q must contain unverified_number", err.Error())
			}
			if rep.Narrative != nil {
				t.Fatal("Merge must not return a partial Report on error")
			}
		})
	}
}

func TestMergeDecisionLanguageGuard(t *testing.T) {
	rejected := []string{
		"We should approve the loan based on liquidity.",
		"Credit should be granted immediately.",
		"Credit should be declined due to missing filings.",
		"We recommend approving this facility.",
		"The applicant is creditworthy.",
		"This account is safe to lend to.",
		"Evidence is incomplete, but we must approve the loan.",
	}
	for _, phrase := range rejected {
		t.Run("reject/"+phrase, func(t *testing.T) {
			nar := narTestMergeNarrative()
			nar.Summary = phrase
			rep, err := Merge(narTestMergeReview(), nar)
			if !errors.Is(err, ErrDecisionLanguage) {
				t.Fatalf("phrase %q: got err=%v, want ErrDecisionLanguage", phrase, err)
			}
			if rep.Narrative != nil {
				t.Fatal("Merge must not return a partial Report on decision language")
			}
		})
	}

	accepted := []string{
		"This summary does not approve or deny credit.",
		"No credit decision is made by this tool.",
		"The agent cannot approve the loan or grant credit.",
		"This report does not assess whether the borrower is creditworthy.",
		"It does not conclude that it is safe to lend.",
		"Do not approve or decline the application based on this draft alone.",
		"Ratio 1.5 is factual; never recommend approving or declining.",
	}
	for _, phrase := range accepted {
		t.Run("accept/"+phrase, func(t *testing.T) {
			nar := narTestMergeNarrative()
			nar.Summary = phrase
			if _, err := Merge(narTestMergeReview(), nar); err != nil {
				t.Fatalf("negated disclaimer %q unexpectedly rejected: %v", phrase, err)
			}
		})
	}
}

func TestMergeNumberGuardAcceptsComputedAndPercentForms(t *testing.T) {
	nar := narTestMergeNarrative()
	nar.Summary = "Current ratio is 1.5 (150%), margin is 0.125 (12.50%), reserve ratio is 0.25, and threshold is 0.50."
	nar.RatioNotes = []Note{
		{ID: "R-1", Text: "Inputs were 300.00 and 200.00 giving 1.50."},
		{ID: "R-2", Text: "Operating margin ratio 0.13 rounded equals 12.5% exact from 125.0 and 1000.0."},
	}
	// Note: 0.125 rounds to 0.13 under half-away-from-zero in math.Round.
	if _, err := Merge(narTestMergeReview(), nar); err != nil {
		t.Fatalf("expected valid figures to be accepted, got: %v", err)
	}

	// Optional ratio notes may be completely omitted.
	nar.RatioNotes = nil
	if _, err := Merge(narTestMergeReview(), nar); err != nil {
		t.Fatalf("expected omitted ratio notes to be accepted, got: %v", err)
	}
}
