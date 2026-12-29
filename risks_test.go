package main

import (
	"testing"
	"time"
)

func anTestFindRisksByCode(risks []Risk, code string) []Risk {
	var out []Risk
	for _, r := range risks {
		if r.Code == code {
			out = append(out, r)
		}
	}
	return out
}

func TestRisksThreePeriodBaseline(t *testing.T) {
	f := anTestLoadThreePeriod(t)
	review, err := Analyze(f, DefaultPolicy(), time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if err := ValidateReview(review); err != nil {
		t.Fatalf("ValidateReview: %v", err)
	}

	// Expected FY2023 risks sorted by severity desc, code asc, period asc:
	// elevated:
	//   R1 thin_quick_liquidity (0.7000 < 0.8000)
	//   R2 weak_liquidity       (1.1000 < 1.2000)
	// watch:
	//   R3 high_net_leverage          (3.6000 > 3.0000)
	//   R4 revenue_decline            (-0.1000 < -0.0500)
	//   R5 thin_margin                (0.0400 < 0.0500)
	//   R6 weak_debt_service_coverage (1.4000 < 1.5000)
	//   R7 weak_interest_coverage     (2.5000 < 3.0000)
	want := []struct {
		id       string
		code     string
		severity Severity
		period   string
	}{
		{"R1", "thin_quick_liquidity", SeverityElevated, "FY2023"},
		{"R2", "weak_liquidity", SeverityElevated, "FY2023"},
		{"R3", "high_net_leverage", SeverityWatch, "FY2023"},
		{"R4", "revenue_decline", SeverityWatch, "FY2023"},
		{"R5", "thin_margin", SeverityWatch, "FY2023"},
		{"R6", "weak_debt_service_coverage", SeverityWatch, "FY2023"},
		{"R7", "weak_interest_coverage", SeverityWatch, "FY2023"},
	}

	if len(review.Risks) != len(want) {
		t.Fatalf("len(Risks) = %d, want %d: %+v", len(review.Risks), len(want), review.Risks)
	}
	for i, w := range want {
		got := review.Risks[i]
		if got.ID != w.id || got.Code != w.code || got.Severity != w.severity || got.Period != w.period {
			t.Errorf("Risks[%d] = {%s %s %s %s}, want {%s %s %s %s}",
				i, got.ID, got.Code, got.Severity, got.Period, w.id, w.code, w.severity, w.period)
		}
		if len(got.RatioIDs) != 1 || len(got.EvidenceIDs) == 0 {
			t.Errorf("Risks[%d] missing refs: ratioIDs=%v evidenceIDs=%v", i, got.RatioIDs, got.EvidenceIDs)
		}
	}
	wantSummary := "Current Ratio 1.1000 is below the elevated threshold 1.2000 under credit-policy-v1."
	if review.Risks[1].Summary != wantSummary {
		t.Errorf("R2 summary = %q, want %q", review.Risks[1].Summary, wantSummary)
	}
}

func TestRisksSpecialIndicators(t *testing.T) {
	asOf := time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC)

	t.Run("negative equity and non-positive EBITDA are high", func(t *testing.T) {
		f := anTestLoadThreePeriod(t)
		f.Periods[2].Equity = F(-200)
		f.Periods[2].EBIT = F(-500)
		f.Periods[2].DepreciationAmortization = F(400)

		review, err := Analyze(f, DefaultPolicy(), asOf)
		if err != nil {
			t.Fatalf("Analyze: %v", err)
		}
		if err := ValidateReview(review); err != nil {
			t.Fatalf("ValidateReview: %v", err)
		}
		ne := anTestFindRisksByCode(review.Risks, "negative_equity")
		if len(ne) != 1 || ne[0].Severity != SeverityHigh || len(ne[0].RatioIDs) != 1 || ne[0].RatioIDs[0] != "debt_to_equity@FY2023" {
			t.Fatalf("negative_equity = %+v", ne)
		}
		eb := anTestFindRisksByCode(review.Risks, "non_positive_ebitda")
		if len(eb) != 1 || eb[0].Severity != SeverityHigh || len(eb[0].RatioIDs) != 1 || eb[0].RatioIDs[0] != "net_debt_to_ebitda@FY2023" {
			t.Fatalf("non_positive_ebitda = %+v", eb)
		}
	})

	t.Run("unaudited latest statement with no evidence marks risk unknown", func(t *testing.T) {
		f := anTestLoadThreePeriod(t)
		f.Periods[2].Basis = BasisManagement
		f.Periods[2].EvidenceIDs = nil

		review, err := Analyze(f, DefaultPolicy(), asOf)
		if err != nil {
			t.Fatalf("Analyze: %v", err)
		}
		if err := ValidateReview(review); err != nil {
			t.Fatalf("ValidateReview: %v", err)
		}
		ua := anTestFindRisksByCode(review.Risks, "unaudited_statements")
		if len(ua) != 1 || ua[0].Severity != SeverityWatch || !ua[0].Unknown || len(ua[0].GapIDs) == 0 {
			t.Fatalf("unaudited_statements = %+v", ua)
		}
	})

	t.Run("material restatement explained vs unexplained", func(t *testing.T) {
		f := anTestLoadThreePeriod(t)
		rev2 := f.Periods[1]
		rev2.Revision = 2
		rev2.Revenue = F(8400) // -20% change
		rev2.RestatementNote = "Reclassified discontinued segment."
		f.Periods = append(f.Periods, rev2)

		review, err := Analyze(f, DefaultPolicy(), asOf)
		if err != nil {
			t.Fatalf("Analyze: %v", err)
		}
		mr := anTestFindRisksByCode(review.Risks, "material_restatement")
		if len(mr) != 1 || mr[0].Severity != SeverityWatch {
			t.Fatalf("explained material_restatement = %+v, want watch", mr)
		}
		// Must have a linked Question.
		qFound := false
		for _, q := range review.Questions {
			if q.RiskID == mr[0].ID {
				qFound = true
			}
		}
		if !qFound {
			t.Fatalf("expected question linked to material_restatement risk %s", mr[0].ID)
		}

		// Now make it unexplained and strip superseding evidence.
		f.Periods[len(f.Periods)-1].RestatementNote = ""
		f.Periods[len(f.Periods)-1].EvidenceIDs = nil
		review2, err := Analyze(f, DefaultPolicy(), asOf)
		if err != nil {
			t.Fatalf("Analyze unexplained: %v", err)
		}
		if err := ValidateReview(review2); err != nil {
			t.Fatalf("ValidateReview unexplained: %v", err)
		}
		mr2 := anTestFindRisksByCode(review2.Risks, "material_restatement")
		if len(mr2) != 1 || mr2[0].Severity != SeverityElevated || !mr2[0].Unknown || len(mr2[0].GapIDs) == 0 {
			t.Fatalf("unexplained material_restatement = %+v, want elevated+unknown+gapIds", mr2)
		}
	})

	t.Run("missing input ratio in latest period emits unknown info risk with gapIds", func(t *testing.T) {
		f := anTestLoadThreePeriod(t)
		f.Periods[2].Inventory = nil

		review, err := Analyze(f, DefaultPolicy(), asOf)
		if err != nil {
			t.Fatalf("Analyze: %v", err)
		}
		if err := ValidateReview(review); err != nil {
			t.Fatalf("ValidateReview: %v", err)
		}
		ur := anTestFindRisksByCode(review.Risks, "quick_ratio_unknown")
		if len(ur) != 1 || ur[0].Severity != SeverityInfo || !ur[0].Unknown || len(ur[0].GapIDs) != 1 {
			t.Fatalf("quick_ratio_unknown = %+v", ur)
		}
	})

	t.Run("revenue_growth risk emitted for older periods too", func(t *testing.T) {
		f := anTestLoadThreePeriod(t)
		// Drop FY2022 revenue from 10500 to 8000 -> -20% vs FY2021 (high!)
		f.Periods[1].Revenue = F(8000)

		review, err := Analyze(f, DefaultPolicy(), asOf)
		if err != nil {
			t.Fatalf("Analyze: %v", err)
		}
		rd := anTestFindRisksByCode(review.Risks, "revenue_decline")
		foundFY2022 := false
		for _, r := range rd {
			if r.Period == "FY2022" && r.Severity == SeverityElevated {
				foundFY2022 = true
			}
		}
		if !foundFY2022 {
			t.Fatalf("expected elevated revenue_decline risk for FY2022, got %+v", rd)
		}
	})
}
