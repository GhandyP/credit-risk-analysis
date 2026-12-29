package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Sentinel errors returned by Decide. Callers should inspect them with errors.Is.
var (
	ErrUnknownReviewer    = errors.New("unknown reviewer")
	ErrReviewerInactive   = errors.New("reviewer is inactive")
	ErrNotAuthorized      = errors.New("reviewer is not authorized for this outcome")
	ErrReasonRequired     = errors.New("decision reason is required")
	ErrInvalidOutcome     = errors.New("invalid decision outcome")
	ErrIncompleteEvidence = errors.New("Missing evidence blocks a definitive conclusion.")
	ErrInvalidReview      = errors.New("invalid credit review")
)

// ReviewerRegistry maps reviewer IDs to their registry records.
type ReviewerRegistry map[string]Reviewer

// DecisionRequest carries a human reviewer's proposed decision for a review.
type DecisionRequest struct {
	ReviewerID string
	Outcome    DecisionOutcome
	Reason     string
}

type govReviewerFile struct {
	Reviewers []Reviewer `json:"reviewers"`
}

// NewReviewerRegistry validates rs and returns a ReviewerRegistry keyed by ID.
// Empty IDs, whitespace-padded IDs, duplicate IDs, and invalid authorities are
// rejected.
func NewReviewerRegistry(rs []Reviewer) (ReviewerRegistry, error) {
	reg := make(ReviewerRegistry, len(rs))
	for i, r := range rs {
		if strings.TrimSpace(r.ID) == "" {
			return nil, fmt.Errorf("reviewers[%d]: id is required", i)
		}
		if r.ID != strings.TrimSpace(r.ID) {
			return nil, fmt.Errorf("reviewers[%d]: id %q must not have surrounding whitespace", i, r.ID)
		}
		if !r.Authority.Valid() {
			return nil, fmt.Errorf("reviewers[%d] %q: invalid authority %q", i, r.ID, r.Authority)
		}
		if _, exists := reg[r.ID]; exists {
			return nil, fmt.Errorf("reviewers[%d]: duplicate reviewer id %q", i, r.ID)
		}
		reg[r.ID] = r
	}
	return reg, nil
}

// LoadReviewers strictly decodes a JSON object of shape
// {"reviewers":[{"id","authority","active"}]} and rejects unknown fields,
// trailing data, and empty lists.
func LoadReviewers(r io.Reader) (ReviewerRegistry, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()

	var payload govReviewerFile
	if err := dec.Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode reviewers: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, fmt.Errorf("decode reviewers: trailing data after JSON object")
	}
	if len(payload.Reviewers) == 0 {
		return nil, fmt.Errorf("reviewers list must not be empty")
	}
	return NewReviewerRegistry(payload.Reviewers)
}

// CanDecide reports whether a reviewer with authority a may record outcome o.
// Analysts may only refer or request more evidence; credit officers and credit
// committees may record any valid outcome.
func CanDecide(a Authority, o DecisionOutcome) bool {
	if !a.Valid() || !o.Valid() {
		return false
	}
	switch a {
	case AuthorityAnalyst:
		return o == OutcomeRefer || o == OutcomeRequestMoreEvidence
	case AuthorityCreditOfficer, AuthorityCommittee:
		return true
	}
	return false
}

// Decide enforces the mandatory human-decision gate and returns a
// DecisionRecord bound to the canonical hash of review. Checks run in fixed
// order: review validity, outcome validity, reviewer registration, reviewer
// active status, authority, non-blank reason, and evidence completeness.
func Decide(review CreditReview, reg ReviewerRegistry, req DecisionRequest, now time.Time) (DecisionRecord, error) {
	if err := ValidateReview(review); err != nil {
		return DecisionRecord{}, fmt.Errorf("%w: %v", ErrInvalidReview, err)
	}
	if !req.Outcome.Valid() {
		return DecisionRecord{}, fmt.Errorf("%w: %q", ErrInvalidOutcome, req.Outcome)
	}
	rev, ok := reg[req.ReviewerID]
	if !ok {
		return DecisionRecord{}, fmt.Errorf("%w: %q", ErrUnknownReviewer, req.ReviewerID)
	}
	if !rev.Active {
		return DecisionRecord{}, fmt.Errorf("%w: %q", ErrReviewerInactive, rev.ID)
	}
	if !CanDecide(rev.Authority, req.Outcome) {
		return DecisionRecord{}, fmt.Errorf("%w: %s cannot record %s", ErrNotAuthorized, rev.Authority, req.Outcome)
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return DecisionRecord{}, ErrReasonRequired
	}
	if review.Conclusion.Status == StatusIncomplete && (req.Outcome == OutcomeApprove || req.Outcome == OutcomeDecline) {
		return DecisionRecord{}, ErrIncompleteEvidence
	}

	hash, err := HashReview(review)
	if err != nil {
		return DecisionRecord{}, fmt.Errorf("hash review: %w", err)
	}
	return DecisionRecord{
		FileID:        review.FileID,
		ReviewHash:    hash,
		ReviewVersion: review.Version,
		PolicyVersion: review.PolicyVersion,
		ReviewerID:    rev.ID,
		Authority:     rev.Authority,
		Outcome:       req.Outcome,
		Reason:        reason,
		DecidedAt:     now.UTC().Format(time.RFC3339),
	}, nil
}
