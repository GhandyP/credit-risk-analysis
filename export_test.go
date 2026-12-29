package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func expTestPacket(withNarrative bool, withDecision bool) ReviewPacket {
	rev := CreditReview{
		FileID:         "CF-EXPORT-01",
		SubjectRef:     "SUBJ-EXPORT-A",
		Currency:       "USD",
		AsOf:           "2024-06-30",
		Version:        ReviewVersion,
		PolicyVersion:  "credit-policy-v1",
		SchemaVersion:  SchemaVersion,
		ReviewRequired: true,
		Ratios: []Ratio{
			{
				ID:      "current_ratio@FY2023",
				Code:    "current_ratio",
				Name:    "Current ratio",
				Period:  "FY2023",
				Formula: "currentAssets / currentLiabilities",
				Unit:    "x",
				Status:  RatioComputed,
				Value:   F(1.35),
				Inputs: []InputRef{
					{Field: "currentAssets", Period: "FY2023", Value: 270, EvidenceIDs: []string{"EV-2023"}},
					{Field: "currentLiabilities", Period: "FY2023", Value: 200, EvidenceIDs: []string{"EV-2023"}},
				},
			},
			{
				ID:            "dscr@FY2023",
				Code:          "dscr",
				Name:          "Debt service coverage ratio",
				Period:        "FY2023",
				Formula:       "operatingCashFlow / debtServiceDue",
				Unit:          "x",
				Status:        RatioUnknown,
				UnknownReason: "missing_input",
			},
		},
		Risks: []Risk{
			{
				ID:          "R1",
				Code:        "weak_liquidity",
				Severity:    SeverityWatch,
				Period:      "FY2023",
				Summary:     "Current ratio 1.3500 is below the watch threshold 1.5000 under credit-policy-v1.",
				RatioIDs:    []string{"current_ratio@FY2023"},
				EvidenceIDs: []string{"EV-2023"},
			},
		},
		Gaps: []Gap{
			{
				ID:          "G1",
				Code:        "missing_input",
				Period:      "FY2023",
				Field:       "debtServiceDue",
				Blocking:    true,
				Description: "Missing debtServiceDue for FY2023.",
			},
		},
		Questions: []Question{
			{ID: "Q1", GapID: "G1", Text: "Provide debt service due for FY2023."},
		},
		Warnings: []Warning{
			{Code: "unaudited_statement", Period: "FY2023", Message: "Statement FY2023 is management-prepared."},
		},
		Restatements: []Restatement{
			{
				Period:       "FY2022",
				FromRevision: 1,
				ToRevision:   2,
				Changes:      []FieldChange{{Field: "revenue", Old: 1000, New: 900, DeltaPct: -0.10}},
				Material:     true,
				Explained:    true,
			},
		},
		Conclusion: Conclusion{
			Status:         StatusIncomplete,
			BlockingGapIDs: []string{"G1"},
			Statement:      "Evidence is incomplete: 1 blocking gap(s) prevent a definitive conclusion. This tool makes no credit decision.",
		},
	}

	var nar *Narrative
	if withNarrative {
		nar = &Narrative{
			Summary:           "Liquidity sits on watch and debt service due is missing.",
			RatioNotes:        []Note{{ID: "current_ratio@FY2023", Text: "Current ratio is 1.35x."}},
			RiskNotes:         []Note{{ID: "R1", Text: "Short-term buffer is modest."}},
			GapNotes:          []Note{{ID: "G1", Text: "Debt service schedule is required."}},
			Uncertainty:       "Missing FY2023 debt service prevents full coverage assessment.",
			ProposedQuestions: []string{"Share the FY2023 amortization schedule."},
		}
	}

	var dec *DecisionRecord
	if withDecision {
		dec = &DecisionRecord{
			FileID:        rev.FileID,
			ReviewHash:    strings.Repeat("a", 64),
			ReviewVersion: rev.Version,
			PolicyVersion: rev.PolicyVersion,
			ReviewerID:    "officer-01",
			Authority:     AuthorityCreditOfficer,
			Outcome:       OutcomeRequestMoreEvidence,
			Reason:        "Need FY2023 debt service schedule.",
			DecidedAt:     "2024-07-01T12:00:00Z",
		}
	}

	return NewReviewPacket(Report{Review: rev, Narrative: nar}, strings.Repeat("a", 64), dec)
}

func TestRenderJSONGolden(t *testing.T) {
	got, err := RenderJSON([]ReviewPacket{expTestPacket(true, false)})
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "golden_packet.json")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden %s: %v", golden, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("JSON output drifted from %s:\n--- got ---\n%s\n--- want ---\n%s", golden, got, want)
	}
}

func TestRenderMarkdownGolden(t *testing.T) {
	got := []byte(RenderMarkdown(expTestPacket(true, false)))
	golden := filepath.Join("testdata", "golden_packet.md")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden %s: %v", golden, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("Markdown output drifted from %s:\n--- got ---\n%s\n--- want ---\n%s", golden, got, want)
	}
}

func TestRenderJSONSingleVsMultiple(t *testing.T) {
	p := expTestPacket(false, false)
	single, err := RenderJSON([]ReviewPacket{p})
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(single, &obj); err != nil {
		t.Fatalf("single packet must render as object: %v", err)
	}
	multi, err := RenderJSON([]ReviewPacket{p, p})
	if err != nil {
		t.Fatal(err)
	}
	var arr []map[string]any
	if err := json.Unmarshal(multi, &arr); err != nil || len(arr) != 2 {
		t.Fatalf("multiple packets must render as array of 2: err=%v len=%d", err, len(arr))
	}
}

func TestRenderMarkdownNoNarrativeAndDecided(t *testing.T) {
	pending := RenderMarkdown(expTestPacket(false, false))
	if !strings.Contains(pending, NoticePending) {
		t.Fatal("pending markdown missing pending notice")
	}
	if !strings.Contains(pending, "No narrative was attached.") {
		t.Fatal("missing no-narrative statement")
	}
	if !strings.Contains(pending, "No decision recorded.") {
		t.Fatal("missing no-decision statement")
	}

	decided := RenderMarkdown(expTestPacket(false, true))
	if !strings.Contains(decided, NoticeDecided) {
		t.Fatal("decided markdown missing decided notice")
	}
	if !strings.Contains(decided, "officer-01 (credit_officer)") {
		t.Fatal("decided markdown missing reviewer identity")
	}
	if !strings.Contains(decided, "request_more_evidence") {
		t.Fatal("decided markdown missing outcome")
	}
}

func TestRenderMarkdownAllSeparatesPackets(t *testing.T) {
	out := RenderMarkdownAll([]ReviewPacket{expTestPacket(false, false), expTestPacket(false, true)})
	if !strings.Contains(out, "\n---\n\n# Credit review packet:") {
		t.Fatal("multiple packets must be separated by a horizontal rule")
	}
}

func TestMdCellEscapesPipesAndNewlines(t *testing.T) {
	if got := mdCell("a|b\nc\rd"); got != `a\|b c d` {
		t.Fatalf("mdCell = %q", got)
	}
}
