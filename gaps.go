package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type anRestatementMeta struct {
	restatement Restatement
	newStmt     Statement
}

func anParseISODateUTC(s string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), nil
}

func anIsStale(endDateStr string, asOf time.Time, maxMonths int) bool {
	endDate, err := anParseISODateUTC(endDateStr)
	if err != nil {
		return false
	}
	asOfUTC := asOf.UTC()
	asOfDay := time.Date(asOfUTC.Year(), asOfUTC.Month(), asOfUTC.Day(), 0, 0, 0, 0, time.UTC)
	cutoff := asOfDay.AddDate(0, -maxMonths, 0)
	return endDate.Before(cutoff)
}

func anAnalyzeRestatements(grouped map[string][]Statement, periods []Statement, p Policy) []anRestatementMeta {
	out := make([]anRestatementMeta, 0)
	for _, latest := range periods {
		revs := grouped[latest.Period]
		if len(revs) < 2 {
			continue
		}
		oldStmt := revs[len(revs)-2]
		newStmt := revs[len(revs)-1]
		changes := []FieldChange{}
		material := false
		for _, name := range StatementFieldNames {
			oldPtr, _ := oldStmt.Field(name)
			newPtr, _ := newStmt.Field(name)
			if oldPtr == nil || newPtr == nil {
				continue
			}
			if *oldPtr == *newPtr {
				continue
			}
			var rawDelta float64
			if *oldPtr == 0 && *newPtr != 0 {
				rawDelta = 1
			} else {
				rawDelta = (*newPtr - *oldPtr) / math.Abs(*oldPtr)
			}
			if math.Abs(rawDelta) >= p.MaterialRestatementPct {
				material = true
			}
			changes = append(changes, FieldChange{
				Field:    name,
				Old:      *oldPtr,
				New:      *newPtr,
				DeltaPct: Round4(rawDelta),
			})
		}
		explained := strings.TrimSpace(newStmt.RestatementNote) != ""
		out = append(out, anRestatementMeta{
			restatement: Restatement{
				Period:       newStmt.Period,
				FromRevision: oldStmt.Revision,
				ToRevision:   newStmt.Revision,
				Changes:      changes,
				Material:     material,
				Explained:    explained,
			},
			newStmt: newStmt,
		})
	}
	return out
}

func anBuildWarnings(periods []Statement, restatements []anRestatementMeta) []Warning {
	warnings := []Warning{}
	for _, rm := range restatements {
		rs := rm.restatement
		warnings = append(warnings, Warning{
			Code:    "restated_period",
			Period:  rs.Period,
			Message: fmt.Sprintf("Period %s was restated from revision %d to revision %d (%d field change(s)).", rs.Period, rs.FromRevision, rs.ToRevision, len(rs.Changes)),
		})
	}
	for _, s := range periods {
		if s.Basis == BasisManagement {
			warnings = append(warnings, Warning{
				Code:    "unaudited_statement",
				Period:  s.Period,
				Message: fmt.Sprintf("Period %s uses management-prepared (unaudited) figures.", s.Period),
			})
		}
		if s.Months != 12 {
			warnings = append(warnings, Warning{
				Code:    "period_length",
				Period:  s.Period,
				Message: fmt.Sprintf("Period %s spans %d months rather than 12 months.", s.Period, s.Months),
			})
		}
	}
	sort.Slice(warnings, func(i, j int) bool {
		if warnings[i].Period != warnings[j].Period {
			return warnings[i].Period < warnings[j].Period
		}
		if warnings[i].Code != warnings[j].Code {
			return warnings[i].Code < warnings[j].Code
		}
		return warnings[i].Message < warnings[j].Message
	})
	return warnings
}

func anBuildGaps(f CreditFile, periods []Statement, restatements []anRestatementMeta, p Policy, asOf time.Time) []Gap {
	gaps := []Gap{}
	latest := periods[len(periods)-1]

	if len(periods) < p.MinPeriods {
		gaps = append(gaps, Gap{
			Code:        "insufficient_periods",
			Blocking:    true,
			Description: fmt.Sprintf("Only %d distinct period(s) supplied; policy %s requires at least %d.", len(periods), p.Version, p.MinPeriods),
		})
	}

	// Deduplicated missing_input gaps across all configured ratios.
	missingSeen := map[string]bool{}
	addMissing := func(period, field string) {
		key := period + "|" + field
		if missingSeen[key] {
			return
		}
		missingSeen[key] = true
		gaps = append(gaps, Gap{
			Code:        "missing_input",
			Period:      period,
			Field:       field,
			Blocking:    period == latest.Period,
			Description: fmt.Sprintf("Required field %s is missing for period %s.", field, period),
		})
	}

	for idx, s := range periods {
		for _, rp := range p.Ratios {
			if rp.Code == "debt_service_to_income" {
				continue
			}
			if rp.Code == "revenue_growth" {
				if idx == 0 {
					continue
				}
				if s.Revenue == nil {
					addMissing(s.Period, "revenue")
				}
				if periods[idx-1].Revenue == nil {
					addMissing(periods[idx-1].Period, "revenue")
				}
				continue
			}
			for _, field := range anRatioInputs(rp.Code) {
				if ptr, _ := s.Field(field); ptr == nil {
					addMissing(s.Period, field)
				}
			}
		}
	}

	// Evidence presence, dangling references, and provenance on latest revisions.
	evByID := make(map[string]Evidence, len(f.Evidence))
	for _, ev := range f.Evidence {
		evByID[ev.ID] = ev
	}
	provBlocking := map[string]bool{}
	provPeriod := map[string]string{}

	for _, s := range periods {
		isLatest := s.Period == latest.Period
		if len(s.EvidenceIDs) == 0 {
			gaps = append(gaps, Gap{
				Code:        "missing_evidence_reference",
				Period:      s.Period,
				Field:       "evidenceIds",
				Blocking:    isLatest,
				Description: fmt.Sprintf("Statement for period %s has no evidence references.", s.Period),
			})
			continue
		}
		seenEv := map[string]bool{}
		for _, eid := range anSortedUniqueStrings(s.EvidenceIDs) {
			if seenEv[eid] {
				continue
			}
			seenEv[eid] = true
			ev, ok := evByID[eid]
			if !ok {
				gaps = append(gaps, Gap{
					Code:        "dangling_evidence_reference",
					Period:      s.Period,
					Field:       eid,
					Blocking:    isLatest,
					Description: fmt.Sprintf("Statement for period %s references unknown evidence %s.", s.Period, eid),
				})
				continue
			}
			if strings.TrimSpace(ev.Source) == "" || strings.TrimSpace(ev.ReceivedAt) == "" {
				if isLatest {
					provBlocking[eid] = true
					provPeriod[eid] = s.Period
				} else if _, exists := provPeriod[eid]; !exists {
					provPeriod[eid] = s.Period
				}
			}
		}
	}

	provIDs := make([]string, 0, len(provPeriod))
	for eid := range provPeriod {
		provIDs = append(provIDs, eid)
	}
	sort.Strings(provIDs)
	for _, eid := range provIDs {
		ev := evByID[eid]
		missingFields := []string{}
		if strings.TrimSpace(ev.Source) == "" {
			missingFields = append(missingFields, "source")
		}
		if strings.TrimSpace(ev.ReceivedAt) == "" {
			missingFields = append(missingFields, "receivedAt")
		}
		gaps = append(gaps, Gap{
			Code:        "missing_provenance",
			Period:      provPeriod[eid],
			Field:       eid,
			Blocking:    provBlocking[eid],
			Description: fmt.Sprintf("Evidence %s is missing provenance field(s): %s.", eid, strings.Join(missingFields, ", ")),
		})
	}

	if anIsStale(latest.EndDate, asOf, p.MaxStatementAgeMonths) {
		asOfStr := asOf.UTC().Format("2006-01-02")
		gaps = append(gaps, Gap{
			Code:        "stale_financials",
			Period:      latest.Period,
			Field:       "endDate",
			Blocking:    true,
			Description: fmt.Sprintf("Latest statement period %s ended %s, which is older than %d months before %s.", latest.Period, latest.EndDate, p.MaxStatementAgeMonths, asOfStr),
		})
	}

	hasRecurringIncome := false
	for _, it := range f.Income {
		if it.Recurring && it.AnnualAmount != nil {
			hasRecurringIncome = true
			break
		}
	}
	if !hasRecurringIncome {
		gaps = append(gaps, Gap{
			Code:        "income_not_provided",
			Period:      "current",
			Field:       "income",
			Blocking:    true,
			Description: "No recurring annual income amount was provided.",
		})
	}

	if len(f.Liabilities) == 0 {
		gaps = append(gaps, Gap{
			Code:        "liabilities_not_listed",
			Period:      "current",
			Field:       "liabilities",
			Blocking:    true,
			Description: "No liabilities were listed in the credit file.",
		})
	} else {
		liabs := append([]Liability(nil), f.Liabilities...)
		sort.Slice(liabs, func(i, j int) bool { return liabs[i].ID < liabs[j].ID })
		for _, l := range liabs {
			if l.AnnualDebtService == nil {
				field := fmt.Sprintf("liabilities[%s].annualDebtService", l.ID)
				gaps = append(gaps, Gap{
					Code:        "missing_input",
					Period:      "current",
					Field:       field,
					Blocking:    true,
					Description: fmt.Sprintf("Required field %s is missing for period current.", field),
				})
			}
		}
	}

	for _, rm := range restatements {
		rs := rm.restatement
		if rs.Material && !rs.Explained {
			gaps = append(gaps, Gap{
				Code:        "restatement_unexplained",
				Period:      rs.Period,
				Field:       "restatementNote",
				Blocking:    true,
				Description: fmt.Sprintf("Material restatement in period %s (revision %d to %d) has no explanation note.", rs.Period, rs.FromRevision, rs.ToRevision),
			})
		}
	}

	sort.Slice(gaps, func(i, j int) bool {
		if gaps[i].Blocking != gaps[j].Blocking {
			return gaps[i].Blocking
		}
		if gaps[i].Period != gaps[j].Period {
			return gaps[i].Period < gaps[j].Period
		}
		if gaps[i].Code != gaps[j].Code {
			return gaps[i].Code < gaps[j].Code
		}
		return gaps[i].Field < gaps[j].Field
	})

	for i := range gaps {
		gaps[i].ID = fmt.Sprintf("G%d", i+1)
	}
	return gaps
}

func anGapQuestionText(g Gap, latestEndDate string, p Policy, restatementByPeriod map[string]Restatement) string {
	switch g.Code {
	case "insufficient_periods":
		return fmt.Sprintf("Can the applicant supply financial statements covering at least %d consecutive periods?", p.MinPeriods)
	case "missing_input":
		return fmt.Sprintf("What is the verified %s figure for period %s?", g.Field, g.Period)
	case "missing_evidence_reference":
		return fmt.Sprintf("Which supporting document substantiates the financial statement for period %s?", g.Period)
	case "dangling_evidence_reference":
		return fmt.Sprintf("Can the missing evidence document %s referenced by period %s be supplied?", g.Field, g.Period)
	case "missing_provenance":
		return fmt.Sprintf("What are the source and receipt date for evidence record %s?", g.Field)
	case "stale_financials":
		return fmt.Sprintf("Can more recent financial statements be provided to replace period %s ended %s?", g.Period, latestEndDate)
	case "income_not_provided":
		return "What recurring annual income sources and amounts support debt repayment?"
	case "liabilities_not_listed":
		return "Can a complete schedule of existing liabilities and annual debt service be supplied?"
	case "restatement_unexplained":
		rs := restatementByPeriod[g.Period]
		return fmt.Sprintf("What explains the material restatement of period %s from revision %d to revision %d?", g.Period, rs.FromRevision, rs.ToRevision)
	default:
		return fmt.Sprintf("Can supporting information be provided to resolve gap %s (%s)?", g.ID, g.Code)
	}
}

func anBuildQuestions(gaps []Gap, risks []Risk, latestEndDate string, p Policy, restatements []anRestatementMeta) []Question {
	rsByPeriod := make(map[string]Restatement, len(restatements))
	for _, rm := range restatements {
		rsByPeriod[rm.restatement.Period] = rm.restatement
	}

	questions := make([]Question, 0, len(gaps))
	for _, g := range gaps {
		questions = append(questions, Question{
			GapID: g.ID,
			Text:  anGapQuestionText(g, latestEndDate, p, rsByPeriod),
		})
	}
	for _, r := range risks {
		switch r.Code {
		case "unusual_ratio":
			ref := ""
			if len(r.RatioIDs) > 0 {
				ref = r.RatioIDs[0]
			}
			questions = append(questions, Question{
				RiskID: r.ID,
				Text:   fmt.Sprintf("Is the unusual ratio %s verified by source documentation?", ref),
			})
		case "material_restatement":
			questions = append(questions, Question{
				RiskID: r.ID,
				Text:   fmt.Sprintf("What caused the material restatement in period %s and is it formally reconciled?", r.Period),
			})
		}
	}
	for i := range questions {
		questions[i].ID = fmt.Sprintf("Q%d", i+1)
	}
	return questions
}
