package main

import (
	"fmt"
	"sort"
)

func anSortedUniqueStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func anPeriodRevisions(periods []Statement) map[string][]Statement {
	grouped := make(map[string][]Statement)
	for _, s := range periods {
		grouped[s.Period] = append(grouped[s.Period], s)
	}
	for p := range grouped {
		revs := grouped[p]
		sort.Slice(revs, func(i, j int) bool {
			return revs[i].Revision < revs[j].Revision
		})
		grouped[p] = revs
	}
	return grouped
}

func anLatestPeriods(grouped map[string][]Statement) []Statement {
	out := make([]Statement, 0, len(grouped))
	for _, revs := range grouped {
		out = append(out, revs[len(revs)-1])
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].EndDate != out[j].EndDate {
			return out[i].EndDate < out[j].EndDate
		}
		return out[i].Period < out[j].Period
	})
	return out
}

func anNewRatioBase(rp RatioPolicy, period string) Ratio {
	return Ratio{
		ID:      rp.Code + "@" + period,
		Code:    rp.Code,
		Name:    rp.Name,
		Period:  period,
		Formula: rp.Formula,
		Unit:    rp.Unit,
		Inputs:  []InputRef{},
	}
}

func anMakeInput(field, period string, val float64, evIDs []string) InputRef {
	return InputRef{
		Field:       field,
		Period:      period,
		Value:       val,
		EvidenceIDs: anSortedUniqueStrings(evIDs),
	}
}

func anFinalizeComputed(r *Ratio, rp RatioPolicy, raw float64, inputs []InputRef) Ratio {
	v := Round4(raw)
	r.Status = RatioComputed
	r.Value = &v
	r.UnknownReason = ""
	r.Unusual = raw < rp.PlausibleMin || raw > rp.PlausibleMax
	r.Inputs = inputs
	return *r
}

func anFinalizeMissing(r *Ratio, inputs []InputRef) Ratio {
	r.Status = RatioUnknown
	r.Value = nil
	r.UnknownReason = "missing_input"
	r.Unusual = false
	r.Inputs = inputs
	return *r
}

func anFinalizeNotMeaningful(r *Ratio, reason string, inputs []InputRef) Ratio {
	r.Status = RatioNotMeaningful
	r.Value = nil
	r.UnknownReason = reason
	r.Unusual = false
	r.Inputs = inputs
	return *r
}

type anRatioOutput struct {
	ratios []Ratio
	rawVal map[string]float64
}

func anComputeRatios(f CreditFile, periods []Statement, p Policy) anRatioOutput {
	res := anRatioOutput{
		ratios: []Ratio{},
		rawVal: make(map[string]float64),
	}
	var dstiPolicy *RatioPolicy
	for i := range p.Ratios {
		if p.Ratios[i].Code == "debt_service_to_income" {
			cp := p.Ratios[i]
			dstiPolicy = &cp
			break
		}
	}

	for idx, stmt := range periods {
		var prev *Statement
		if idx > 0 {
			prev = &periods[idx-1]
		}
		for _, rp := range p.Ratios {
			if rp.Code == "debt_service_to_income" {
				continue
			}
			if rp.Code == "revenue_growth" {
				if prev == nil {
					continue
				}
				r, raw, ok := anComputeRevenueGrowth(rp, *prev, stmt)
				res.ratios = append(res.ratios, r)
				if ok {
					res.rawVal[r.ID] = raw
				}
				continue
			}
			r, raw, ok := anComputePeriodRatio(rp, stmt)
			res.ratios = append(res.ratios, r)
			if ok {
				res.rawVal[r.ID] = raw
			}
		}
	}

	if dstiPolicy != nil {
		r, raw, ok := anComputeDSTI(*dstiPolicy, f)
		res.ratios = append(res.ratios, r)
		if ok {
			res.rawVal[r.ID] = raw
		}
	}
	return res
}

func anPresentInputs(stmt Statement, fields []string) ([]InputRef, bool) {
	inputs := make([]InputRef, 0, len(fields))
	complete := true
	for _, name := range fields {
		ptr, _ := stmt.Field(name)
		if ptr == nil {
			complete = false
			continue
		}
		inputs = append(inputs, anMakeInput(name, stmt.Period, *ptr, stmt.EvidenceIDs))
	}
	return inputs, complete
}

func anComputePeriodRatio(rp RatioPolicy, stmt Statement) (Ratio, float64, bool) {
	r := anNewRatioBase(rp, stmt.Period)
	inputs, ok := anPresentInputs(stmt, anRatioInputs(rp.Code))
	if !ok {
		return anFinalizeMissing(&r, inputs), 0, false
	}

	var raw float64
	switch rp.Code {
	case "current_ratio":
		denom := *stmt.CurrentLiabilities
		if denom == 0 {
			return anFinalizeNotMeaningful(&r, "zero_denominator", inputs), 0, false
		}
		if denom < 0 {
			return anFinalizeNotMeaningful(&r, "non_positive_denominator", inputs), 0, false
		}
		raw = *stmt.CurrentAssets / denom

	case "quick_ratio":
		denom := *stmt.CurrentLiabilities
		if denom == 0 {
			return anFinalizeNotMeaningful(&r, "zero_denominator", inputs), 0, false
		}
		if denom < 0 {
			return anFinalizeNotMeaningful(&r, "non_positive_denominator", inputs), 0, false
		}
		raw = (*stmt.CurrentAssets - *stmt.Inventory) / denom

	case "debt_to_equity":
		if *stmt.Equity <= 0 {
			return anFinalizeNotMeaningful(&r, "non_positive_denominator", inputs), 0, false
		}
		raw = *stmt.TotalLiabilities / *stmt.Equity

	case "interest_coverage":
		denom := *stmt.InterestExpense
		if denom == 0 {
			return anFinalizeNotMeaningful(&r, "zero_denominator", inputs), 0, false
		}
		if denom < 0 {
			return anFinalizeNotMeaningful(&r, "non_positive_denominator", inputs), 0, false
		}
		raw = *stmt.EBIT / denom

	case "net_margin":
		if *stmt.Revenue <= 0 {
			return anFinalizeNotMeaningful(&r, "non_positive_denominator", inputs), 0, false
		}
		raw = *stmt.NetIncome / *stmt.Revenue

	case "dscr":
		if *stmt.DebtServiceDue <= 0 {
			return anFinalizeNotMeaningful(&r, "non_positive_denominator", inputs), 0, false
		}
		raw = *stmt.OperatingCashFlow / *stmt.DebtServiceDue

	case "net_debt_to_ebitda":
		ebitda := *stmt.EBIT + *stmt.DepreciationAmortization
		if ebitda <= 0 {
			return anFinalizeNotMeaningful(&r, "non_positive_denominator", inputs), 0, false
		}
		netDebt := *stmt.ShortTermDebt + *stmt.LongTermDebt - *stmt.Cash
		raw = netDebt / ebitda
	}

	return anFinalizeComputed(&r, rp, raw, inputs), raw, true
}

func anComputeRevenueGrowth(rp RatioPolicy, prev, cur Statement) (Ratio, float64, bool) {
	r := anNewRatioBase(rp, cur.Period)
	inputs := make([]InputRef, 0, 2)
	if prev.Revenue != nil {
		inputs = append(inputs, anMakeInput("revenue", prev.Period, *prev.Revenue, prev.EvidenceIDs))
	}
	if cur.Revenue != nil {
		inputs = append(inputs, anMakeInput("revenue", cur.Period, *cur.Revenue, cur.EvidenceIDs))
	}
	if prev.Revenue == nil || cur.Revenue == nil {
		return anFinalizeMissing(&r, inputs), 0, false
	}
	if cur.Months != prev.Months {
		return anFinalizeNotMeaningful(&r, "period_length_mismatch", inputs), 0, false
	}
	if *prev.Revenue <= 0 {
		return anFinalizeNotMeaningful(&r, "non_positive_denominator", inputs), 0, false
	}
	raw := (*cur.Revenue - *prev.Revenue) / *prev.Revenue
	return anFinalizeComputed(&r, rp, raw, inputs), raw, true
}

func anComputeDSTI(rp RatioPolicy, f CreditFile) (Ratio, float64, bool) {
	r := anNewRatioBase(rp, "current")
	inputs := []InputRef{}

	liabs := append([]Liability(nil), f.Liabilities...)
	sort.Slice(liabs, func(i, j int) bool { return liabs[i].ID < liabs[j].ID })

	incomes := append([]IncomeItem(nil), f.Income...)
	sort.Slice(incomes, func(i, j int) bool { return incomes[i].ID < incomes[j].ID })

	missingLiab := len(liabs) == 0
	var debtSum float64
	for _, l := range liabs {
		if l.AnnualDebtService == nil {
			missingLiab = true
			continue
		}
		debtSum += *l.AnnualDebtService
		field := fmt.Sprintf("liabilities[%s].annualDebtService", l.ID)
		inputs = append(inputs, anMakeInput(field, "current", *l.AnnualDebtService, l.EvidenceIDs))
	}

	var incomeSum float64
	recurringCount := 0
	for _, it := range incomes {
		if !it.Recurring || it.AnnualAmount == nil {
			continue
		}
		recurringCount++
		incomeSum += *it.AnnualAmount
		field := fmt.Sprintf("income[%s].annualAmount", it.ID)
		inputs = append(inputs, anMakeInput(field, "current", *it.AnnualAmount, it.EvidenceIDs))
	}

	if missingLiab || recurringCount == 0 {
		return anFinalizeMissing(&r, inputs), 0, false
	}
	if incomeSum <= 0 {
		return anFinalizeNotMeaningful(&r, "zero_denominator", inputs), 0, false
	}
	raw := debtSum / incomeSum
	return anFinalizeComputed(&r, rp, raw, inputs), raw, true
}
