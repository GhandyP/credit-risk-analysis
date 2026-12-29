package main

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func minimalFile() CreditFile {
	return CreditFile{
		SchemaVersion: SchemaVersion,
		FileID:        "CF-0001",
		SubjectRef:    "SUBJ-0001",
		Currency:      "USD",
		Periods: []Statement{{
			Period:   "FY2023",
			EndDate:  "2023-12-31",
			Months:   12,
			Basis:    BasisAudited,
			Revision: 1,
			Revenue:  F(1000),
		}},
		Evidence: []Evidence{{ID: "EV-1", Kind: "financial_statement", Source: "borrower", ReceivedAt: "2024-03-01"}},
	}
}

func TestValidateCreditFileAcceptsMinimal(t *testing.T) {
	if err := ValidateCreditFile(minimalFile()); err != nil {
		t.Fatalf("minimal file must validate: %v", err)
	}
}

func TestValidateCreditFileRejects(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*CreditFile)
		want   string
	}{
		{"schema version", func(f *CreditFile) { f.SchemaVersion = "v0" }, "schemaVersion"},
		{"empty file id", func(f *CreditFile) { f.FileID = "" }, "fileId"},
		{"empty subject", func(f *CreditFile) { f.SubjectRef = " " }, "subjectRef"},
		{"bad currency", func(f *CreditFile) { f.Currency = "usd" }, "currency"},
		{"no periods", func(f *CreditFile) { f.Periods = nil }, "periods"},
		{"empty period id", func(f *CreditFile) { f.Periods[0].Period = "" }, "period"},
		{"bad end date", func(f *CreditFile) { f.Periods[0].EndDate = "31/12/2023" }, "endDate"},
		{"bad months", func(f *CreditFile) { f.Periods[0].Months = 0 }, "months"},
		{"bad basis", func(f *CreditFile) { f.Periods[0].Basis = "rumor" }, "basis"},
		{"bad revision", func(f *CreditFile) { f.Periods[0].Revision = 0 }, "revision"},
		{"duplicate revision", func(f *CreditFile) { f.Periods = append(f.Periods, f.Periods[0]) }, "duplicate"},
		{"non finite amount", func(f *CreditFile) { f.Periods[0].Revenue = F(math.NaN()) }, "finite"},
		{"duplicate evidence", func(f *CreditFile) { f.Evidence = append(f.Evidence, f.Evidence[0]) }, "evidence"},
		{"empty evidence id", func(f *CreditFile) { f.Evidence[0].ID = "" }, "evidence"},
		{"duplicate liability", func(f *CreditFile) {
			f.Liabilities = []Liability{{ID: "L1", Kind: "term_loan"}, {ID: "L1", Kind: "term_loan"}}
		}, "liabilit"},
		{"duplicate income", func(f *CreditFile) {
			f.Income = []IncomeItem{{ID: "I1"}, {ID: "I1"}}
		}, "income"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := minimalFile()
			tc.mutate(&f)
			err := ValidateCreditFile(f)
			if err == nil {
				t.Fatalf("expected an error containing %q", tc.want)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestMissingAmountIsNotZero(t *testing.T) {
	var s Statement
	if err := json.Unmarshal([]byte(`{"period":"FY1","revenue":0}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.Revenue == nil || *s.Revenue != 0 {
		t.Fatalf("explicit zero must be a present zero, got %v", s.Revenue)
	}
	if s.NetIncome != nil {
		t.Fatalf("absent field must stay nil, got %v", *s.NetIncome)
	}
}

func TestStatementFieldCatalog(t *testing.T) {
	s := Statement{
		Revenue: F(1), EBIT: F(2), DepreciationAmortization: F(3), InterestExpense: F(4), NetIncome: F(5),
		Cash: F(6), Receivables: F(7), Inventory: F(8), CurrentAssets: F(9), TotalAssets: F(10),
		CurrentLiabilities: F(11), ShortTermDebt: F(12), LongTermDebt: F(13), TotalLiabilities: F(14), Equity: F(15),
		OperatingCashFlow: F(16), DebtServiceDue: F(17),
	}
	if len(StatementFieldNames) != 17 {
		t.Fatalf("catalog must list 17 fields, got %d", len(StatementFieldNames))
	}
	for i, name := range StatementFieldNames {
		v, ok := s.Field(name)
		if !ok || v == nil || *v != float64(i+1) {
			t.Fatalf("field %q (index %d) resolved to %v, ok=%v", name, i, v, ok)
		}
	}
	if _, ok := s.Field("nope"); ok {
		t.Fatal("unknown field must not resolve")
	}
	var empty Statement
	if v, ok := empty.Field("revenue"); !ok || v != nil {
		t.Fatalf("known but missing field must resolve to nil, got %v ok=%v", v, ok)
	}
}

func TestRound4(t *testing.T) {
	if got := Round4(1.234567); got != 1.2346 {
		t.Fatalf("Round4 = %v", got)
	}
	if got := Round4(-0.00004); got != 0 || math.Signbit(got) {
		t.Fatalf("Round4 must not return negative zero, got %v", got)
	}
}

func validReview() CreditReview {
	return CreditReview{
		FileID:         "CF-0001",
		SubjectRef:     "SUBJ-0001",
		Currency:       "USD",
		AsOf:           "2024-06-30",
		Version:        ReviewVersion,
		PolicyVersion:  "credit-policy-v1",
		SchemaVersion:  SchemaVersion,
		ReviewRequired: true,
		Ratios: []Ratio{
			{ID: "current_ratio@FY2023", Code: "current_ratio", Period: "FY2023", Status: RatioComputed, Value: F(1.5)},
			{ID: "dscr@FY2023", Code: "dscr", Period: "FY2023", Status: RatioUnknown, UnknownReason: "missing_input"},
		},
		Risks: []Risk{
			{ID: "R1", Code: "weak_liquidity", Severity: SeverityWatch, RatioIDs: []string{"current_ratio@FY2023"}},
			{ID: "R2", Code: "coverage_unknown", Severity: SeverityInfo, Unknown: true},
		},
		Conclusion: Conclusion{Status: StatusReadyForReview},
	}
}

func TestValidateReviewAcceptsConsistentReview(t *testing.T) {
	if err := ValidateReview(validReview()); err != nil {
		t.Fatalf("valid review rejected: %v", err)
	}
}

func TestValidateReviewRejects(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*CreditReview)
		want   string
	}{
		{"risk without reference", func(r *CreditReview) { r.Risks[0].RatioIDs = nil }, "risk"},
		{"risk with unknown ratio", func(r *CreditReview) { r.Risks[0].RatioIDs = []string{"ghost"} }, "ghost"},
		{"risk with unknown gap", func(r *CreditReview) { r.Risks[1].GapIDs = []string{"G9"} }, "G9"},
		{"computed ratio without value", func(r *CreditReview) { r.Ratios[0].Value = nil }, "value"},
		{"unknown ratio with value", func(r *CreditReview) { r.Ratios[1].Value = F(1) }, "value"},
		{"unknown ratio without reason", func(r *CreditReview) { r.Ratios[1].UnknownReason = "" }, "reason"},
		{"non finite ratio", func(r *CreditReview) { r.Ratios[0].Value = F(math.Inf(1)) }, "finite"},
		{"duplicate ratio id", func(r *CreditReview) { r.Ratios[1].ID = r.Ratios[0].ID }, "duplicate"},
		{"duplicate risk id", func(r *CreditReview) { r.Risks[1].ID = r.Risks[0].ID }, "duplicate"},
		{"review not required", func(r *CreditReview) { r.ReviewRequired = false }, "review"},
		{"wrong version", func(r *CreditReview) { r.Version = "x" }, "version"},
		{"empty policy version", func(r *CreditReview) { r.PolicyVersion = "" }, "policy"},
		{"bad severity", func(r *CreditReview) { r.Risks[0].Severity = "dire" }, "severity"},
		{"ready despite blocking gap", func(r *CreditReview) {
			r.Gaps = []Gap{{ID: "G1", Code: "missing_input", Blocking: true}}
		}, "blocking"},
		{"incomplete without blocking gap", func(r *CreditReview) { r.Conclusion.Status = StatusIncomplete }, "blocking"},
		{"blocking ids mismatch", func(r *CreditReview) {
			r.Gaps = []Gap{{ID: "G1", Code: "missing_input", Blocking: true}}
			r.Conclusion = Conclusion{Status: StatusIncomplete, BlockingGapIDs: []string{"G2"}}
		}, "blocking"},
		{"question with unknown gap", func(r *CreditReview) {
			r.Questions = []Question{{ID: "Q1", GapID: "G7", Text: "?"}}
		}, "G7"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := validReview()
			tc.mutate(&r)
			err := ValidateReview(r)
			if err == nil {
				t.Fatalf("expected an error containing %q", tc.want)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestIncompleteReviewWithBlockingGapValidates(t *testing.T) {
	r := validReview()
	r.Gaps = []Gap{{ID: "G1", Code: "missing_input", Blocking: true}}
	r.Conclusion = Conclusion{Status: StatusIncomplete, BlockingGapIDs: []string{"G1"}}
	if err := ValidateReview(r); err != nil {
		t.Fatalf("incomplete review with its blocking gap must validate: %v", err)
	}
}

func TestReviewMarshalsEmptySlicesAsArrays(t *testing.T) {
	data, err := json.Marshal(CreditReview{})
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	if strings.Contains(out, "null") {
		t.Fatalf("empty review must never marshal null: %s", out)
	}
	for _, key := range []string{`"ratios":[]`, `"risks":[]`, `"gaps":[]`, `"questions":[]`, `"warnings":[]`, `"restatements":[]`} {
		if !strings.Contains(out, key) {
			t.Fatalf("missing %s in %s", key, out)
		}
	}
}

func TestReviewHasNoDecisionField(t *testing.T) {
	data, err := json.Marshal(validReview())
	if err != nil {
		t.Fatal(err)
	}
	lower := strings.ToLower(string(data))
	for _, banned := range []string{`"approved"`, `"decision"`, `"outcome"`, `"creditdecision"`} {
		if strings.Contains(lower, banned) {
			t.Fatalf("review contract must not carry %s: %s", banned, data)
		}
	}
	if !strings.Contains(lower, `"reviewrequired":true`) {
		t.Fatalf("reviewRequired must always be present and true: %s", data)
	}
}

func TestDecisionOutcomeValid(t *testing.T) {
	for _, o := range []DecisionOutcome{OutcomeApprove, OutcomeDecline, OutcomeRefer, OutcomeRequestMoreEvidence} {
		if !o.Valid() {
			t.Fatalf("%q must be valid", o)
		}
	}
	if DecisionOutcome("auto_approve").Valid() || DecisionOutcome("").Valid() {
		t.Fatal("unknown outcomes must be invalid")
	}
}

func TestSeverityRankOrdersBySeverity(t *testing.T) {
	order := []Severity{SeverityInfo, SeverityWatch, SeverityElevated, SeverityHigh}
	for i := 1; i < len(order); i++ {
		if order[i-1].Rank() >= order[i].Rank() {
			t.Fatalf("%s must rank below %s", order[i-1], order[i])
		}
	}
	if Severity("x").Valid() {
		t.Fatal("unknown severity must be invalid")
	}
}
