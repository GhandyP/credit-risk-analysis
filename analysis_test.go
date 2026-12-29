package main

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

type anTestCaseExpect struct {
	Status               AnalysisStatus `json:"status"`
	BlockingGaps         *int           `json:"blockingGaps,omitempty"`
	MinBlockingGaps      *int           `json:"minBlockingGaps,omitempty"`
	RiskCodes            []string       `json:"riskCodes,omitempty"`
	MustIncludeRiskCodes []string       `json:"mustIncludeRiskCodes,omitempty"`
	MustIncludeGapCodes  []string       `json:"mustIncludeGapCodes,omitempty"`
	WarningCodes         []string       `json:"warningCodes,omitempty"`
}

type anTestCase struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	AsOf        string           `json:"asOf"`
	File        CreditFile       `json:"file"`
	Expect      anTestCaseExpect `json:"expect"`
}

type anTestCaseSuite struct {
	Cases []anTestCase `json:"cases"`
}

func anTestLoadSuite(t *testing.T) anTestCaseSuite {
	t.Helper()
	b, err := os.ReadFile("testdata/credit_cases.json")
	if err != nil {
		t.Fatalf("read credit_cases.json: %v", err)
	}
	var suite anTestCaseSuite
	if err := json.Unmarshal(b, &suite); err != nil {
		t.Fatalf("unmarshal credit_cases.json: %v", err)
	}
	return suite
}

func TestCreditCasesFixtures(t *testing.T) {
	suite := anTestLoadSuite(t)
	if len(suite.Cases) < 8 {
		t.Fatalf("expected at least 8 cases, got %d", len(suite.Cases))
	}

	threePeriod := anTestLoadThreePeriod(t)
	foundBaseline := false

	for _, tc := range suite.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			if tc.Name == "three_period_baseline" {
				foundBaseline = true
				if !reflect.DeepEqual(tc.File, threePeriod) {
					t.Fatalf("three_period_baseline does not equal testdata/three_period.json")
				}
			}
			asOf, err := time.Parse("2006-01-02", tc.AsOf)
			if err != nil {
				t.Fatalf("parse asOf %q: %v", tc.AsOf, err)
			}
			review, err := Analyze(tc.File, DefaultPolicy(), asOf)
			if err != nil {
				t.Fatalf("Analyze: %v", err)
			}
			if err := ValidateReview(review); err != nil {
				t.Fatalf("ValidateReview: %v", err)
			}
			if !review.ReviewRequired {
				t.Fatalf("ReviewRequired must be true")
			}
			if review.Version != ReviewVersion || review.SchemaVersion != SchemaVersion || review.PolicyVersion != PolicyVersion {
				t.Fatalf("versions mismatch: %q %q %q", review.Version, review.SchemaVersion, review.PolicyVersion)
			}
			if review.AsOf != tc.AsOf {
				t.Fatalf("AsOf = %q, want %q", review.AsOf, tc.AsOf)
			}
			if review.Conclusion.Status != tc.Expect.Status {
				t.Fatalf("status = %q, want %q (statement: %s)", review.Conclusion.Status, tc.Expect.Status, review.Conclusion.Statement)
			}
			if tc.Expect.BlockingGaps != nil && len(review.Conclusion.BlockingGapIDs) != *tc.Expect.BlockingGaps {
				t.Fatalf("blocking gaps = %d, want %d: %+v", len(review.Conclusion.BlockingGapIDs), *tc.Expect.BlockingGaps, review.Gaps)
			}
			if tc.Expect.MinBlockingGaps != nil && len(review.Conclusion.BlockingGapIDs) < *tc.Expect.MinBlockingGaps {
				t.Fatalf("blocking gaps = %d, want >= %d", len(review.Conclusion.BlockingGapIDs), *tc.Expect.MinBlockingGaps)
			}

			gotRiskCodes := make([]string, len(review.Risks))
			riskSet := map[string]bool{}
			for i, r := range review.Risks {
				gotRiskCodes[i] = r.Code
				riskSet[r.Code] = true
			}
			if tc.Expect.RiskCodes != nil && !reflect.DeepEqual(gotRiskCodes, tc.Expect.RiskCodes) {
				t.Fatalf("riskCodes = %v, want %v", gotRiskCodes, tc.Expect.RiskCodes)
			}
			for _, code := range tc.Expect.MustIncludeRiskCodes {
				if !riskSet[code] {
					t.Errorf("missing expected risk code %q (got %v)", code, gotRiskCodes)
				}
			}

			gapSet := map[string]bool{}
			for _, g := range review.Gaps {
				gapSet[g.Code] = true
			}
			for _, code := range tc.Expect.MustIncludeGapCodes {
				if !gapSet[code] {
					t.Errorf("missing expected gap code %q (got %+v)", code, review.Gaps)
				}
			}

			if tc.Expect.WarningCodes != nil {
				gotWarn := make([]string, len(review.Warnings))
				for i, w := range review.Warnings {
					gotWarn[i] = w.Code
				}
				if !reflect.DeepEqual(gotWarn, tc.Expect.WarningCodes) {
					t.Errorf("warningCodes = %v, want %v", gotWarn, tc.Expect.WarningCodes)
				}
			}
		})
	}

	if !foundBaseline {
		t.Fatalf("credit_cases.json missing three_period_baseline case")
	}
}

func TestAnalyzeDeterministicJSONAndNoNullSlices(t *testing.T) {
	f := anTestLoadThreePeriod(t)
	asOf := time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC)

	r1, err := Analyze(f, DefaultPolicy(), asOf)
	if err != nil {
		t.Fatalf("first Analyze: %v", err)
	}
	r2, err := Analyze(f, DefaultPolicy(), asOf)
	if err != nil {
		t.Fatalf("second Analyze: %v", err)
	}
	b1, err := json.Marshal(r1)
	if err != nil {
		t.Fatalf("marshal r1: %v", err)
	}
	b2, err := json.Marshal(r2)
	if err != nil {
		t.Fatalf("marshal r2: %v", err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatalf("non-deterministic output:\n%s\nvs\n%s", b1, b2)
	}
	// Empty collections must marshal as [] and not null (Value is allowed to be null).
	if bytes.Contains(b1, []byte(`"gaps":null`)) || bytes.Contains(b1, []byte(`"warnings":null`)) || bytes.Contains(b1, []byte(`"restatements":null`)) {
		t.Fatalf("found null slice in marshaled review: %s", b1)
	}
}

func TestAnalyzePolicyChangeAndDiffReviews(t *testing.T) {
	f := anTestLoadThreePeriod(t)
	asOf := time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC)

	p1 := DefaultPolicy()
	p2 := DefaultPolicy()
	p2.Version = "credit-policy-v2"
	// Tighten debt_to_equity (watch > 1.5 instead of 2.0) and debt_service_to_income (watch > 0.30 instead of 0.35).
	p2.Ratios = append([]RatioPolicy(nil), p1.Ratios...)
	p2.Ratios[2].Watch = 1.5
	p2.Ratios[2].Elevated = 2.5
	p2.Ratios[2].High = 3.5
	p2.Ratios[8].Watch = 0.30
	p2.Ratios[8].Elevated = 0.40
	p2.Ratios[8].High = 0.45

	r1, err := Analyze(f, p1, asOf)
	if err != nil {
		t.Fatalf("Analyze p1: %v", err)
	}
	r2, err := Analyze(f, p2, asOf)
	if err != nil {
		t.Fatalf("Analyze p2: %v", err)
	}

	diff := DiffReviews(r1, r2)
	if !diff.PolicyVersionChanged {
		t.Fatalf("expected PolicyVersionChanged=true")
	}
	if diff.ReviewVersionChanged {
		t.Fatalf("expected ReviewVersionChanged=false")
	}
	wantAdded := []string{"high_debt_burden@current", "high_leverage@FY2023"}
	if !reflect.DeepEqual(diff.AddedRisks, wantAdded) {
		t.Fatalf("AddedRisks = %v, want %v", diff.AddedRisks, wantAdded)
	}
	if len(diff.RemovedRisks) != 0 {
		t.Fatalf("RemovedRisks = %v, want empty", diff.RemovedRisks)
	}
	if len(diff.ChangedRatios) != 0 {
		t.Fatalf("ChangedRatios = %v, want empty", diff.ChangedRatios)
	}
}

func TestAnalyzeRejectsInvalidInputs(t *testing.T) {
	asOf := time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC)

	f := anTestLoadThreePeriod(t)
	badPolicy := DefaultPolicy()
	badPolicy.Version = ""
	if _, err := Analyze(f, badPolicy, asOf); err == nil {
		t.Fatalf("expected error for invalid policy")
	}

	badFile := f
	badFile.Currency = "us"
	if _, err := Analyze(badFile, DefaultPolicy(), asOf); err == nil {
		t.Fatalf("expected error for invalid credit file")
	}
}

func TestAnalyzeNeverProducesDecisionField(t *testing.T) {
	f := anTestLoadThreePeriod(t)
	review, err := Analyze(f, DefaultPolicy(), time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	b, err := json.Marshal(review)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	forbidden := []string{"decision", "approved", "denied", "verdict", "outcome", "score", "recommendation"}
	for k := range obj {
		lower := strings.ToLower(k)
		for _, word := range forbidden {
			if strings.Contains(lower, word) {
				t.Fatalf("CreditReview JSON contains forbidden decision-like field %q", k)
			}
		}
	}
}

func TestDiffReviewsDetectsChangedRatiosAndRemovedRisks(t *testing.T) {
	f1 := anTestLoadThreePeriod(t)
	f2 := anTestLoadThreePeriod(t)
	f2.Periods[2].CurrentAssets = F(4000) // current_ratio 1.6000 (no longer weak_liquidity), quick_ratio 1.2000 (no longer thin_quick_liquidity)

	asOf := time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC)
	r1, err := Analyze(f1, DefaultPolicy(), asOf)
	if err != nil {
		t.Fatalf("Analyze f1: %v", err)
	}
	r2, err := Analyze(f2, DefaultPolicy(), asOf)
	if err != nil {
		t.Fatalf("Analyze f2: %v", err)
	}

	diff := DiffReviews(r1, r2)
	wantRemoved := []string{"thin_quick_liquidity@FY2023", "weak_liquidity@FY2023"}
	if !reflect.DeepEqual(diff.RemovedRisks, wantRemoved) {
		t.Fatalf("RemovedRisks = %v, want %v", diff.RemovedRisks, wantRemoved)
	}
	wantChanged := []string{"current_ratio@FY2023", "quick_ratio@FY2023"}
	if !reflect.DeepEqual(diff.ChangedRatios, wantChanged) {
		t.Fatalf("ChangedRatios = %v, want %v", diff.ChangedRatios, wantChanged)
	}
}
