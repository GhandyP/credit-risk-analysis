package main

import (
	"fmt"
	"sort"
	"time"
)

// Analyze runs the deterministic credit-review engine over f using policy p as
// of the supplied reference date. It never uses the wall clock and never emits
// a credit decision.
func Analyze(f CreditFile, p Policy, asOf time.Time) (CreditReview, error) {
	if err := ValidateCreditFile(f); err != nil {
		return CreditReview{}, fmt.Errorf("invalid credit file: %w", err)
	}
	if err := p.Validate(); err != nil {
		return CreditReview{}, fmt.Errorf("invalid policy: %w", err)
	}

	grouped := anPeriodRevisions(f.Periods)
	periods := anLatestPeriods(grouped)
	latest := periods[len(periods)-1]

	restatementMeta := anAnalyzeRestatements(grouped, periods, p)
	restatements := make([]Restatement, len(restatementMeta))
	for i, rm := range restatementMeta {
		restatements[i] = rm.restatement
	}

	warnings := anBuildWarnings(periods, restatementMeta)
	ratioOut := anComputeRatios(f, periods, p)
	gaps := anBuildGaps(f, periods, restatementMeta, p, asOf)
	risks := anBuildRisks(periods, ratioOut, gaps, restatementMeta, p)
	questions := anBuildQuestions(gaps, risks, latest.EndDate, p, restatementMeta)

	blockingIDs := []string{}
	for _, g := range gaps {
		if g.Blocking {
			blockingIDs = append(blockingIDs, g.ID)
		}
	}
	conclusion := Conclusion{
		Status:         StatusReadyForReview,
		BlockingGapIDs: []string{},
		Statement:      "Evidence is sufficient for human review. This is not a credit decision.",
	}
	if len(blockingIDs) > 0 {
		conclusion = Conclusion{
			Status:         StatusIncomplete,
			BlockingGapIDs: blockingIDs,
			Statement:      fmt.Sprintf("Evidence is incomplete: %d blocking gap(s) prevent a definitive conclusion. This tool makes no credit decision.", len(blockingIDs)),
		}
	}

	review := CreditReview{
		FileID:         f.FileID,
		SubjectRef:     f.SubjectRef,
		Currency:       f.Currency,
		AsOf:           asOf.UTC().Format("2006-01-02"),
		Version:        ReviewVersion,
		PolicyVersion:  p.Version,
		SchemaVersion:  SchemaVersion,
		ReviewRequired: true,
		Ratios:         ratioOut.ratios,
		Risks:          risks,
		Gaps:           gaps,
		Questions:      questions,
		Warnings:       warnings,
		Restatements:   restatements,
		Conclusion:     conclusion,
	}.Normalized()

	if err := ValidateReview(review); err != nil {
		return CreditReview{}, fmt.Errorf("internal review invariant violation: %w", err)
	}
	return review, nil
}

// ReviewDiff summarizes deterministic changes between two CreditReview outputs.
type ReviewDiff struct {
	PolicyVersionChanged bool
	ReviewVersionChanged bool
	AddedRisks           []string
	RemovedRisks         []string
	ChangedRatios        []string
}

// DiffReviews compares prev and next reviews. Risks are keyed by Code+"@"+Period;
// ratios are keyed by ID and flagged when presence, status, or value changes.
// All output slices are sorted.
func DiffReviews(prev, next CreditReview) ReviewDiff {
	prevRisks := make(map[string]bool, len(prev.Risks))
	for _, r := range prev.Risks {
		prevRisks[r.Code+"@"+r.Period] = true
	}
	nextRisks := make(map[string]bool, len(next.Risks))
	for _, r := range next.Risks {
		nextRisks[r.Code+"@"+r.Period] = true
	}

	added := []string{}
	for k := range nextRisks {
		if !prevRisks[k] {
			added = append(added, k)
		}
	}
	sort.Strings(added)

	removed := []string{}
	for k := range prevRisks {
		if !nextRisks[k] {
			removed = append(removed, k)
		}
	}
	sort.Strings(removed)

	prevRatios := make(map[string]Ratio, len(prev.Ratios))
	for _, r := range prev.Ratios {
		prevRatios[r.ID] = r
	}
	nextRatios := make(map[string]Ratio, len(next.Ratios))
	for _, r := range next.Ratios {
		nextRatios[r.ID] = r
	}

	allRatioIDs := make(map[string]bool, len(prevRatios)+len(nextRatios))
	for id := range prevRatios {
		allRatioIDs[id] = true
	}
	for id := range nextRatios {
		allRatioIDs[id] = true
	}

	changed := []string{}
	for id := range allRatioIDs {
		a, okA := prevRatios[id]
		b, okB := nextRatios[id]
		if okA != okB {
			changed = append(changed, id)
			continue
		}
		if a.Status != b.Status {
			changed = append(changed, id)
			continue
		}
		if (a.Value == nil) != (b.Value == nil) {
			changed = append(changed, id)
			continue
		}
		if a.Value != nil && b.Value != nil && *a.Value != *b.Value {
			changed = append(changed, id)
		}
	}
	sort.Strings(changed)

	return ReviewDiff{
		PolicyVersionChanged: prev.PolicyVersion != next.PolicyVersion,
		ReviewVersionChanged: prev.Version != next.Version,
		AddedRisks:           added,
		RemovedRisks:         removed,
		ChangedRatios:        changed,
	}
}
