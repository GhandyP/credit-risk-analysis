package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"

	"github.com/GhandyP/credit-risk-analysis/adapters"
)

// DefaultModelName is the Gemini model used when ADK_MODEL is unset.
const DefaultModelName = "gemini-flash-latest"

const (
	narPrototypeSentence = "Analyze the financial evidence supplied by the user for credit-risk indicators. Show ratio inputs when provided, list missing data, and never approve or deny credit."
	narUserPrompt        = "Analyze these anonymized accounts, explain each risk, and list missing evidence. Do not approve credit."
	narAppName           = "credit-risk-analysis"
	narAgentName         = "credit_risk_explainer"
	narUserID            = "reviewer"
)

// ErrMissingCredentials is returned when Explain needs to construct a live
// Gemini client but no API key was supplied via options or GOOGLE_API_KEY.
var ErrMissingCredentials = errors.New("missing credentials: set GOOGLE_API_KEY or pass -no-narrative to skip narrative generation")

// ModelNameFromEnv returns the trimmed ADK_MODEL environment override, or
// DefaultModelName when unset or blank.
func ModelNameFromEnv() string {
	if v := strings.TrimSpace(os.Getenv("ADK_MODEL")); v != "" {
		return v
	}
	return DefaultModelName
}

// ExplainOptions configures Explain. When LLM is non-nil, no credentials are
// read and no network client is created.
type ExplainOptions struct {
	ModelName string
	LLM       model.LLM
	APIKey    string
}

type narSnapshotVersions struct {
	ReviewVersion string `json:"reviewVersion"`
	PolicyVersion string `json:"policyVersion"`
	SchemaVersion string `json:"schemaVersion"`
}

type narSnapshotSummary struct {
	FileID     string              `json:"fileId"`
	SubjectRef string              `json:"subjectRef"`
	Currency   string              `json:"currency"`
	AsOf       string              `json:"asOf"`
	Versions   narSnapshotVersions `json:"versions"`
	Conclusion Conclusion          `json:"conclusion"`
}

// BuildSnapshot constructs an immutable read-only evidence snapshot containing
// the deterministic credit review sections and provenance-only evidence records.
func BuildSnapshot(review CreditReview, evidence []Evidence) (*adapters.EvidenceSnapshot, error) {
	r := review.Normalized()
	ev := make([]Evidence, len(evidence))
	for i, item := range evidence {
		ev[i] = Evidence{
			ID:          item.ID,
			Kind:        item.Kind,
			Description: item.Description,
			Period:      item.Period,
			Source:      item.Source,
			ReceivedAt:  item.ReceivedAt,
			SHA256:      item.SHA256,
		}
	}

	sections := map[string]any{
		"summary": narSnapshotSummary{
			FileID:     r.FileID,
			SubjectRef: r.SubjectRef,
			Currency:   r.Currency,
			AsOf:       r.AsOf,
			Versions: narSnapshotVersions{
				ReviewVersion: r.Version,
				PolicyVersion: r.PolicyVersion,
				SchemaVersion: r.SchemaVersion,
			},
			Conclusion: r.Conclusion,
		},
		"ratios":       r.Ratios,
		"risks":        r.Risks,
		"gaps":         r.Gaps,
		"questions":    r.Questions,
		"warnings":     r.Warnings,
		"restatements": r.Restatements,
		"evidence":     ev,
	}
	return adapters.NewEvidenceSnapshot(r.FileID, sections)
}

func narNoteSchema() *genai.Schema {
	return &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"id":   {Type: genai.TypeString, Description: "Exact identifier of the ratio, risk, or gap returned by the evidence tool."},
			"text": {Type: genai.TypeString, Description: "Plain-language explanation grounded strictly in the tool output."},
		},
		Required: []string{"id", "text"},
	}
}

// NarrativeSchema returns the text-only output schema matching Narrative. It
// contains no numeric, severity, or decision fields.
func NarrativeSchema() *genai.Schema {
	return &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"summary": {
				Type:        genai.TypeString,
				Description: "Concise overview of the deterministic credit review without making a credit decision.",
			},
			"ratioNotes": {
				Type:        genai.TypeArray,
				Description: "Optional plain-language notes referencing computed ratios by exact id.",
				Items:       narNoteSchema(),
			},
			"riskNotes": {
				Type:        genai.TypeArray,
				Description: "Plain-language explanation for every risk, referenced by exact id.",
				Items:       narNoteSchema(),
			},
			"gapNotes": {
				Type:        genai.TypeArray,
				Description: "Plain-language explanation for every evidence gap, referenced by exact id.",
				Items:       narNoteSchema(),
			},
			"uncertainty": {
				Type:        genai.TypeString,
				Description: "Explicit statement of what is unknown, missing, or unverified.",
			},
			"proposedQuestions": {
				Type:        genai.TypeArray,
				Description: "Follow-up questions proposed for the human reviewer.",
				Items:       &genai.Schema{Type: genai.TypeString},
			},
		},
		Required: []string{"summary", "ratioNotes", "riskNotes", "gapNotes", "uncertainty", "proposedQuestions"},
	}
}

// Instruction returns the explanation agent's system instruction, preserving
// the original prototype sentence verbatim and enforcing read-only grounding.
func Instruction() string {
	return strings.Join([]string{
		narPrototypeSentence,
		"Use only the " + adapters.EvidenceToolName + " tool to inspect the supplied evidence snapshot.",
		"All numbers, severities, and gaps must come strictly from the tool output.",
		"Never compute, estimate, or restate a figure that does not appear verbatim in the tool output.",
		"Never approve, deny, recommend a facility decision, or call anyone creditworthy.",
		"Explain every risk in riskNotes and every gap in gapNotes using its exact id from the tool output.",
		"State clearly what is unknown or missing in uncertainty.",
		"Propose follow-up questions for the human reviewer in proposedQuestions.",
		"Respond only with JSON conforming to the output schema, with no numeric, severity, or decision fields.",
	}, " ")
}

func narResolveLLM(ctx context.Context, opts ExplainOptions) (model.LLM, error) {
	if opts.LLM != nil {
		return opts.LLM, nil
	}
	apiKey := strings.TrimSpace(opts.APIKey)
	if apiKey == "" {
		apiKey = strings.TrimSpace(os.Getenv("GOOGLE_API_KEY"))
	}
	if apiKey == "" {
		return nil, ErrMissingCredentials
	}
	modelName := strings.TrimSpace(opts.ModelName)
	if modelName == "" {
		modelName = ModelNameFromEnv()
	}
	return gemini.NewModel(ctx, modelName, &genai.ClientConfig{
		APIKey:  apiKey,
		Backend: genai.BackendGeminiAPI,
	})
}

func narParseNarrative(raw string) (Narrative, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Narrative{}, fmt.Errorf("%w: agent returned empty narrative", ErrNarrativeInvalid)
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.DisallowUnknownFields()

	var n Narrative
	if err := dec.Decode(&n); err != nil {
		return Narrative{}, fmt.Errorf("%w: invalid narrative JSON: %w", ErrNarrativeInvalid, err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return Narrative{}, fmt.Errorf("%w: unexpected trailing data after narrative JSON", ErrNarrativeInvalid)
	}
	return n.Normalized(), nil
}

// Explain runs a single read-only ADK explanation agent over the deterministic
// review and evidence metadata, returning the strictly parsed Narrative.
func Explain(ctx context.Context, review CreditReview, evidence []Evidence, opts ExplainOptions) (Narrative, error) {
	snap, err := BuildSnapshot(review, evidence)
	if err != nil {
		return Narrative{}, err
	}
	evTool, err := adapters.NewEvidenceTool(snap)
	if err != nil {
		return Narrative{}, err
	}
	llm, err := narResolveLLM(ctx, opts)
	if err != nil {
		return Narrative{}, err
	}

	ag, err := llmagent.New(llmagent.Config{
		Name:                     narAgentName,
		Description:              "Explains deterministic credit-review evidence without approving or denying credit.",
		Model:                    llm,
		Instruction:              Instruction(),
		Tools:                    []tool.Tool{evTool},
		OutputSchema:             NarrativeSchema(),
		DisallowTransferToParent: true,
		DisallowTransferToPeers:  true,
	})
	if err != nil {
		return Narrative{}, fmt.Errorf("create explanation agent: %w", err)
	}

	r, err := runner.NewInMemory(narAppName, ag)
	if err != nil {
		return Narrative{}, fmt.Errorf("create explanation runner: %w", err)
	}

	userMsg := &genai.Content{
		Role:  "user",
		Parts: []*genai.Part{{Text: narUserPrompt}},
	}

	var finalText string
	for ev, err := range r.Run(ctx, narUserID, "", userMsg, agent.RunConfig{MaxLLMCalls: 20}) {
		if err != nil {
			return Narrative{}, err
		}
		if ev == nil {
			continue
		}
		if ev.ErrorCode != "" || ev.ErrorMessage != "" {
			return Narrative{}, fmt.Errorf("model error %s: %s", ev.ErrorCode, ev.ErrorMessage)
		}
		if ev.IsFinalResponse() && ev.Content != nil {
			var b strings.Builder
			for _, p := range ev.Content.Parts {
				if p != nil && p.Text != "" {
					b.WriteString(p.Text)
				}
			}
			if b.Len() > 0 {
				finalText = b.String()
			}
		}
	}

	return narParseNarrative(finalText)
}
