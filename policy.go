package main

import (
	"fmt"
	"math"
	"strings"
)

// PolicyVersion identifies the default deterministic credit-review policy.
const PolicyVersion = "credit-policy-v1"

// RatioPolicy defines calculation metadata, threshold tiers, and plausibility
// bounds for one supported credit ratio.
type RatioPolicy struct {
	Code          string
	Name          string
	Formula       string
	Unit          string
	RiskCode      string
	HigherIsWorse bool
	Watch         float64
	Elevated      float64
	High          float64
	PlausibleMin  float64
	PlausibleMax  float64
}

// Policy holds versioned thresholds and completeness rules for Analyze.
type Policy struct {
	Version                string
	Ratios                 []RatioPolicy
	MinPeriods             int
	MaxStatementAgeMonths  int
	MaterialRestatementPct float64
}

var anKnownRatioCodes = map[string]bool{
	"current_ratio":          true,
	"quick_ratio":            true,
	"debt_to_equity":         true,
	"interest_coverage":      true,
	"net_margin":             true,
	"dscr":                   true,
	"net_debt_to_ebitda":     true,
	"revenue_growth":         true,
	"debt_service_to_income": true,
}

// DefaultPolicy returns the baseline versioned credit-review policy.
func DefaultPolicy() Policy {
	return Policy{
		Version:                PolicyVersion,
		MinPeriods:             3,
		MaxStatementAgeMonths:  18,
		MaterialRestatementPct: 0.10,
		Ratios: []RatioPolicy{
			{
				Code:          "current_ratio",
				Name:          "Current Ratio",
				Formula:       "currentAssets / currentLiabilities",
				Unit:          "x",
				RiskCode:      "weak_liquidity",
				HigherIsWorse: false,
				Watch:         1.5,
				Elevated:      1.2,
				High:          1.0,
				PlausibleMin:  0.05,
				PlausibleMax:  20,
			},
			{
				Code:          "quick_ratio",
				Name:          "Quick Ratio",
				Formula:       "(currentAssets - inventory) / currentLiabilities",
				Unit:          "x",
				RiskCode:      "thin_quick_liquidity",
				HigherIsWorse: false,
				Watch:         1.0,
				Elevated:      0.8,
				High:          0.6,
				PlausibleMin:  0.05,
				PlausibleMax:  20,
			},
			{
				Code:          "debt_to_equity",
				Name:          "Debt to Equity",
				Formula:       "totalLiabilities / equity",
				Unit:          "x",
				RiskCode:      "high_leverage",
				HigherIsWorse: true,
				Watch:         2,
				Elevated:      3,
				High:          4,
				PlausibleMin:  0,
				PlausibleMax:  50,
			},
			{
				Code:          "interest_coverage",
				Name:          "Interest Coverage",
				Formula:       "ebit / interestExpense",
				Unit:          "x",
				RiskCode:      "weak_interest_coverage",
				HigherIsWorse: false,
				Watch:         3,
				Elevated:      2,
				High:          1.5,
				PlausibleMin:  -50,
				PlausibleMax:  200,
			},
			{
				Code:          "net_margin",
				Name:          "Net Margin",
				Formula:       "netIncome / revenue",
				Unit:          "fraction",
				RiskCode:      "thin_margin",
				HigherIsWorse: false,
				Watch:         0.05,
				Elevated:      0.02,
				High:          0,
				PlausibleMin:  -1,
				PlausibleMax:  0.6,
			},
			{
				Code:          "dscr",
				Name:          "Debt Service Coverage Ratio",
				Formula:       "operatingCashFlow / debtServiceDue",
				Unit:          "x",
				RiskCode:      "weak_debt_service_coverage",
				HigherIsWorse: false,
				Watch:         1.5,
				Elevated:      1.25,
				High:          1.0,
				PlausibleMin:  -5,
				PlausibleMax:  50,
			},
			{
				Code:          "net_debt_to_ebitda",
				Name:          "Net Debt to EBITDA",
				Formula:       "(shortTermDebt + longTermDebt - cash) / (ebit + depreciationAmortization)",
				Unit:          "x",
				RiskCode:      "high_net_leverage",
				HigherIsWorse: true,
				Watch:         3,
				Elevated:      4,
				High:          5,
				PlausibleMin:  -20,
				PlausibleMax:  50,
			},
			{
				Code:          "revenue_growth",
				Name:          "Revenue Growth",
				Formula:       "(revenue - prevRevenue) / prevRevenue",
				Unit:          "fraction",
				RiskCode:      "revenue_decline",
				HigherIsWorse: false,
				Watch:         -0.05,
				Elevated:      -0.15,
				High:          -0.30,
				PlausibleMin:  -0.9,
				PlausibleMax:  1.0,
			},
			{
				Code:          "debt_service_to_income",
				Name:          "Debt Service to Income",
				Formula:       "sum(annualDebtService) / sum(recurringAnnualIncome)",
				Unit:          "fraction",
				RiskCode:      "high_debt_burden",
				HigherIsWorse: true,
				Watch:         0.35,
				Elevated:      0.43,
				High:          0.50,
				PlausibleMin:  0,
				PlausibleMax:  5,
			},
		},
	}
}

func anIsFiniteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func anIsKnownRatioCode(code string) bool {
	return anKnownRatioCodes[code]
}

// Validate checks that policy metadata, ratio codes, monotonic thresholds, and
// plausibility ranges are well-formed.
func (p Policy) Validate() error {
	if strings.TrimSpace(p.Version) == "" {
		return fmt.Errorf("policy version is required")
	}
	if p.MinPeriods < 1 {
		return fmt.Errorf("policy minPeriods must be >= 1, got %d", p.MinPeriods)
	}
	if p.MaxStatementAgeMonths < 1 {
		return fmt.Errorf("policy maxStatementAgeMonths must be >= 1, got %d", p.MaxStatementAgeMonths)
	}
	if !anIsFiniteFloat(p.MaterialRestatementPct) || p.MaterialRestatementPct <= 0 {
		return fmt.Errorf("policy materialRestatementPct must be finite and > 0, got %v", p.MaterialRestatementPct)
	}
	seen := make(map[string]bool, len(p.Ratios))
	for i, rp := range p.Ratios {
		if !anIsKnownRatioCode(rp.Code) {
			return fmt.Errorf("policy ratios[%d]: unknown ratio code %q", i, rp.Code)
		}
		if seen[rp.Code] {
			return fmt.Errorf("policy ratios[%d]: duplicate ratio code %q", i, rp.Code)
		}
		seen[rp.Code] = true
		if !anIsFiniteFloat(rp.Watch) || !anIsFiniteFloat(rp.Elevated) || !anIsFiniteFloat(rp.High) {
			return fmt.Errorf("policy ratio %s: thresholds must be finite", rp.Code)
		}
		if !anIsFiniteFloat(rp.PlausibleMin) || !anIsFiniteFloat(rp.PlausibleMax) {
			return fmt.Errorf("policy ratio %s: plausible bounds must be finite", rp.Code)
		}
		if rp.PlausibleMin >= rp.PlausibleMax {
			return fmt.Errorf("policy ratio %s: plausible min (%v) must be < max (%v)", rp.Code, rp.PlausibleMin, rp.PlausibleMax)
		}
		if rp.HigherIsWorse {
			if !(rp.Watch < rp.Elevated && rp.Elevated < rp.High) {
				return fmt.Errorf("policy ratio %s: thresholds must satisfy watch < elevated < high", rp.Code)
			}
		} else {
			if !(rp.Watch > rp.Elevated && rp.Elevated > rp.High) {
				return fmt.Errorf("policy ratio %s: thresholds must satisfy watch > elevated > high", rp.Code)
			}
		}
	}
	return nil
}

func anRatioInputs(code string) []string {
	switch code {
	case "current_ratio":
		return []string{"currentAssets", "currentLiabilities"}
	case "quick_ratio":
		return []string{"currentAssets", "inventory", "currentLiabilities"}
	case "debt_to_equity":
		return []string{"totalLiabilities", "equity"}
	case "interest_coverage":
		return []string{"ebit", "interestExpense"}
	case "net_margin":
		return []string{"netIncome", "revenue"}
	case "dscr":
		return []string{"operatingCashFlow", "debtServiceDue"}
	case "net_debt_to_ebitda":
		return []string{"shortTermDebt", "longTermDebt", "cash", "ebit", "depreciationAmortization"}
	case "revenue_growth":
		return []string{"revenue"}
	default:
		return nil
	}
}

func anClassifySeverity(rp RatioPolicy, val float64) (Severity, bool) {
	if rp.HigherIsWorse {
		switch {
		case val > rp.High:
			return SeverityHigh, true
		case val > rp.Elevated:
			return SeverityElevated, true
		case val > rp.Watch:
			return SeverityWatch, true
		}
		return "", false
	}
	switch {
	case val < rp.High:
		return SeverityHigh, true
	case val < rp.Elevated:
		return SeverityElevated, true
	case val < rp.Watch:
		return SeverityWatch, true
	}
	return "", false
}

func anThresholdForSeverity(rp RatioPolicy, sev Severity) float64 {
	switch sev {
	case SeverityHigh:
		return rp.High
	case SeverityElevated:
		return rp.Elevated
	default:
		return rp.Watch
	}
}
