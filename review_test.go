package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// govTestReview builds a hand-crafted valid CreditReview fixture without
// depending on Analyze.
func govTestReview(complete bool) CreditReview {
	status := StatusReadyForReview
	var gaps []Gap
	var blocking []string
	stmt := "All required evidence is present for human review."
	if !complete {
		status = StatusIncomplete
		gaps = []Gap{{
			ID:          "G1",
			Code:        "missing_cash_flow",
			Period:      "FY2024",
			Field:       "operatingCashFlow",
			Blocking:    true,
			Description: "Operating cash flow statement is missing.",
		}}
		blocking = []string{"G1"}
		stmt = "Missing evidence blocks a definitive conclusion."
	}
	return CreditReview{
		FileID:         "FILE-1",
		SubjectRef:     "SUBJ-1",
		Currency:       "USD",
		AsOf:           "2025-12-31",
		Version:        ReviewVersion,
		PolicyVersion:  "policy-v1",
		SchemaVersion:  SchemaVersion,
		ReviewRequired: true,
		Ratios: []Ratio{{
			ID:      "R1",
			Code:    "current_ratio",
			Name:    "Current Ratio",
			Period:  "FY2024",
			Formula: "currentAssets / currentLiabilities",
			Unit:    "x",
			Status:  RatioComputed,
			Value:   F(1.5),
			Inputs: []InputRef{{
				Field:       "currentAssets",
				Period:      "FY2024",
				Value:       150,
				EvidenceIDs: []string{"E1"},
			}},
		}},
		Risks: []Risk{{
			ID:          "RK1",
			Code:        "liquidity_watch",
			Severity:    SeverityWatch,
			Period:      "FY2024",
			Summary:     "Current ratio is near policy watch threshold.",
			RatioIDs:    []string{"R1"},
			EvidenceIDs: []string{"E1"},
		}},
		Gaps: gaps,
		Conclusion: Conclusion{
			Status:         status,
			BlockingGapIDs: blocking,
			Statement:      stmt,
		},
	}
}

func govTestRegistry(t *testing.T) ReviewerRegistry {
	t.Helper()
	reg, err := NewReviewerRegistry([]Reviewer{
		{ID: "analyst-1", Authority: AuthorityAnalyst, Active: true},
		{ID: "officer-1", Authority: AuthorityCreditOfficer, Active: true},
		{ID: "committee-1", Authority: AuthorityCommittee, Active: true},
		{ID: "inactive-officer", Authority: AuthorityCreditOfficer, Active: false},
	})
	if err != nil {
		t.Fatalf("NewReviewerRegistry: %v", err)
	}
	return reg
}

func TestNewReviewerRegistry(t *testing.T) {
	tests := []struct {
		name    string
		input   []Reviewer
		wantErr string
	}{
		{
			name:  "valid reviewers",
			input: []Reviewer{{ID: "r1", Authority: AuthorityAnalyst, Active: true}},
		},
		{
			name:  "empty slice allowed",
			input: []Reviewer{},
		},
		{
			name:    "empty id",
			input:   []Reviewer{{ID: "", Authority: AuthorityAnalyst, Active: true}},
			wantErr: "id",
		},
		{
			name:    "whitespace id",
			input:   []Reviewer{{ID: "   ", Authority: AuthorityAnalyst, Active: true}},
			wantErr: "id",
		},
		{
			name:    "padded id",
			input:   []Reviewer{{ID: " r1 ", Authority: AuthorityAnalyst, Active: true}},
			wantErr: "whitespace",
		},
		{
			name: "duplicate id",
			input: []Reviewer{
				{ID: "r1", Authority: AuthorityAnalyst, Active: true},
				{ID: "r1", Authority: AuthorityCreditOfficer, Active: false},
			},
			wantErr: "duplicate",
		},
		{
			name:    "invalid authority",
			input:   []Reviewer{{ID: "r1", Authority: Authority("bot"), Active: true}},
			wantErr: "authority",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reg, err := NewReviewerRegistry(tc.input)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(reg) != len(tc.input) {
				t.Fatalf("len(reg) = %d, want %d", len(reg), len(tc.input))
			}
		})
	}
}

func TestLoadReviewers(t *testing.T) {
	tests := []struct {
		name    string
		json    string
		wantLen int
		wantErr string
	}{
		{
			name:    "valid payload",
			json:    `{"reviewers":[{"id":"a1","authority":"analyst","active":true},{"id":"c1","authority":"credit_committee","active":false}]}`,
			wantLen: 2,
		},
		{
			name:    "empty list rejected",
			json:    `{"reviewers":[]}`,
			wantErr: "empty",
		},
		{
			name:    "missing reviewers field",
			json:    `{}`,
			wantErr: "empty",
		},
		{
			name:    "unknown top-level field",
			json:    `{"reviewers":[{"id":"a1","authority":"analyst","active":true}],"extra":1}`,
			wantErr: "unknown field",
		},
		{
			name:    "unknown reviewer field",
			json:    `{"reviewers":[{"id":"a1","authority":"analyst","active":true,"auto":true}]}`,
			wantErr: "unknown field",
		},
		{
			name:    "trailing garbage",
			json:    `{"reviewers":[{"id":"a1","authority":"analyst","active":true}]} {}`,
			wantErr: "trailing",
		},
		{
			name:    "malformed json",
			json:    `{"reviewers":[}`,
			wantErr: "decode",
		},
		{
			name:    "invalid authority propagated",
			json:    `{"reviewers":[{"id":"a1","authority":"auto_approver","active":true}]}`,
			wantErr: "authority",
		},
		{
			name:    "duplicate id propagated",
			json:    `{"reviewers":[{"id":"a1","authority":"analyst","active":true},{"id":"a1","authority":"credit_officer","active":true}]}`,
			wantErr: "duplicate",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reg, err := LoadReviewers(strings.NewReader(tc.json))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(reg) != tc.wantLen {
				t.Fatalf("len(reg) = %d, want %d", len(reg), tc.wantLen)
			}
		})
	}
}

func TestCanDecideMatrix(t *testing.T) {
	tests := []struct {
		authority Authority
		outcome   DecisionOutcome
		want      bool
	}{
		{AuthorityAnalyst, OutcomeApprove, false},
		{AuthorityAnalyst, OutcomeDecline, false},
		{AuthorityAnalyst, OutcomeRefer, true},
		{AuthorityAnalyst, OutcomeRequestMoreEvidence, true},
		{AuthorityAnalyst, DecisionOutcome("auto"), false},

		{AuthorityCreditOfficer, OutcomeApprove, true},
		{AuthorityCreditOfficer, OutcomeDecline, true},
		{AuthorityCreditOfficer, OutcomeRefer, true},
		{AuthorityCreditOfficer, OutcomeRequestMoreEvidence, true},
		{AuthorityCreditOfficer, DecisionOutcome("auto"), false},

		{AuthorityCommittee, OutcomeApprove, true},
		{AuthorityCommittee, OutcomeDecline, true},
		{AuthorityCommittee, OutcomeRefer, true},
		{AuthorityCommittee, OutcomeRequestMoreEvidence, true},
		{AuthorityCommittee, DecisionOutcome("auto"), false},

		{Authority("unknown"), OutcomeApprove, false},
		{Authority("unknown"), OutcomeRefer, false},
		{Authority(""), OutcomeRequestMoreEvidence, false},
	}
	for _, tc := range tests {
		name := string(tc.authority) + "/" + string(tc.outcome)
		t.Run(name, func(t *testing.T) {
			if got := CanDecide(tc.authority, tc.outcome); got != tc.want {
				t.Fatalf("CanDecide(%q, %q) = %v, want %v", tc.authority, tc.outcome, got, tc.want)
			}
		})
	}
}

// TestDecideAuthorityCompletenessMatrix enumerates every authority x outcome x
// review completeness combination and verifies there is no auto-approval path.
func TestDecideAuthorityCompletenessMatrix(t *testing.T) {
	reg := govTestRegistry(t)
	now := time.Date(2026, 2, 3, 14, 15, 16, 0, time.FixedZone("UTC-3", -3*3600))

	authorities := []struct {
		id        string
		authority Authority
	}{
		{"analyst-1", AuthorityAnalyst},
		{"officer-1", AuthorityCreditOfficer},
		{"committee-1", AuthorityCommittee},
	}
	outcomes := []DecisionOutcome{
		OutcomeApprove,
		OutcomeDecline,
		OutcomeRefer,
		OutcomeRequestMoreEvidence,
	}
	states := []bool{true, false}

	for _, auth := range authorities {
		for _, outcome := range outcomes {
			for _, complete := range states {
				var wantErr error
				switch {
				case !CanDecide(auth.authority, outcome):
					wantErr = ErrNotAuthorized
				case !complete && (outcome == OutcomeApprove || outcome == OutcomeDecline):
					wantErr = ErrIncompleteEvidence
				}
				stateName := "complete"
				if !complete {
					stateName = "incomplete"
				}
				t.Run(string(auth.authority)+"/"+string(outcome)+"/"+stateName, func(t *testing.T) {
					review := govTestReview(complete)
					rec, err := Decide(review, reg, DecisionRequest{
						ReviewerID: auth.id,
						Outcome:    outcome,
						Reason:     "  Reviewed supporting evidence.  ",
					}, now)
					if wantErr != nil {
						if !errors.Is(err, wantErr) {
							t.Fatalf("err = %v, want %v", err, wantErr)
						}
						if rec != (DecisionRecord{}) {
							t.Fatalf("rejected decision must return zero record, got %+v", rec)
						}
						return
					}
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					wantHash, err := HashReview(review)
					if err != nil {
						t.Fatalf("HashReview: %v", err)
					}
					if rec.FileID != review.FileID ||
						rec.ReviewHash != wantHash ||
						rec.ReviewVersion != review.Version ||
						rec.PolicyVersion != review.PolicyVersion ||
						rec.ReviewerID != auth.id ||
						rec.Authority != auth.authority ||
						rec.Outcome != outcome ||
						rec.Reason != "Reviewed supporting evidence." ||
						rec.DecidedAt != "2026-02-03T17:15:16Z" {
						t.Fatalf("unexpected DecisionRecord: %+v", rec)
					}
				})
			}
		}
	}
}

func TestDecideErrorOrder(t *testing.T) {
	reg := govTestRegistry(t)
	now := govTestStart
	invalidReview := govTestReview(true)
	invalidReview.ReviewRequired = false

	tests := []struct {
		name    string
		review  CreditReview
		reg     ReviewerRegistry
		req     DecisionRequest
		wantErr error
	}{
		{
			name:    "invalid review checked before invalid outcome",
			review:  invalidReview,
			reg:     nil,
			req:     DecisionRequest{ReviewerID: "missing", Outcome: DecisionOutcome("bad"), Reason: ""},
			wantErr: ErrInvalidReview,
		},
		{
			name:    "invalid outcome checked before unknown reviewer",
			review:  govTestReview(false),
			reg:     nil,
			req:     DecisionRequest{ReviewerID: "missing", Outcome: DecisionOutcome("bad"), Reason: ""},
			wantErr: ErrInvalidOutcome,
		},
		{
			name:    "unknown reviewer checked before blank reason and incomplete evidence",
			review:  govTestReview(false),
			reg:     reg,
			req:     DecisionRequest{ReviewerID: "nobody", Outcome: OutcomeApprove, Reason: ""},
			wantErr: ErrUnknownReviewer,
		},
		{
			name:    "nil registry fails closed as unknown reviewer",
			review:  govTestReview(true),
			reg:     nil,
			req:     DecisionRequest{ReviewerID: "officer-1", Outcome: OutcomeApprove, Reason: "ok"},
			wantErr: ErrUnknownReviewer,
		},
		{
			name:    "inactive reviewer checked before authority and blank reason",
			review:  govTestReview(false),
			reg:     reg,
			req:     DecisionRequest{ReviewerID: "inactive-officer", Outcome: OutcomeApprove, Reason: ""},
			wantErr: ErrReviewerInactive,
		},
		{
			name:    "unauthorized checked before blank reason and incomplete evidence",
			review:  govTestReview(false),
			reg:     reg,
			req:     DecisionRequest{ReviewerID: "analyst-1", Outcome: OutcomeApprove, Reason: ""},
			wantErr: ErrNotAuthorized,
		},
		{
			name:    "blank reason checked before incomplete evidence",
			review:  govTestReview(false),
			reg:     reg,
			req:     DecisionRequest{ReviewerID: "officer-1", Outcome: OutcomeApprove, Reason: "   \t\n  "},
			wantErr: ErrReasonRequired,
		},
		{
			name:    "incomplete evidence blocks approve",
			review:  govTestReview(false),
			reg:     reg,
			req:     DecisionRequest{ReviewerID: "committee-1", Outcome: OutcomeApprove, Reason: "Looks fine"},
			wantErr: ErrIncompleteEvidence,
		},
		{
			name:    "incomplete evidence blocks decline",
			review:  govTestReview(false),
			reg:     reg,
			req:     DecisionRequest{ReviewerID: "committee-1", Outcome: OutcomeDecline, Reason: "Too risky"},
			wantErr: ErrIncompleteEvidence,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Decide(tc.review, tc.reg, tc.req, now)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want errors.Is(_, %v)", err, tc.wantErr)
			}
		})
	}
	if ErrIncompleteEvidence.Error() != "Missing evidence blocks a definitive conclusion." {
		t.Fatalf("ErrIncompleteEvidence message = %q", ErrIncompleteEvidence.Error())
	}
}
