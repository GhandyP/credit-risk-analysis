package adapters

import (
	"encoding/json"
	"strings"
	"testing"

	"google.golang.org/genai"
)

func narTestSnapshotInput() map[string]any {
	return map[string]any{
		"summary": map[string]any{
			"fileId": "CF-001",
			"status": "incomplete",
		},
		"risks": []map[string]any{
			{"id": "RK-1", "severity": "elevated", "summary": "Low liquidity"},
			{"id": "RK-2", "severity": "watch", "summary": "Missing tax filing"},
		},
		"notes": "plain text section",
	}
}

func TestEvidenceSnapshotSectionsSortedAndFileID(t *testing.T) {
	snap, err := NewEvidenceSnapshot("CF-001", narTestSnapshotInput())
	if err != nil {
		t.Fatalf("NewEvidenceSnapshot returned unexpected error: %v", err)
	}
	if got := snap.FileID(); got != "CF-001" {
		t.Fatalf("FileID() = %q, want %q", got, "CF-001")
	}
	want := []string{"notes", "risks", "summary"}
	got := snap.Sections()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("Sections() = %v, want %v", got, want)
	}

	// Mutating the returned slice must not mutate snapshot state.
	got[0] = "tampered"
	if again := snap.Sections(); again[0] != "notes" {
		t.Fatalf("Sections() leaked internal slice: got %v", again)
	}
}

func TestEvidenceSnapshotImmutabilityOnInputMutation(t *testing.T) {
	input := narTestSnapshotInput()
	snap, err := NewEvidenceSnapshot("CF-IMM", input)
	if err != nil {
		t.Fatalf("NewEvidenceSnapshot failed: %v", err)
	}

	// Mutate nested maps, slices, and top-level map after creation.
	summary := input["summary"].(map[string]any)
	summary["status"] = "mutated"
	risks := input["risks"].([]map[string]any)
	risks[0]["summary"] = "mutated risk"
	input["injected"] = true
	delete(input, "notes")

	raw, err := snap.Read("summary", "")
	if err != nil {
		t.Fatalf("Read(summary) failed: %v", err)
	}
	if strings.Contains(string(raw), "mutated") {
		t.Fatalf("snapshot summary mutated after input change: %s", raw)
	}
	riskRaw, err := snap.Read("risks", "RK-1")
	if err != nil {
		t.Fatalf("Read(risks, RK-1) failed: %v", err)
	}
	if !strings.Contains(string(riskRaw), "Low liquidity") {
		t.Fatalf("snapshot risk mutated after input change: %s", riskRaw)
	}
	if _, err := snap.Read("notes", ""); err != nil {
		t.Fatalf("deleting input key affected snapshot: %v", err)
	}
	if _, err := snap.Read("injected", ""); err == nil {
		t.Fatalf("injecting input key affected snapshot")
	}
}

func TestEvidenceSnapshotReadCloneSemantics(t *testing.T) {
	snap, err := NewEvidenceSnapshot("CF-CLONE", narTestSnapshotInput())
	if err != nil {
		t.Fatalf("NewEvidenceSnapshot failed: %v", err)
	}

	first, err := snap.Read("risks", "RK-1")
	if err != nil {
		t.Fatalf("Read(risks, RK-1) failed: %v", err)
	}
	for i := range first {
		first[i] = 'X'
	}

	second, err := snap.Read("risks", "RK-1")
	if err != nil {
		t.Fatalf("second Read(risks, RK-1) failed: %v", err)
	}
	if !strings.Contains(string(second), "Low liquidity") {
		t.Fatalf("mutating returned Read slice corrupted snapshot: %s", second)
	}

	whole, err := snap.Read("summary", "")
	if err != nil {
		t.Fatalf("Read(summary) failed: %v", err)
	}
	whole[0] = '['
	wholeAgain, err := snap.Read("summary", "")
	if err != nil {
		t.Fatalf("second Read(summary) failed: %v", err)
	}
	if wholeAgain[0] != '{' {
		t.Fatalf("mutating full section bytes corrupted snapshot: %s", wholeAgain)
	}
}

func TestEvidenceSnapshotReadByIDAndErrors(t *testing.T) {
	snap, err := NewEvidenceSnapshot("CF-ERR", narTestSnapshotInput())
	if err != nil {
		t.Fatalf("NewEvidenceSnapshot failed: %v", err)
	}

	item, err := snap.Read("risks", "RK-2")
	if err != nil {
		t.Fatalf("Read(risks, RK-2) failed: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(item, &decoded); err != nil {
		t.Fatalf("returned item is not valid JSON: %v", err)
	}
	if decoded["id"] != "RK-2" {
		t.Fatalf("decoded id = %v, want RK-2", decoded["id"])
	}

	// Unknown section names available sections.
	_, err = snap.Read("missing", "")
	if err == nil {
		t.Fatal("expected error for unknown section, got nil")
	}
	for _, want := range []string{"notes", "risks", "summary"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("unknown section error %q does not list available section %q", err.Error(), want)
		}
	}

	// Unknown id names available ids.
	_, err = snap.Read("risks", "RK-999")
	if err == nil {
		t.Fatal("expected error for unknown id, got nil")
	}
	for _, want := range []string{"RK-1", "RK-2"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("unknown id error %q does not list available id %q", err.Error(), want)
		}
	}

	// Reading by id on non-array section fails clearly.
	if _, err := snap.Read("summary", "S-1"); err == nil {
		t.Fatal("expected error when reading by id from non-array section")
	}

	// Unmarshalable input fails during construction.
	if _, err := NewEvidenceSnapshot("CF-BAD", map[string]any{"bad": make(chan int)}); err == nil {
		t.Fatal("expected error for unmarshalable section")
	}

	// Blank section name fails during construction.
	if _, err := NewEvidenceSnapshot("CF-BAD", map[string]any{" ": "x"}); err == nil {
		t.Fatal("expected error for blank section name")
	}
}

func TestNewEvidenceToolMetadataAndReadOnlyContract(t *testing.T) {
	if _, err := NewEvidenceTool(nil); err == nil {
		t.Fatal("expected error when creating evidence tool from nil snapshot")
	}

	snap, err := NewEvidenceSnapshot("CF-TOOL", narTestSnapshotInput())
	if err != nil {
		t.Fatalf("NewEvidenceSnapshot failed: %v", err)
	}
	tl, err := NewEvidenceTool(snap)
	if err != nil {
		t.Fatalf("NewEvidenceTool failed: %v", err)
	}
	if tl.Name() != EvidenceToolName {
		t.Fatalf("tool.Name() = %q, want %q", tl.Name(), EvidenceToolName)
	}
	if tl.IsLongRunning() {
		t.Fatal("evidence tool must not be long-running")
	}
	desc := tl.Description()
	for _, sec := range snap.Sections() {
		if !strings.Contains(desc, sec) {
			t.Fatalf("tool description %q must enumerate section %q", desc, sec)
		}
	}

	type declarer interface {
		Declaration() *genai.FunctionDeclaration
	}
	d, ok := tl.(declarer)
	if !ok {
		t.Fatal("evidence tool must expose a FunctionDeclaration")
	}
	decl := d.Declaration()
	if decl == nil {
		t.Fatal("Declaration() returned nil")
	}
	if decl.Name != EvidenceToolName {
		t.Fatalf("decl.Name = %q, want %q", decl.Name, EvidenceToolName)
	}
	if decl.ParametersJsonSchema == nil {
		t.Fatal("decl.ParametersJsonSchema must be present")
	}
}
