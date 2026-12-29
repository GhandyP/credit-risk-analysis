package main

import (
	"math"
	"testing"
)

func TestDefaultPolicyValidAndVersioned(t *testing.T) {
	p := DefaultPolicy()
	if p.Version != PolicyVersion {
		t.Fatalf("Version = %q, want %q", p.Version, PolicyVersion)
	}
	if p.MinPeriods != 3 {
		t.Fatalf("MinPeriods = %d, want 3", p.MinPeriods)
	}
	if p.MaxStatementAgeMonths != 18 {
		t.Fatalf("MaxStatementAgeMonths = %d, want 18", p.MaxStatementAgeMonths)
	}
	if p.MaterialRestatementPct != 0.10 {
		t.Fatalf("MaterialRestatementPct = %v, want 0.10", p.MaterialRestatementPct)
	}
	if len(p.Ratios) != 9 {
		t.Fatalf("len(Ratios) = %d, want 9", len(p.Ratios))
	}
	wantOrder := []string{
		"current_ratio",
		"quick_ratio",
		"debt_to_equity",
		"interest_coverage",
		"net_margin",
		"dscr",
		"net_debt_to_ebitda",
		"revenue_growth",
		"debt_service_to_income",
	}
	for i, code := range wantOrder {
		if p.Ratios[i].Code != code {
			t.Errorf("Ratios[%d].Code = %q, want %q", i, p.Ratios[i].Code, code)
		}
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("DefaultPolicy().Validate() unexpected error: %v", err)
	}
}

func TestPolicyValidateRejections(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(p *Policy)
	}{
		{
			name:   "empty version",
			mutate: func(p *Policy) { p.Version = "" },
		},
		{
			name:   "whitespace version",
			mutate: func(p *Policy) { p.Version = "   " },
		},
		{
			name:   "zero min periods",
			mutate: func(p *Policy) { p.MinPeriods = 0 },
		},
		{
			name:   "zero max statement age",
			mutate: func(p *Policy) { p.MaxStatementAgeMonths = 0 },
		},
		{
			name:   "non-positive material restatement pct",
			mutate: func(p *Policy) { p.MaterialRestatementPct = 0 },
		},
		{
			name:   "non-finite material restatement pct",
			mutate: func(p *Policy) { p.MaterialRestatementPct = math.NaN() },
		},
		{
			name: "duplicate ratio code",
			mutate: func(p *Policy) {
				p.Ratios = append(p.Ratios, p.Ratios[0])
			},
		},
		{
			name: "unknown ratio code",
			mutate: func(p *Policy) {
				p.Ratios[0].Code = "mystery_ratio"
			},
		},
		{
			name: "lower-is-worse thresholds equal",
			mutate: func(p *Policy) {
				// current_ratio: higher is better, watch > elevated > high
				p.Ratios[0].Elevated = p.Ratios[0].Watch
			},
		},
		{
			name: "lower-is-worse thresholds reversed",
			mutate: func(p *Policy) {
				p.Ratios[0].Watch = 1.0
				p.Ratios[0].Elevated = 1.2
				p.Ratios[0].High = 1.5
			},
		},
		{
			name: "higher-is-worse thresholds equal",
			mutate: func(p *Policy) {
				// debt_to_equity is index 2: watch < elevated < high
				p.Ratios[2].Elevated = p.Ratios[2].High
			},
		},
		{
			name: "higher-is-worse thresholds reversed",
			mutate: func(p *Policy) {
				p.Ratios[2].Watch = 4
				p.Ratios[2].Elevated = 3
				p.Ratios[2].High = 2
			},
		},
		{
			name: "plausible min equals max",
			mutate: func(p *Policy) {
				p.Ratios[0].PlausibleMin = 10
				p.Ratios[0].PlausibleMax = 10
			},
		},
		{
			name: "plausible min greater than max",
			mutate: func(p *Policy) {
				p.Ratios[0].PlausibleMin = 25
				p.Ratios[0].PlausibleMax = 20
			},
		},
		{
			name: "non-finite threshold",
			mutate: func(p *Policy) {
				p.Ratios[0].Watch = math.Inf(1)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := DefaultPolicy()
			p.Ratios = append([]RatioPolicy(nil), p.Ratios...)
			tc.mutate(&p)
			if err := p.Validate(); err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}

func TestPolicyThresholdBoundarySemantics(t *testing.T) {
	// Strict comparisons: a value exactly equal to a threshold is NOT past it.
	p := DefaultPolicy()
	byCode := map[string]RatioPolicy{}
	for _, rp := range p.Ratios {
		byCode[rp.Code] = rp
	}

	tests := []struct {
		name string
		code string
		val  float64
		want Severity
		hit  bool
	}{
		// current_ratio (lower is worse): watch < 1.5, elevated < 1.2, high < 1.0
		{"current exactly watch", "current_ratio", 1.5, "", false},
		{"current just below watch", "current_ratio", 1.4999, SeverityWatch, true},
		{"current exactly elevated", "current_ratio", 1.2, SeverityWatch, true},
		{"current just below elevated", "current_ratio", 1.1999, SeverityElevated, true},
		{"current exactly high", "current_ratio", 1.0, SeverityElevated, true},
		{"current just below high", "current_ratio", 0.9999, SeverityHigh, true},

		// net_margin (lower is worse): watch < 0.05, elevated < 0.02, high < 0
		{"margin exactly watch", "net_margin", 0.05, "", false},
		{"margin exactly elevated", "net_margin", 0.02, SeverityWatch, true},
		{"margin exactly zero", "net_margin", 0.0, SeverityElevated, true},
		{"margin loss below zero", "net_margin", -0.0001, SeverityHigh, true},

		// debt_to_equity (higher is worse): watch > 2, elevated > 3, high > 4
		{"dte exactly watch", "debt_to_equity", 2.0, "", false},
		{"dte just above watch", "debt_to_equity", 2.0001, SeverityWatch, true},
		{"dte exactly elevated", "debt_to_equity", 3.0, SeverityWatch, true},
		{"dte just above elevated", "debt_to_equity", 3.0001, SeverityElevated, true},
		{"dte exactly high", "debt_to_equity", 4.0, SeverityElevated, true},
		{"dte just above high", "debt_to_equity", 4.0001, SeverityHigh, true},

		// debt_service_to_income (higher is worse): > 0.35 / > 0.43 / > 0.50
		{"dsti exactly watch", "debt_service_to_income", 0.35, "", false},
		{"dsti just above watch", "debt_service_to_income", 0.3501, SeverityWatch, true},
		{"dsti exactly elevated", "debt_service_to_income", 0.43, SeverityWatch, true},
		{"dsti exactly high", "debt_service_to_income", 0.50, SeverityElevated, true},
		{"dsti just above high", "debt_service_to_income", 0.5001, SeverityHigh, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rp := byCode[tc.code]
			gotSev, gotHit := anClassifySeverity(rp, tc.val)
			if gotHit != tc.hit || gotSev != tc.want {
				t.Fatalf("anClassifySeverity(%s, %v) = (%q, %v), want (%q, %v)", tc.code, tc.val, gotSev, gotHit, tc.want, tc.hit)
			}
		})
	}
}
