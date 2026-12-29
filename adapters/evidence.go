// Package adapters provides the read-only evidence snapshot and ADK tool used
// by the explanation agent.
package adapters

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
)

// EvidenceToolName is the sole tool name exposed to the explanation agent.
const EvidenceToolName = "read_credit_evidence"

// EvidenceSnapshot holds an immutable, pre-serialized view of one credit-review
// evidence packet. Each section is marshaled to JSON once at construction so
// subsequent mutations to caller inputs cannot alter the snapshot.
type EvidenceSnapshot struct {
	fileID   string
	sections map[string]json.RawMessage
	names    []string
}

// NewEvidenceSnapshot marshals every entry of sections once into JSON bytes
// and returns an immutable snapshot.
func NewEvidenceSnapshot(fileID string, sections map[string]any) (*EvidenceSnapshot, error) {
	stored := make(map[string]json.RawMessage, len(sections))
	names := make([]string, 0, len(sections))
	for k := range sections {
		if strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("evidence snapshot section name must not be blank")
		}
		names = append(names, k)
	}
	sort.Strings(names)

	for _, name := range names {
		raw, err := json.Marshal(sections[name])
		if err != nil {
			return nil, fmt.Errorf("marshal evidence section %q: %w", name, err)
		}
		stored[name] = json.RawMessage(bytes.Clone(raw))
	}

	return &EvidenceSnapshot{
		fileID:   strings.TrimSpace(fileID),
		sections: stored,
		names:    names,
	}, nil
}

// FileID returns the identifier of the credit file represented by s.
func (s *EvidenceSnapshot) FileID() string {
	if s == nil {
		return ""
	}
	return s.fileID
}

// Sections returns a copy of the snapshot's sorted section names.
func (s *EvidenceSnapshot) Sections() []string {
	if s == nil || len(s.names) == 0 {
		return []string{}
	}
	return slices.Clone(s.names)
}

// Read returns a cloned copy of the JSON bytes for section. When id is
// non-empty, the section must decode as a JSON array of objects with an "id"
// field, and only the matching object is returned.
func (s *EvidenceSnapshot) Read(section, id string) (json.RawMessage, error) {
	if s == nil {
		return nil, fmt.Errorf("evidence snapshot is nil")
	}
	raw, ok := s.sections[section]
	if !ok {
		return nil, fmt.Errorf("unknown evidence section %q; available sections: %s", section, strings.Join(s.names, ", "))
	}
	targetID := strings.TrimSpace(id)
	if targetID == "" {
		return json.RawMessage(bytes.Clone(raw)), nil
	}
	return narSelectByID(section, raw, targetID)
}

func narSelectByID(section string, raw json.RawMessage, targetID string) (json.RawMessage, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("evidence section %q is not a JSON array of identifiable objects: %w", section, err)
	}

	ids := make([]string, 0, len(items))
	for i, item := range items {
		trimmed := bytes.TrimSpace(item)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			return nil, fmt.Errorf("evidence section %q element %d is not a JSON object", section, i)
		}
		var header struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(trimmed, &header); err != nil {
			return nil, fmt.Errorf("evidence section %q element %d has invalid id field: %w", section, i, err)
		}
		if header.ID != "" {
			ids = append(ids, header.ID)
		}
		if header.ID == targetID {
			return json.RawMessage(bytes.Clone(trimmed)), nil
		}
	}

	sort.Strings(ids)
	return nil, fmt.Errorf("unknown id %q in evidence section %q; available ids: %s", targetID, section, strings.Join(ids, ", "))
}

type narEvidenceInput struct {
	Section string `json:"section"`
	ID      string `json:"id,omitempty"`
}

type narEvidenceOutput struct {
	FileID  string `json:"fileId"`
	Section string `json:"section"`
	ID      string `json:"id,omitempty"`
	JSON    string `json:"json"`
}

// NewEvidenceTool constructs the read-only ADK function tool bound to s. It
// performs no writes, no network requests, and no filesystem access.
func NewEvidenceTool(s *EvidenceSnapshot) (tool.Tool, error) {
	if s == nil {
		return nil, fmt.Errorf("cannot build %s tool from nil evidence snapshot", EvidenceToolName)
	}
	sections := s.Sections()
	desc := fmt.Sprintf(
		"Read-only access to the immutable credit-review evidence snapshot for file %q. "+
			"Available sections: %s. Supply section to read a full section, and optionally id to read one item by its id field.",
		s.FileID(),
		strings.Join(sections, ", "),
	)

	return functiontool.New(
		functiontool.Config{
			Name:        EvidenceToolName,
			Description: desc,
		},
		func(_ agent.Context, in narEvidenceInput) (narEvidenceOutput, error) {
			data, err := s.Read(in.Section, in.ID)
			if err != nil {
				return narEvidenceOutput{}, err
			}
			return narEvidenceOutput{
				FileID:  s.FileID(),
				Section: in.Section,
				ID:      strings.TrimSpace(in.ID),
				JSON:    string(data),
			}, nil
		},
	)
}
