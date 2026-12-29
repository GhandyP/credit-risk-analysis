package main

import (
	"fmt"
	"sort"
	"strings"
)

func anEvidenceUnion(inputs []InputRef) []string {
	var all []string
	for _, in := range inputs {
		all = append(all, in.EvidenceIDs...)
	}
	return anSortedUniqueStrings(all)
}

func anRatioRiskSummary(rp RatioPolicy, val float64, sev Severity, policyVersion string) string {
	threshold := anThresholdForSeverity(rp, sev)
	direction := "below"
	if rp.HigherIsWorse {
		direction = "above"
	}
	return fmt.Sprintf("%s %.4f is %s the %s threshold %.4f under %s.", rp.Name, Round4(val), direction, sev, threshold, policyVersion)
}

func anFindGapIDs(gaps []Gap, code, period string) []string {
	var out []string
	for _, g := range gaps {
		if g.Code == code && (period == "" || g.Period == period) {
			out = append(out, g.ID)
		}
	}
	sort.Strings(out)
	return out
}

func anMatchingUnknownGapIDs(ratio Ratio, prevPeriod string, gaps []Gap) []string {
	if ratio.Code == "debt_service_to_income" {
		seen := map[string]bool{}
		var out []string
		for _, g := range gaps {
			if g.Code == "liabilities_not_listed" || g.Code == "income_not_provided" || (g.Code == "missing_input" && g.Period == "current") {
				if !seen[g.ID] {
					seen[g.ID] = true
					out = append(out, g.ID)
				}
			}
		}
		sort.Strings(out)
		return out
	}

	needed := map[string]bool{}
	for _, f := range anRatioInputs(ratio.Code) {
		needed[f] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, g := range gaps {
		if g.Code != "missing_input" {
			continue
		}
		match := g.Period == ratio.Period && needed[g.Field]
		if !match && ratio.Code == "revenue_growth" && prevPeriod != "" && g.Period == prevPeriod && g.Field == "revenue" {
			match = true
		}
		if match && !seen[g.ID] {
			seen[g.ID] = true
			out = append(out, g.ID)
		}
	}
	sort.Strings(out)
	return out
}

func anBuildRisks(periods []Statement, out anRatioOutput, gaps []Gap, restatements []anRestatementMeta, p Policy) []Risk {
	risks := []Risk{}
	latest := periods[len(periods)-1]
	prevPeriod := ""
	if len(periods) >= 2 {
		prevPeriod = periods[len(periods)-2].Period
	}

	rpByCode := make(map[string]RatioPolicy, len(p.Ratios))
	for _, rp := range p.Ratios {
		rpByCode[rp.Code] = rp
	}
	ratioByID := make(map[string]Ratio, len(out.ratios))
	for _, r := range out.ratios {
		ratioByID[r.ID] = r
	}

	// Ratio-based risks:
	// - latest period for standard period ratios
	// - any period for revenue_growth
	// - "current" for debt_service_to_income
	// - any period for unusual_ratio
	// - latest or "current" for unknown missing_input ratios
	for _, r := range out.ratios {
		rp, ok := rpByCode[r.Code]
		if !ok {
			continue
		}

		if r.Status == RatioComputed && r.Value != nil {
			raw := out.rawVal[r.ID]
			emitThreshold := r.Period == latest.Period || r.Code == "revenue_growth" || r.Code == "debt_service_to_income"
			if emitThreshold {
				if sev, hit := anClassifySeverity(rp, raw); hit {
					risks = append(risks, Risk{
						Code:        rp.RiskCode,
						Severity:    sev,
						Period:      r.Period,
						Summary:     anRatioRiskSummary(rp, raw, sev, p.Version),
						RatioIDs:    []string{r.ID},
						EvidenceIDs: anEvidenceUnion(r.Inputs),
						GapIDs:      []string{},
					})
				}
			}
			if r.Unusual {
				risks = append(risks, Risk{
					Code:        "unusual_ratio",
					Severity:    SeverityWatch,
					Period:      r.Period,
					Summary:     fmt.Sprintf("%s %.4f in period %s falls outside the plausible range [%.4f, %.4f].", rp.Name, *r.Value, r.Period, rp.PlausibleMin, rp.PlausibleMax),
					RatioIDs:    []string{r.ID},
					EvidenceIDs: anEvidenceUnion(r.Inputs),
					GapIDs:      []string{},
				})
			}
		}

		if r.Status == RatioUnknown && r.UnknownReason == "missing_input" && (r.Period == latest.Period || r.Period == "current") {
			gapIDs := anMatchingUnknownGapIDs(r, prevPeriod, gaps)
			risks = append(risks, Risk{
				Code:        r.Code + "_unknown",
				Severity:    SeverityInfo,
				Period:      r.Period,
				Summary:     fmt.Sprintf("%s for period %s could not be computed due to missing input data.", rp.Name, r.Period),
				RatioIDs:    []string{r.ID},
				EvidenceIDs: []string{},
				GapIDs:      gapIDs,
				Unknown:     true,
			})
		}
	}

	latestEv := anSortedUniqueStrings(latest.EvidenceIDs)

	if latest.Equity != nil && *latest.Equity < 0 {
		ratioIDs := []string{}
		if _, ok := ratioByID["debt_to_equity@"+latest.Period]; ok {
			ratioIDs = append(ratioIDs, "debt_to_equity@"+latest.Period)
		}
		unknown := len(ratioIDs) == 0 && len(latestEv) == 0
		gapIDs := []string{}
		if unknown {
			gapIDs = anFindGapIDs(gaps, "missing_evidence_reference", latest.Period)
		}
		risks = append(risks, Risk{
			Code:        "negative_equity",
			Severity:    SeverityHigh,
			Period:      latest.Period,
			Summary:     fmt.Sprintf("Equity is negative (%.2f) in the latest period %s.", *latest.Equity, latest.Period),
			RatioIDs:    ratioIDs,
			EvidenceIDs: latestEv,
			GapIDs:      gapIDs,
			Unknown:     unknown,
		})
	}

	if latest.EBIT != nil && latest.DepreciationAmortization != nil {
		ebitda := *latest.EBIT + *latest.DepreciationAmortization
		if ebitda <= 0 {
			ratioIDs := []string{}
			if _, ok := ratioByID["net_debt_to_ebitda@"+latest.Period]; ok {
				ratioIDs = append(ratioIDs, "net_debt_to_ebitda@"+latest.Period)
			}
			unknown := len(ratioIDs) == 0 && len(latestEv) == 0
			gapIDs := []string{}
			if unknown {
				gapIDs = anFindGapIDs(gaps, "missing_evidence_reference", latest.Period)
			}
			risks = append(risks, Risk{
				Code:        "non_positive_ebitda",
				Severity:    SeverityHigh,
				Period:      latest.Period,
				Summary:     fmt.Sprintf("EBITDA is non-positive (%.2f) in the latest period %s.", ebitda, latest.Period),
				RatioIDs:    ratioIDs,
				EvidenceIDs: latestEv,
				GapIDs:      gapIDs,
				Unknown:     unknown,
			})
		}
	}

	if latest.Basis == BasisManagement {
		unknown := len(latestEv) == 0
		gapIDs := []string{}
		if unknown {
			gapIDs = anFindGapIDs(gaps, "missing_evidence_reference", latest.Period)
		}
		risks = append(risks, Risk{
			Code:        "unaudited_statements",
			Severity:    SeverityWatch,
			Period:      latest.Period,
			Summary:     fmt.Sprintf("Latest financial statement for period %s is prepared on a management (unaudited) basis.", latest.Period),
			RatioIDs:    []string{},
			EvidenceIDs: latestEv,
			GapIDs:      gapIDs,
			Unknown:     unknown,
		})
	}

	for _, rm := range restatements {
		rs := rm.restatement
		if !rs.Material {
			continue
		}
		sev := SeverityWatch
		summary := fmt.Sprintf("Period %s had an explained material restatement from revision %d to revision %d.", rs.Period, rs.FromRevision, rs.ToRevision)
		gapIDs := []string{}
		if !rs.Explained {
			sev = SeverityElevated
			summary = fmt.Sprintf("Period %s had an unexplained material restatement from revision %d to revision %d.", rs.Period, rs.FromRevision, rs.ToRevision)
			gapIDs = append(gapIDs, anFindGapIDs(gaps, "restatement_unexplained", rs.Period)...)
		}
		evIDs := anSortedUniqueStrings(rm.newStmt.EvidenceIDs)
		unknown := len(evIDs) == 0
		if unknown {
			gapIDs = append(gapIDs, anFindGapIDs(gaps, "missing_evidence_reference", rs.Period)...)
		}
		gapIDs = anSortedUniqueStrings(gapIDs)
		risks = append(risks, Risk{
			Code:        "material_restatement",
			Severity:    sev,
			Period:      rs.Period,
			Summary:     summary,
			RatioIDs:    []string{},
			EvidenceIDs: evIDs,
			GapIDs:      gapIDs,
			Unknown:     unknown,
		})
	}

	sort.Slice(risks, func(i, j int) bool {
		ri, rj := risks[i].Severity.Rank(), risks[j].Severity.Rank()
		if ri != rj {
			return ri > rj
		}
		if risks[i].Code != risks[j].Code {
			return risks[i].Code < risks[j].Code
		}
		if risks[i].Period != risks[j].Period {
			return risks[i].Period < risks[j].Period
		}
		li, lj := strings.Join(risks[i].RatioIDs, ","), strings.Join(risks[j].RatioIDs, ",")
		if li != lj {
			return li < lj
		}
		return risks[i].Summary < risks[j].Summary
	})

	for i := range risks {
		risks[i].ID = fmt.Sprintf("R%d", i+1)
	}
	return risks
}
