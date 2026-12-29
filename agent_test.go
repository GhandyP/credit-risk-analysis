package main

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"os"
	"strings"
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/GhandyP/credit-risk-analysis/adapters"
)

type narTestFakeLLM struct {
	name      string
	responses []*model.LLMResponse
	errs      []error
	requests  []*model.LLMRequest
	calls     int
}

func (f *narTestFakeLLM) Name() string {
	if f.name != "" {
		return f.name
	}
	return "fake-gemini"
}

func (f *narTestFakeLLM) Capabilities() model.Capabilities {
	return model.Capabilities{AcceptsOutputSchemaAndTools: true}
}

func (f *narTestFakeLLM) GenerateContent(_ context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		idx := f.calls
		f.calls++
		f.requests = append(f.requests, req)
		if idx < len(f.errs) && f.errs[idx] != nil {
			yield(nil, f.errs[idx])
			return
		}
		if idx < len(f.responses) {
			yield(f.responses[idx], nil)
			return
		}
		yield(nil, errors.New("fake LLM ran out of responses"))
	}
}

func narTestTextResponse(text string) *model.LLMResponse {
	return &model.LLMResponse{
		Content: &genai.Content{
			Role:  "model",
			Parts: []*genai.Part{{Text: text}},
		},
		TurnComplete: true,
	}
}

func narTestSampleReview() CreditReview {
	return CreditReview{
		FileID:         "CF-2026-01",
		SubjectRef:     "SUBJ-ALPHA",
		Currency:       "USD",
		AsOf:           "2026-03-31",
		Version:        ReviewVersion,
		PolicyVersion:  "policy-v1",
		SchemaVersion:  SchemaVersion,
		ReviewRequired: true,
		Ratios: []Ratio{
			{
				ID:      "R-CR-2025",
				Code:    "current_ratio",
				Name:    "Current Ratio",
				Period:  "FY2025",
				Formula: "currentAssets / currentLiabilities",
				Unit:    "x",
				Status:  RatioComputed,
				Value:   F(1.5),
				Inputs: []InputRef{
					{Field: "currentAssets", Period: "FY2025", Value: 300, EvidenceIDs: []string{"EV-1"}},
					{Field: "currentLiabilities", Period: "FY2025", Value: 200, EvidenceIDs: []string{"EV-1"}},
				},
			},
		},
		Risks: []Risk{
			{
				ID:          "RK-1",
				Code:        "missing_tax_filing",
				Severity:    SeverityElevated,
				Period:      "FY2025",
				Summary:     "Tax filing missing for FY2025; current ratio is 1.5.",
				RatioIDs:    []string{"R-CR-2025"},
				EvidenceIDs: []string{"EV-1"},
				GapIDs:      []string{"G-1"},
				Unknown:     true,
			},
		},
		Gaps: []Gap{
			{
				ID:          "G-1",
				Code:        "missing_evidence",
				Period:      "FY2025",
				Field:       "taxReturn",
				Blocking:    true,
				Description: "Audited tax return is absent for FY2025.",
			},
		},
		Questions: []Question{
			{ID: "Q-1", GapID: "G-1", RiskID: "RK-1", Text: "Provide the filed FY2025 tax return."},
		},
		Warnings: []Warning{
			{Code: "stale_input", Period: "FY2025", Message: "Draft balance sheet supplied."},
		},
		Restatements: []Restatement{
			{
				Period:       "FY2024",
				FromRevision: 1,
				ToRevision:   2,
				Changes:      []FieldChange{{Field: "revenue", Old: 1000, New: 1050, DeltaPct: 5}},
				Material:     false,
				Explained:    true,
			},
		},
		Conclusion: Conclusion{
			Status:         StatusIncomplete,
			BlockingGapIDs: []string{"G-1"},
			Statement:      "Evidence is incomplete due to blocking gap G-1. Human review required.",
		},
	}
}

func narTestSampleEvidence() []Evidence {
	return []Evidence{
		{
			ID:          "EV-1",
			Kind:        "financial_statement",
			Description: "Anonymized FY2025 accounts",
			Period:      "FY2025",
			Source:      "upload",
			ReceivedAt:  "2026-03-31T00:00:00Z",
			SHA256:      "abc123",
		},
	}
}

func narTestValidNarrativeJSON() string {
	n := Narrative{
		Summary:           "Review packet shows incomplete evidence with current ratio at 1.5. This report does not approve or deny credit.",
		RatioNotes:        []Note{{ID: "R-CR-2025", Text: "Current ratio is 1.5, derived from supplied current assets and liabilities."}},
		RiskNotes:         []Note{{ID: "RK-1", Text: "Risk RK-1 remains unresolved pending missing tax return evidence."}},
		GapNotes:          []Note{{ID: "G-1", Text: "Blocking gap G-1 prevents a complete assessment until the FY2025 tax return is supplied."}},
		Uncertainty:       "Tax obligations cannot be verified while gap G-1 remains open.",
		ProposedQuestions: []string{"Please supply the FY2025 filed tax return."},
	}
	b, _ := json.Marshal(n)
	return string(b)
}

func TestModelNameFromEnv(t *testing.T) {
	t.Setenv("ADK_MODEL", "")
	if got := ModelNameFromEnv(); got != DefaultModelName {
		t.Fatalf("ModelNameFromEnv() = %q, want %q", got, DefaultModelName)
	}
	t.Setenv("ADK_MODEL", "  gemini-2.5-flash  ")
	if got := ModelNameFromEnv(); got != "gemini-2.5-flash" {
		t.Fatalf("ModelNameFromEnv() = %q, want %q", got, "gemini-2.5-flash")
	}
}

func TestInstructionContainsVerbatimPrototypeAndRules(t *testing.T) {
	inst := Instruction()
	const prototype = "Analyze the financial evidence supplied by the user for credit-risk indicators. Show ratio inputs when provided, list missing data, and never approve or deny credit."
	if !strings.Contains(inst, prototype) {
		t.Fatalf("Instruction() missing verbatim prototype sentence:\n%s", inst)
	}
	required := []string{
		adapters.EvidenceToolName,
		"never approve",
		"creditworthy",
		"risk",
		"gap",
		"unknown",
	}
	lower := strings.ToLower(inst)
	for _, needle := range required {
		if !strings.Contains(lower, strings.ToLower(needle)) {
			t.Fatalf("Instruction() missing required directive %q:\n%s", needle, inst)
		}
	}
}

func TestNarrativeSchemaHasNoNumericOrDecisionFields(t *testing.T) {
	s := NarrativeSchema()
	if s == nil || s.Type != genai.TypeObject {
		t.Fatalf("NarrativeSchema() must be an object schema, got %+v", s)
	}
	wantProps := []string{"summary", "ratioNotes", "riskNotes", "gapNotes", "uncertainty", "proposedQuestions"}
	if len(s.Properties) != len(wantProps) {
		t.Fatalf("NarrativeSchema() has %d properties, want %d: %v", len(s.Properties), len(wantProps), s.Properties)
	}
	for _, name := range wantProps {
		if _, ok := s.Properties[name]; !ok {
			t.Fatalf("NarrativeSchema() missing property %q", name)
		}
	}
	forbidden := []string{"score", "severity", "approve", "deny", "decision", "verdict", "outcome", "creditworthy", "value"}
	var check func(path string, sc *genai.Schema)
	check = func(path string, sc *genai.Schema) {
		if sc == nil {
			return
		}
		if sc.Type == genai.TypeNumber || sc.Type == genai.TypeInteger {
			t.Fatalf("schema field %s must not be numeric (%s)", path, sc.Type)
		}
		for k, v := range sc.Properties {
			lk := strings.ToLower(k)
			for _, f := range forbidden {
				if strings.Contains(lk, f) {
					t.Fatalf("schema field %s.%s contains forbidden term %q", path, k, f)
				}
			}
			check(path+"."+k, v)
		}
		if sc.Items != nil {
			check(path+"[]", sc.Items)
		}
	}
	check("Narrative", s)
}

func TestBuildSnapshotIncludesAllSections(t *testing.T) {
	snap, err := BuildSnapshot(narTestSampleReview(), narTestSampleEvidence())
	if err != nil {
		t.Fatalf("BuildSnapshot failed: %v", err)
	}
	want := []string{"evidence", "gaps", "questions", "ratios", "restatements", "risks", "summary", "warnings"}
	got := snap.Sections()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("BuildSnapshot sections = %v, want %v", got, want)
	}
	summaryRaw, err := snap.Read("summary", "")
	if err != nil {
		t.Fatalf("Read(summary) failed: %v", err)
	}
	var summary map[string]any
	if err := json.Unmarshal(summaryRaw, &summary); err != nil {
		t.Fatalf("invalid summary JSON: %v", err)
	}
	for _, key := range []string{"fileId", "subjectRef", "currency", "asOf", "versions", "conclusion"} {
		if _, ok := summary[key]; !ok {
			t.Fatalf("summary missing key %q: %s", key, summaryRaw)
		}
	}
	evRaw, err := snap.Read("evidence", "EV-1")
	if err != nil {
		t.Fatalf("Read(evidence, EV-1) failed: %v", err)
	}
	if !strings.Contains(string(evRaw), "abc123") {
		t.Fatalf("evidence metadata missing sha256: %s", evRaw)
	}
}

func TestExplainOfflineSingleToolAndOneModelCall(t *testing.T) {
	fake := &narTestFakeLLM{
		responses: []*model.LLMResponse{narTestTextResponse(narTestValidNarrativeJSON())},
	}
	n, err := Explain(context.Background(), narTestSampleReview(), narTestSampleEvidence(), ExplainOptions{
		LLM: fake,
	})
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if fake.calls != 1 {
		t.Fatalf("expected exactly 1 model call, got %d", fake.calls)
	}
	req := fake.requests[0]
	if len(req.Tools) != 1 {
		t.Fatalf("expected exactly 1 tool exposed, got %d: %v", len(req.Tools), req.Tools)
	}
	if _, ok := req.Tools[adapters.EvidenceToolName]; !ok {
		t.Fatalf("expected tool %q, got %v", adapters.EvidenceToolName, req.Tools)
	}
	if req.Config == nil || req.Config.ResponseSchema == nil {
		t.Fatal("expected ResponseSchema on model request")
	}
	var declCount int
	for _, tl := range req.Config.Tools {
		for _, fd := range tl.FunctionDeclarations {
			declCount++
			if fd.Name != adapters.EvidenceToolName {
				t.Fatalf("unexpected declared tool %q", fd.Name)
			}
		}
	}
	if declCount != 1 {
		t.Fatalf("expected 1 function declaration, got %d", declCount)
	}

	const wantPrompt = "Analyze these anonymized accounts, explain each risk, and list missing evidence. Do not approve credit."
	foundPrompt := false
	for _, c := range req.Contents {
		for _, p := range c.Parts {
			if p != nil && strings.Contains(p.Text, wantPrompt) {
				foundPrompt = true
			}
		}
	}
	if !foundPrompt {
		t.Fatalf("user prompt %q not found in model request contents", wantPrompt)
	}
	if len(n.RiskNotes) != 1 || n.RiskNotes[0].ID != "RK-1" {
		t.Fatalf("unexpected narrative risk notes: %+v", n.RiskNotes)
	}
}

func TestExplainOfflineToolRoundTrip(t *testing.T) {
	toolCall := &model.LLMResponse{
		Content: &genai.Content{
			Role: "model",
			Parts: []*genai.Part{
				{
					FunctionCall: &genai.FunctionCall{
						ID:   "call-1",
						Name: adapters.EvidenceToolName,
						Args: map[string]any{"section": "risks", "id": "RK-1"},
					},
				},
			},
		},
		TurnComplete: true,
	}
	fake := &narTestFakeLLM{
		responses: []*model.LLMResponse{
			toolCall,
			narTestTextResponse(narTestValidNarrativeJSON()),
		},
	}
	_, err := Explain(context.Background(), narTestSampleReview(), narTestSampleEvidence(), ExplainOptions{LLM: fake})
	if err != nil {
		t.Fatalf("Explain with tool round-trip failed: %v", err)
	}
	if fake.calls != 2 {
		t.Fatalf("expected 2 model calls for tool round-trip, got %d", fake.calls)
	}
	second := fake.requests[1]
	foundToolResp := false
	for _, c := range second.Contents {
		for _, p := range c.Parts {
			if p != nil && p.FunctionResponse != nil && p.FunctionResponse.Name == adapters.EvidenceToolName {
				b, _ := json.Marshal(p.FunctionResponse.Response)
				if strings.Contains(string(b), "missing_tax_filing") {
					foundToolResp = true
				}
			}
		}
	}
	if !foundToolResp {
		t.Fatal("expected tool response with RK-1 payload in second model request")
	}
}

func TestExplainErrors(t *testing.T) {
	t.Run("missing credentials", func(t *testing.T) {
		t.Setenv("GOOGLE_API_KEY", "")
		_, err := Explain(context.Background(), narTestSampleReview(), narTestSampleEvidence(), ExplainOptions{})
		if !errors.Is(err, ErrMissingCredentials) {
			t.Fatalf("error = %v, want ErrMissingCredentials", err)
		}
		if !strings.Contains(err.Error(), "GOOGLE_API_KEY") || !strings.Contains(err.Error(), "-no-narrative") {
			t.Fatalf("ErrMissingCredentials text %q must mention GOOGLE_API_KEY and -no-narrative", err.Error())
		}
	})

	t.Run("model error propagation", func(t *testing.T) {
		sentinel := errors.New("upstream unavailable")
		fake := &narTestFakeLLM{errs: []error{sentinel}}
		_, err := Explain(context.Background(), narTestSampleReview(), narTestSampleEvidence(), ExplainOptions{LLM: fake})
		if !errors.Is(err, sentinel) {
			t.Fatalf("error = %v, want wrapped %v", err, sentinel)
		}
	})

	t.Run("non-JSON response rejected", func(t *testing.T) {
		fake := &narTestFakeLLM{responses: []*model.LLMResponse{narTestTextResponse("not json at all")}}
		_, err := Explain(context.Background(), narTestSampleReview(), narTestSampleEvidence(), ExplainOptions{LLM: fake})
		if err == nil {
			t.Fatal("expected error for non-JSON output")
		}
		if !errors.Is(err, ErrNarrativeInvalid) {
			t.Fatalf("expected ErrNarrativeInvalid, got %v", err)
		}
	})

	t.Run("unknown field rejected", func(t *testing.T) {
		bad := `{"summary":"ok","ratioNotes":[],"riskNotes":[],"gapNotes":[],"uncertainty":"missing","proposedQuestions":[],"decision":"approve"}`
		fake := &narTestFakeLLM{responses: []*model.LLMResponse{narTestTextResponse(bad)}}
		_, err := Explain(context.Background(), narTestSampleReview(), narTestSampleEvidence(), ExplainOptions{LLM: fake})
		if err == nil {
			t.Fatal("expected error for unknown JSON field")
		}
		if !errors.Is(err, ErrNarrativeInvalid) {
			t.Fatalf("expected ErrNarrativeInvalid, got %v", err)
		}
	})
}

func TestExplainLiveGemini(t *testing.T) {
	if strings.TrimSpace(os.Getenv("GOOGLE_API_KEY")) == "" {
		t.Skip("GOOGLE_API_KEY is unset; skipping live Gemini test")
	}
	n, err := Explain(context.Background(), narTestSampleReview(), narTestSampleEvidence(), ExplainOptions{})
	if err != nil {
		t.Fatalf("live Explain failed: %v", err)
	}
	if strings.TrimSpace(n.Summary) == "" {
		t.Fatal("live Explain returned empty summary")
	}
}
