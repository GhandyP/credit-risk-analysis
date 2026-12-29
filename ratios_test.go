package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func anTestLoadThreePeriod(t *testing.T) CreditFile {
	t.Helper()
	b, err := os.ReadFile("testdata/three_period.json")
	if err != nil {
		t.Fatalf("read three_period.json: %v", err)
	}
	var f CreditFile
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatalf("unmarshal three_period.json: %v", err)
	}
	return f
}

func anTestRatioMap(ratios []Ratio) map[string]Ratio {
	out := make(map[string]Ratio, len(ratios))
	for _, r := range ratios {
		out[r.ID] = r
	}
	return out
}

func TestRatiosThreePeriodHandComputed(t *testing.T) {
	f := anTestLoadThreePeriod(t)
	review, err := Analyze(f, DefaultPolicy(), time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if err := ValidateReview(review); err != nil {
		t.Fatalf("ValidateReview: %v", err)
	}

	// Hand-computed values for testdata/three_period.json:
	// FY2021:
	//   current_ratio      = 3000 / 1500 = 2.0000
	//   quick_ratio        = (3000 - 1000) / 1500 = 2000 / 1500 = 1.3333
	//   debt_to_equity     = 5000 / 5000 = 1.0000
	//   interest_coverage  = 1200 / 200 = 6.0000
	//   net_margin         = 700 / 10000 = 0.0700
	//   dscr               = 1500 / 800 = 1.8750
	//   net_debt_to_ebitda = (500 + 2500 - 800) / (1200 + 400) = 2200 / 1600 = 1.3750
	//   (no revenue_growth for first period)
	// FY2022:
	//   current_ratio      = 3100 / 1900 = 1.6316
	//   quick_ratio        = (3100 - 1200) / 1900 = 1900 / 1900 = 1.0000
	//   debt_to_equity     = 6000 / 4500 = 1.3333
	//   interest_coverage  = 1100 / 250 = 4.4000
	//   net_margin         = 525 / 10500 = 0.0500
	//   dscr               = 1400 / 900 = 1.5556
	//   net_debt_to_ebitda = (700 + 3300 - 600) / (1100 + 400) = 3400 / 1500 = 2.2667
	//   revenue_growth     = (10500 - 10000) / 10000 = 0.0500
	// FY2023:
	//   current_ratio      = 2750 / 2500 = 1.1000
	//   quick_ratio        = (2750 - 1000) / 2500 = 1750 / 2500 = 0.7000
	//   debt_to_equity     = 7200 / 4000 = 1.8000
	//   interest_coverage  = 900 / 360 = 2.5000
	//   net_margin         = 378 / 9450 = 0.0400
	//   dscr               = 1400 / 1000 = 1.4000
	//   net_debt_to_ebitda = (900 + 3870 - 450) / (900 + 300) = 4320 / 1200 = 3.6000
	//   revenue_growth     = (9450 - 10500) / 10500 = -1050 / 10500 = -0.1000
	// current:
	//   debt_service_to_income = (600 + 400) / (2500 + 500) = 1000 / 3000 = 0.3333
	want := []struct {
		id    string
		value float64
		unit  string
	}{
		{"current_ratio@FY2021", 2.0000, "x"},
		{"quick_ratio@FY2021", 1.3333, "x"},
		{"debt_to_equity@FY2021", 1.0000, "x"},
		{"interest_coverage@FY2021", 6.0000, "x"},
		{"net_margin@FY2021", 0.0700, "fraction"},
		{"dscr@FY2021", 1.8750, "x"},
		{"net_debt_to_ebitda@FY2021", 1.3750, "x"},

		{"current_ratio@FY2022", 1.6316, "x"},
		{"quick_ratio@FY2022", 1.0000, "x"},
		{"debt_to_equity@FY2022", 1.3333, "x"},
		{"interest_coverage@FY2022", 4.4000, "x"},
		{"net_margin@FY2022", 0.0500, "fraction"},
		{"dscr@FY2022", 1.5556, "x"},
		{"net_debt_to_ebitda@FY2022", 2.2667, "x"},
		{"revenue_growth@FY2022", 0.0500, "fraction"},

		{"current_ratio@FY2023", 1.1000, "x"},
		{"quick_ratio@FY2023", 0.7000, "x"},
		{"debt_to_equity@FY2023", 1.8000, "x"},
		{"interest_coverage@FY2023", 2.5000, "x"},
		{"net_margin@FY2023", 0.0400, "fraction"},
		{"dscr@FY2023", 1.4000, "x"},
		{"net_debt_to_ebitda@FY2023", 3.6000, "x"},
		{"revenue_growth@FY2023", -0.1000, "fraction"},

		{"debt_service_to_income@current", 0.3333, "fraction"},
	}

	if len(review.Ratios) != len(want) {
		t.Fatalf("len(Ratios) = %d, want %d", len(review.Ratios), len(want))
	}
	for i, w := range want {
		got := review.Ratios[i]
		if got.ID != w.id {
			t.Errorf("Ratios[%d].ID = %q, want %q", i, got.ID, w.id)
			continue
		}
		if got.Status != RatioComputed || got.Value == nil {
			t.Errorf("ratio %s status = %q value = %v, want computed", w.id, got.Status, got.Value)
			continue
		}
		if *got.Value != w.value {
			t.Errorf("ratio %s = %.4f, want %.4f", w.id, *got.Value, w.value)
		}
		if got.Unit != w.unit {
			t.Errorf("ratio %s unit = %q, want %q", w.id, got.Unit, w.unit)
		}
		if got.Unusual {
			t.Errorf("ratio %s unexpectedly marked unusual", w.id)
		}
		if len(got.Inputs) == 0 {
			t.Errorf("ratio %s has no inputs", w.id)
		}
	}
}

func TestRatiosNonMeaningfulAndUnknownRules(t *testing.T) {
	tests := []struct {
		name       string
		mutate     func(f *CreditFile)
		ratioID    string
		wantStatus RatioStatus
		wantReason string
	}{
		{
			name: "missing currentLiabilities is unknown not zero",
			mutate: func(f *CreditFile) {
				f.Periods[2].CurrentLiabilities = nil
			},
			ratioID:    "current_ratio@FY2023",
			wantStatus: RatioUnknown,
			wantReason: "missing_input",
		},
		{
			name: "zero currentLiabilities",
			mutate: func(f *CreditFile) {
				f.Periods[2].CurrentLiabilities = F(0)
			},
			ratioID:    "current_ratio@FY2023",
			wantStatus: RatioNotMeaningful,
			wantReason: "zero_denominator",
		},
		{
			name: "negative equity",
			mutate: func(f *CreditFile) {
				f.Periods[2].Equity = F(-500)
			},
			ratioID:    "debt_to_equity@FY2023",
			wantStatus: RatioNotMeaningful,
			wantReason: "non_positive_denominator",
		},
		{
			name: "zero equity",
			mutate: func(f *CreditFile) {
				f.Periods[2].Equity = F(0)
			},
			ratioID:    "debt_to_equity@FY2023",
			wantStatus: RatioNotMeaningful,
			wantReason: "non_positive_denominator",
		},
		{
			name: "zero interest expense",
			mutate: func(f *CreditFile) {
				f.Periods[2].InterestExpense = F(0)
			},
			ratioID:    "interest_coverage@FY2023",
			wantStatus: RatioNotMeaningful,
			wantReason: "zero_denominator",
		},
		{
			name: "negative interest expense",
			mutate: func(f *CreditFile) {
				f.Periods[2].InterestExpense = F(-50)
			},
			ratioID:    "interest_coverage@FY2023",
			wantStatus: RatioNotMeaningful,
			wantReason: "non_positive_denominator",
		},
		{
			name: "zero revenue for net margin",
			mutate: func(f *CreditFile) {
				f.Periods[2].Revenue = F(0)
			},
			ratioID:    "net_margin@FY2023",
			wantStatus: RatioNotMeaningful,
			wantReason: "non_positive_denominator",
		},
		{
			name: "zero debt service due",
			mutate: func(f *CreditFile) {
				f.Periods[2].DebtServiceDue = F(0)
			},
			ratioID:    "dscr@FY2023",
			wantStatus: RatioNotMeaningful,
			wantReason: "non_positive_denominator",
		},
		{
			name: "non-positive EBITDA",
			mutate: func(f *CreditFile) {
				f.Periods[2].EBIT = F(-300)
				f.Periods[2].DepreciationAmortization = F(300)
			},
			ratioID:    "net_debt_to_ebitda@FY2023",
			wantStatus: RatioNotMeaningful,
			wantReason: "non_positive_denominator",
		},
		{
			name: "revenue growth period length mismatch",
			mutate: func(f *CreditFile) {
				f.Periods[2].Months = 9
			},
			ratioID:    "revenue_growth@FY2023",
			wantStatus: RatioNotMeaningful,
			wantReason: "period_length_mismatch",
		},
		{
			name: "revenue growth non-positive prev revenue",
			mutate: func(f *CreditFile) {
				f.Periods[1].Revenue = F(0)
			},
			ratioID:    "revenue_growth@FY2023",
			wantStatus: RatioNotMeaningful,
			wantReason: "non_positive_denominator",
		},
		{
			name: "dsti no liabilities",
			mutate: func(f *CreditFile) {
				f.Liabilities = nil
			},
			ratioID:    "debt_service_to_income@current",
			wantStatus: RatioUnknown,
			wantReason: "missing_input",
		},
		{
			name: "dsti liability missing annualDebtService",
			mutate: func(f *CreditFile) {
				f.Liabilities[1].AnnualDebtService = nil
			},
			ratioID:    "debt_service_to_income@current",
			wantStatus: RatioUnknown,
			wantReason: "missing_input",
		},
		{
			name: "dsti no recurring income amounts",
			mutate: func(f *CreditFile) {
				f.Income[0].Recurring = false
				f.Income[1].AnnualAmount = nil
			},
			ratioID:    "debt_service_to_income@current",
			wantStatus: RatioUnknown,
			wantReason: "missing_input",
		},
		{
			name: "dsti income sum zero",
			mutate: func(f *CreditFile) {
				f.Income[0].AnnualAmount = F(0)
				f.Income[1].AnnualAmount = F(0)
			},
			ratioID:    "debt_service_to_income@current",
			wantStatus: RatioNotMeaningful,
			wantReason: "zero_denominator",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := anTestLoadThreePeriod(t)
			tc.mutate(&f)
			review, err := Analyze(f, DefaultPolicy(), time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatalf("Analyze: %v", err)
			}
			if err := ValidateReview(review); err != nil {
				t.Fatalf("ValidateReview: %v", err)
			}
			rm := anTestRatioMap(review.Ratios)
			r, ok := rm[tc.ratioID]
			if !ok {
				t.Fatalf("ratio %s not found", tc.ratioID)
			}
			if r.Status != tc.wantStatus {
				t.Errorf("status = %q, want %q", r.Status, tc.wantStatus)
			}
			if r.Value != nil {
				t.Errorf("value = %v, want nil", *r.Value)
			}
			if r.UnknownReason != tc.wantReason {
				t.Errorf("unknownReason = %q, want %q", r.UnknownReason, tc.wantReason)
			}
		})
	}
}

func TestRatiosUsesLatestRevisionOnlyAndOrdersAscending(t *testing.T) {
	f := anTestLoadThreePeriod(t)
	// Shuffle input order and add a superseding revision for FY2022.
	rev2 := f.Periods[1]
	rev2.Revision = 2
	rev2.RestatementNote = "Adjusted revenue recognition."
	rev2.Revenue = F(8000) // (9450 - 8000) / 8000 = 0.18125 -> 0.1813
	f.Periods = []Statement{f.Periods[2], f.Periods[0], rev2, f.Periods[1]}

	review, err := Analyze(f, DefaultPolicy(), time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	// First ratio must be FY2021, last must be current.
	if review.Ratios[0].Period != "FY2021" {
		t.Fatalf("first ratio period = %q, want FY2021", review.Ratios[0].Period)
	}
	if review.Ratios[len(review.Ratios)-1].Period != "current" {
		t.Fatalf("last ratio period = %q, want current", review.Ratios[len(review.Ratios)-1].Period)
	}
	rm := anTestRatioMap(review.Ratios)
	rg := rm["revenue_growth@FY2023"]
	if rg.Status != RatioComputed || rg.Value == nil || *rg.Value != 0.1813 {
		t.Fatalf("revenue_growth@FY2023 = (%q, %v), want (computed, 0.1813)", rg.Status, rg.Value)
	}
}
