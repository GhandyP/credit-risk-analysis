package main

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Contract versions. They are stamped on every review so a stored review can
// always be traced back to the code and the input shape that produced it.
const (
	SchemaVersion = "credit-file-v1"
	ReviewVersion = "credit-review-v1"
)

// Basis describes how a financial statement was prepared.
type Basis string

const (
	BasisAudited    Basis = "audited"
	BasisReviewed   Basis = "reviewed"
	BasisManagement Basis = "management"
)

// Valid reports whether b is a known statement basis.
func (b Basis) Valid() bool {
	return b == BasisAudited || b == BasisReviewed || b == BasisManagement
}

// Severity grades a risk. It never grades the applicant, only an indicator.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityWatch    Severity = "watch"
	SeverityElevated Severity = "elevated"
	SeverityHigh     Severity = "high"
)

// Valid reports whether s is a known severity.
func (s Severity) Valid() bool { return s.Rank() > 0 }

// Rank orders severities; unknown values rank 0.
func (s Severity) Rank() int {
	switch s {
	case SeverityInfo:
		return 1
	case SeverityWatch:
		return 2
	case SeverityElevated:
		return 3
	case SeverityHigh:
		return 4
	}
	return 0
}

// RatioStatus says whether a ratio could be computed.
type RatioStatus string

const (
	RatioComputed      RatioStatus = "computed"
	RatioUnknown       RatioStatus = "unknown"
	RatioNotMeaningful RatioStatus = "not_meaningful"
)

// AnalysisStatus is the completeness of the evidence, never a credit verdict.
type AnalysisStatus string

const (
	StatusIncomplete     AnalysisStatus = "incomplete"
	StatusReadyForReview AnalysisStatus = "ready_for_review"
)

// DecisionOutcome is what a human reviewer may record.
type DecisionOutcome string

const (
	OutcomeApprove             DecisionOutcome = "approve"
	OutcomeDecline             DecisionOutcome = "decline"
	OutcomeRefer               DecisionOutcome = "refer"
	OutcomeRequestMoreEvidence DecisionOutcome = "request_more_evidence"
)

// Valid reports whether o is a known decision outcome.
func (o DecisionOutcome) Valid() bool {
	switch o {
	case OutcomeApprove, OutcomeDecline, OutcomeRefer, OutcomeRequestMoreEvidence:
		return true
	}
	return false
}

// Authority is the decision authority of a registered human reviewer.
type Authority string

const (
	AuthorityAnalyst       Authority = "analyst"
	AuthorityCreditOfficer Authority = "credit_officer"
	AuthorityCommittee     Authority = "credit_committee"
)

// Valid reports whether a is a known authority level.
func (a Authority) Valid() bool {
	return a == AuthorityAnalyst || a == AuthorityCreditOfficer || a == AuthorityCommittee
}

// F returns a pointer to v. It builds present amounts for nullable fields.
func F(v float64) *float64 { return &v }

// Round4 rounds to four decimals and never returns negative zero.
func Round4(v float64) float64 {
	r := math.Round(v*10000) / 10000
	if r == 0 {
		return 0
	}
	return r
}

// Statement is one revision of one financial period. Every amount is
// nullable: an absent amount is "missing", never silently zero.
type Statement struct {
	Period          string   `json:"period"`
	EndDate         string   `json:"endDate"`
	Months          int      `json:"months"`
	Basis           Basis    `json:"basis"`
	Revision        int      `json:"revision"`
	RestatementNote string   `json:"restatementNote,omitempty"`
	EvidenceIDs     []string `json:"evidenceIds"`

	Revenue                  *float64 `json:"revenue,omitempty"`
	EBIT                     *float64 `json:"ebit,omitempty"`
	DepreciationAmortization *float64 `json:"depreciationAmortization,omitempty"`
	InterestExpense          *float64 `json:"interestExpense,omitempty"`
	NetIncome                *float64 `json:"netIncome,omitempty"`

	Cash               *float64 `json:"cash,omitempty"`
	Receivables        *float64 `json:"receivables,omitempty"`
	Inventory          *float64 `json:"inventory,omitempty"`
	CurrentAssets      *float64 `json:"currentAssets,omitempty"`
	TotalAssets        *float64 `json:"totalAssets,omitempty"`
	CurrentLiabilities *float64 `json:"currentLiabilities,omitempty"`
	ShortTermDebt      *float64 `json:"shortTermDebt,omitempty"`
	LongTermDebt       *float64 `json:"longTermDebt,omitempty"`
	TotalLiabilities   *float64 `json:"totalLiabilities,omitempty"`
	Equity             *float64 `json:"equity,omitempty"`

	OperatingCashFlow *float64 `json:"operatingCashFlow,omitempty"`
	DebtServiceDue    *float64 `json:"debtServiceDue,omitempty"`
}

// StatementFieldNames is the ordered catalog of amount fields on a Statement,
// named exactly as in JSON. Gaps and inputs refer to fields by these names.
var StatementFieldNames = []string{
	"revenue", "ebit", "depreciationAmortization", "interestExpense", "netIncome",
	"cash", "receivables", "inventory", "currentAssets", "totalAssets",
	"currentLiabilities", "shortTermDebt", "longTermDebt", "totalLiabilities", "equity",
	"operatingCashFlow", "debtServiceDue",
}

// Field resolves an amount by its JSON name. The boolean reports whether the
// name belongs to the catalog; the pointer is nil when the amount is missing.
func (s Statement) Field(name string) (*float64, bool) {
	switch name {
	case "revenue":
		return s.Revenue, true
	case "ebit":
		return s.EBIT, true
	case "depreciationAmortization":
		return s.DepreciationAmortization, true
	case "interestExpense":
		return s.InterestExpense, true
	case "netIncome":
		return s.NetIncome, true
	case "cash":
		return s.Cash, true
	case "receivables":
		return s.Receivables, true
	case "inventory":
		return s.Inventory, true
	case "currentAssets":
		return s.CurrentAssets, true
	case "totalAssets":
		return s.TotalAssets, true
	case "currentLiabilities":
		return s.CurrentLiabilities, true
	case "shortTermDebt":
		return s.ShortTermDebt, true
	case "longTermDebt":
		return s.LongTermDebt, true
	case "totalLiabilities":
		return s.TotalLiabilities, true
	case "equity":
		return s.Equity, true
	case "operatingCashFlow":
		return s.OperatingCashFlow, true
	case "debtServiceDue":
		return s.DebtServiceDue, true
	}
	return nil, false
}

// Liability is one declared obligation of the subject.
type Liability struct {
	ID                string   `json:"id"`
	Kind              string   `json:"kind"`
	Lender            string   `json:"lender,omitempty"`
	Outstanding       *float64 `json:"outstanding,omitempty"`
	AnnualDebtService *float64 `json:"annualDebtService,omitempty"`
	MaturityDate      string   `json:"maturityDate,omitempty"`
	Secured           bool     `json:"secured"`
	EvidenceIDs       []string `json:"evidenceIds"`
}

// IncomeItem is one declared income source on an annual basis.
type IncomeItem struct {
	ID           string   `json:"id"`
	Description  string   `json:"description,omitempty"`
	AnnualAmount *float64 `json:"annualAmount,omitempty"`
	Recurring    bool     `json:"recurring"`
	EvidenceIDs  []string `json:"evidenceIds"`
}

// Evidence is the provenance record of a supporting document. It carries
// metadata only; document content never enters this tool.
type Evidence struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Description string `json:"description,omitempty"`
	Period      string `json:"period,omitempty"`
	Source      string `json:"source"`
	ReceivedAt  string `json:"receivedAt"`
	SHA256      string `json:"sha256,omitempty"`
}

// CreditFile is the input contract: periods, liabilities, income and evidence.
type CreditFile struct {
	SchemaVersion string       `json:"schemaVersion"`
	FileID        string       `json:"fileId"`
	SubjectRef    string       `json:"subjectRef"`
	Currency      string       `json:"currency"`
	Periods       []Statement  `json:"periods"`
	Liabilities   []Liability  `json:"liabilities"`
	Income        []IncomeItem `json:"income"`
	Evidence      []Evidence   `json:"evidence"`
}

// InputRef documents one number used by a ratio.
type InputRef struct {
	Field       string   `json:"field"`
	Period      string   `json:"period,omitempty"`
	Value       float64  `json:"value"`
	EvidenceIDs []string `json:"evidenceIds"`
}

// Ratio is one deterministic calculation. A ratio that cannot be computed is
// reported as unknown or not meaningful with a reason, never as a number.
type Ratio struct {
	ID            string      `json:"id"`
	Code          string      `json:"code"`
	Name          string      `json:"name"`
	Period        string      `json:"period"`
	Formula       string      `json:"formula"`
	Unit          string      `json:"unit"`
	Status        RatioStatus `json:"status"`
	Value         *float64    `json:"value"`
	UnknownReason string      `json:"unknownReason,omitempty"`
	Unusual       bool        `json:"unusual"`
	Inputs        []InputRef  `json:"inputs"`
}

// Risk is a deterministic indicator. It points at ratios and evidence, or it
// is explicitly marked unknown.
type Risk struct {
	ID          string   `json:"id"`
	Code        string   `json:"code"`
	Severity    Severity `json:"severity"`
	Period      string   `json:"period,omitempty"`
	Summary     string   `json:"summary"`
	RatioIDs    []string `json:"ratioIds"`
	EvidenceIDs []string `json:"evidenceIds"`
	GapIDs      []string `json:"gapIds"`
	Unknown     bool     `json:"unknown"`
}

// Gap is missing or insufficient evidence. A blocking gap forbids a
// definitive conclusion.
type Gap struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Period      string `json:"period,omitempty"`
	Field       string `json:"field,omitempty"`
	Blocking    bool   `json:"blocking"`
	Description string `json:"description"`
}

// Question is a follow-up the human reviewer should ask the applicant.
type Question struct {
	ID     string `json:"id"`
	GapID  string `json:"gapId,omitempty"`
	RiskID string `json:"riskId,omitempty"`
	Text   string `json:"text"`
}

// Warning is a non-blocking observation about the input.
type Warning struct {
	Code    string `json:"code"`
	Period  string `json:"period,omitempty"`
	Message string `json:"message"`
}

// FieldChange is one amount that changed between two revisions of a period.
type FieldChange struct {
	Field    string  `json:"field"`
	Old      float64 `json:"old"`
	New      float64 `json:"new"`
	DeltaPct float64 `json:"deltaPct"`
}

// Restatement records a later revision that supersedes an earlier one.
type Restatement struct {
	Period       string        `json:"period"`
	FromRevision int           `json:"fromRevision"`
	ToRevision   int           `json:"toRevision"`
	Changes      []FieldChange `json:"changes"`
	Material     bool          `json:"material"`
	Explained    bool          `json:"explained"`
}

// Conclusion reports evidence completeness. It never carries a decision.
type Conclusion struct {
	Status         AnalysisStatus `json:"status"`
	BlockingGapIDs []string       `json:"blockingGapIds"`
	Statement      string         `json:"statement"`
}

// CreditReview is the output contract: ratios, risks, gaps, questions and the
// versions that produced them. It has no decision field by design.
type CreditReview struct {
	FileID         string        `json:"fileId"`
	SubjectRef     string        `json:"subjectRef"`
	Currency       string        `json:"currency"`
	AsOf           string        `json:"asOf"`
	Version        string        `json:"version"`
	PolicyVersion  string        `json:"policyVersion"`
	SchemaVersion  string        `json:"schemaVersion"`
	ReviewRequired bool          `json:"reviewRequired"`
	Ratios         []Ratio       `json:"ratios"`
	Risks          []Risk        `json:"risks"`
	Gaps           []Gap         `json:"gaps"`
	Questions      []Question    `json:"questions"`
	Warnings       []Warning     `json:"warnings"`
	Restatements   []Restatement `json:"restatements"`
	Conclusion     Conclusion    `json:"conclusion"`
}

// Note attaches narrative text to one deterministic item by ID.
type Note struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Narrative is the only thing the language model may produce. It has no
// numeric, severity, or decision fields that could overwrite computed values.
type Narrative struct {
	Summary           string   `json:"summary"`
	RatioNotes        []Note   `json:"ratioNotes"`
	RiskNotes         []Note   `json:"riskNotes"`
	GapNotes          []Note   `json:"gapNotes"`
	Uncertainty       string   `json:"uncertainty"`
	ProposedQuestions []string `json:"proposedQuestions"`
}

// Report is the deterministic review plus an optional validated narrative.
type Report struct {
	Review    CreditReview `json:"review"`
	Narrative *Narrative   `json:"narrative,omitempty"`
}

// Reviewer is one entry of the authorized reviewer registry.
type Reviewer struct {
	ID        string    `json:"id"`
	Authority Authority `json:"authority"`
	Active    bool      `json:"active"`
}

// DecisionRecord is the audited human decision bound to one exact review.
type DecisionRecord struct {
	FileID        string          `json:"fileId"`
	ReviewHash    string          `json:"reviewHash"`
	ReviewVersion string          `json:"reviewVersion"`
	PolicyVersion string          `json:"policyVersion"`
	ReviewerID    string          `json:"reviewerId"`
	Authority     Authority       `json:"authority"`
	Outcome       DecisionOutcome `json:"outcome"`
	Reason        string          `json:"reason"`
	DecidedAt     string          `json:"decidedAt"`
}

var (
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	datePattern     = "2006-01-02"
)

func validDate(s string) bool {
	_, err := time.Parse(datePattern, s)
	return err == nil
}

func finite(v *float64) bool { return v == nil || (!math.IsNaN(*v) && !math.IsInf(*v, 0)) }

// ValidateCreditFile checks structural validity. Missing amounts, missing
// evidence references and incomplete history are NOT errors here: they become
// gaps during analysis so a reviewer sees them instead of an exit code.
func ValidateCreditFile(f CreditFile) error {
	if f.SchemaVersion != SchemaVersion {
		return fmt.Errorf("schemaVersion must be %q, got %q", SchemaVersion, f.SchemaVersion)
	}
	if strings.TrimSpace(f.FileID) == "" {
		return fmt.Errorf("fileId is required")
	}
	if strings.TrimSpace(f.SubjectRef) == "" {
		return fmt.Errorf("subjectRef is required")
	}
	if !currencyPattern.MatchString(f.Currency) {
		return fmt.Errorf("currency must be an upper-case ISO 4217 code, got %q", f.Currency)
	}
	if len(f.Periods) == 0 {
		return fmt.Errorf("periods must contain at least one statement")
	}
	seen := map[string]bool{}
	for i, s := range f.Periods {
		if strings.TrimSpace(s.Period) == "" {
			return fmt.Errorf("periods[%d]: period is required", i)
		}
		if !validDate(s.EndDate) {
			return fmt.Errorf("periods[%d] %s: endDate must be YYYY-MM-DD, got %q", i, s.Period, s.EndDate)
		}
		if s.Months < 1 || s.Months > 24 {
			return fmt.Errorf("periods[%d] %s: months must be between 1 and 24, got %d", i, s.Period, s.Months)
		}
		if !s.Basis.Valid() {
			return fmt.Errorf("periods[%d] %s: unknown basis %q", i, s.Period, s.Basis)
		}
		if s.Revision < 1 {
			return fmt.Errorf("periods[%d] %s: revision must be >= 1", i, s.Period)
		}
		key := fmt.Sprintf("%s#%d", s.Period, s.Revision)
		if seen[key] {
			return fmt.Errorf("periods[%d]: duplicate statement %s revision %d", i, s.Period, s.Revision)
		}
		seen[key] = true
		for _, name := range StatementFieldNames {
			v, _ := s.Field(name)
			if !finite(v) {
				return fmt.Errorf("periods[%d] %s: %s must be finite", i, s.Period, name)
			}
		}
	}
	evidence := map[string]bool{}
	for i, e := range f.Evidence {
		if strings.TrimSpace(e.ID) == "" {
			return fmt.Errorf("evidence[%d]: id is required", i)
		}
		if evidence[e.ID] {
			return fmt.Errorf("evidence[%d]: duplicate evidence id %q", i, e.ID)
		}
		evidence[e.ID] = true
	}
	liabilities := map[string]bool{}
	for i, l := range f.Liabilities {
		if strings.TrimSpace(l.ID) == "" {
			return fmt.Errorf("liabilities[%d]: id is required", i)
		}
		if liabilities[l.ID] {
			return fmt.Errorf("liabilities[%d]: duplicate liability id %q", i, l.ID)
		}
		liabilities[l.ID] = true
		if !finite(l.Outstanding) || !finite(l.AnnualDebtService) {
			return fmt.Errorf("liabilities[%d] %s: amounts must be finite", i, l.ID)
		}
	}
	income := map[string]bool{}
	for i, it := range f.Income {
		if strings.TrimSpace(it.ID) == "" {
			return fmt.Errorf("income[%d]: id is required", i)
		}
		if income[it.ID] {
			return fmt.Errorf("income[%d]: duplicate income id %q", i, it.ID)
		}
		income[it.ID] = true
		if !finite(it.AnnualAmount) {
			return fmt.Errorf("income[%d] %s: annualAmount must be finite", i, it.ID)
		}
	}
	return nil
}

func idSet[T any](items []T, id func(T) string, label string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, it := range items {
		k := id(it)
		if strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("%s with empty id", label)
		}
		if out[k] {
			return nil, fmt.Errorf("duplicate %s id %q", label, k)
		}
		out[k] = true
	}
	return out, nil
}

// ValidateReview checks the invariants that make a review trustworthy: every
// risk has a reference or is unknown, unknown ratios carry a reason, the
// conclusion matches the blocking gaps, and human review is always required.
func ValidateReview(r CreditReview) error {
	if r.Version != ReviewVersion {
		return fmt.Errorf("version must be %q, got %q", ReviewVersion, r.Version)
	}
	if r.SchemaVersion != SchemaVersion {
		return fmt.Errorf("schemaVersion must be %q, got %q", SchemaVersion, r.SchemaVersion)
	}
	if strings.TrimSpace(r.PolicyVersion) == "" {
		return fmt.Errorf("policyVersion is required")
	}
	if !r.ReviewRequired {
		return fmt.Errorf("human review is always required: reviewRequired must be true")
	}
	ratios, err := idSet(r.Ratios, func(x Ratio) string { return x.ID }, "ratio")
	if err != nil {
		return err
	}
	risks, err := idSet(r.Risks, func(x Risk) string { return x.ID }, "risk")
	if err != nil {
		return err
	}
	gaps, err := idSet(r.Gaps, func(x Gap) string { return x.ID }, "gap")
	if err != nil {
		return err
	}
	if _, err := idSet(r.Questions, func(x Question) string { return x.ID }, "question"); err != nil {
		return err
	}
	for _, x := range r.Ratios {
		switch x.Status {
		case RatioComputed:
			if x.Value == nil {
				return fmt.Errorf("ratio %s is computed but has no value", x.ID)
			}
			if !finite(x.Value) {
				return fmt.Errorf("ratio %s value must be finite", x.ID)
			}
		case RatioUnknown, RatioNotMeaningful:
			if x.Value != nil {
				return fmt.Errorf("ratio %s is %s and must not carry a value", x.ID, x.Status)
			}
			if strings.TrimSpace(x.UnknownReason) == "" {
				return fmt.Errorf("ratio %s is %s and needs an unknownReason", x.ID, x.Status)
			}
		default:
			return fmt.Errorf("ratio %s has unknown status %q", x.ID, x.Status)
		}
	}
	for _, x := range r.Risks {
		if !x.Severity.Valid() {
			return fmt.Errorf("risk %s has unknown severity %q", x.ID, x.Severity)
		}
		if len(x.RatioIDs) == 0 && len(x.EvidenceIDs) == 0 && !x.Unknown {
			return fmt.Errorf("risk %s needs a ratio or evidence reference or must be marked unknown", x.ID)
		}
		for _, id := range x.RatioIDs {
			if !ratios[id] {
				return fmt.Errorf("risk %s references unknown ratio %q", x.ID, id)
			}
		}
		for _, id := range x.GapIDs {
			if !gaps[id] {
				return fmt.Errorf("risk %s references unknown gap %q", x.ID, id)
			}
		}
	}
	for _, q := range r.Questions {
		if q.GapID != "" && !gaps[q.GapID] {
			return fmt.Errorf("question %s references unknown gap %q", q.ID, q.GapID)
		}
		if q.RiskID != "" && !risks[q.RiskID] {
			return fmt.Errorf("question %s references unknown risk %q", q.ID, q.RiskID)
		}
	}
	var blocking []string
	for _, g := range r.Gaps {
		if g.Blocking {
			blocking = append(blocking, g.ID)
		}
	}
	declared := append([]string(nil), r.Conclusion.BlockingGapIDs...)
	sort.Strings(blocking)
	sort.Strings(declared)
	if strings.Join(blocking, ",") != strings.Join(declared, ",") {
		return fmt.Errorf("conclusion blocking gap ids %v do not match the blocking gaps %v", declared, blocking)
	}
	switch r.Conclusion.Status {
	case StatusIncomplete:
		if len(blocking) == 0 {
			return fmt.Errorf("conclusion is incomplete but no blocking gap exists")
		}
	case StatusReadyForReview:
		if len(blocking) > 0 {
			return fmt.Errorf("conclusion is ready_for_review but blocking gaps %v exist", blocking)
		}
	default:
		return fmt.Errorf("unknown conclusion status %q", r.Conclusion.Status)
	}
	return nil
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// Normalized returns a deep-enough copy whose slices are never nil, so every
// collection marshals as [] and never as null.
func (r CreditReview) Normalized() CreditReview {
	out := r
	out.Ratios = make([]Ratio, len(r.Ratios))
	for i, x := range r.Ratios {
		x.Inputs = orEmpty(x.Inputs)
		for j := range x.Inputs {
			x.Inputs[j].EvidenceIDs = orEmpty(x.Inputs[j].EvidenceIDs)
		}
		out.Ratios[i] = x
	}
	out.Risks = make([]Risk, len(r.Risks))
	for i, x := range r.Risks {
		x.RatioIDs = orEmpty(x.RatioIDs)
		x.EvidenceIDs = orEmpty(x.EvidenceIDs)
		x.GapIDs = orEmpty(x.GapIDs)
		out.Risks[i] = x
	}
	out.Gaps = orEmpty(r.Gaps)
	out.Questions = orEmpty(r.Questions)
	out.Warnings = orEmpty(r.Warnings)
	out.Restatements = make([]Restatement, len(r.Restatements))
	for i, x := range r.Restatements {
		x.Changes = orEmpty(x.Changes)
		out.Restatements[i] = x
	}
	out.Conclusion.BlockingGapIDs = orEmpty(r.Conclusion.BlockingGapIDs)
	return out
}

// MarshalJSON guarantees empty collections serialize as [] and never null.
func (r CreditReview) MarshalJSON() ([]byte, error) {
	type plain CreditReview
	return json.Marshal(plain(r.Normalized()))
}

// Normalized returns a copy of n with non-nil slices.
func (n Narrative) Normalized() Narrative {
	n.RatioNotes = orEmpty(n.RatioNotes)
	n.RiskNotes = orEmpty(n.RiskNotes)
	n.GapNotes = orEmpty(n.GapNotes)
	n.ProposedQuestions = orEmpty(n.ProposedQuestions)
	return n
}

// MarshalJSON guarantees empty narrative collections serialize as [].
func (n Narrative) MarshalJSON() ([]byte, error) {
	type plain Narrative
	return json.Marshal(plain(n.Normalized()))
}
