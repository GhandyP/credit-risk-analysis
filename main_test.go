package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cliFixedClock() time.Time {
	return time.Date(2024, 6, 30, 12, 0, 0, 0, time.UTC)
}

func cliTestDeps(stdin string) (cliDeps, *bytes.Buffer, *bytes.Buffer) {
	var stdout, stderr bytes.Buffer
	deps := cliDeps{
		stdin:  strings.NewReader(stdin),
		stdout: &stdout,
		stderr: &stderr,
		now:    cliFixedClock,
		explain: func(context.Context, CreditReview, []Evidence, ExplainOptions) (Narrative, error) {
			return Narrative{}, ErrMissingCredentials
		},
	}
	return deps, &stdout, &stderr
}

func TestCLIHelp(t *testing.T) {
	deps, stdout, stderr := cliTestDeps("")
	code := runCLI(context.Background(), []string{"-help"}, deps)
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	for _, want := range []string{"-no-narrative", "GOOGLE_API_KEY", "ADK_MODEL", "Exit codes:"} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("help output missing %q:\n%s", want, stdout.String())
		}
	}
}

func TestCLIUsageErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"bad format", []string{"-format", "xml"}, "unsupported -format"},
		{"bad as-of", []string{"-as-of", "30-06-2024"}, "invalid -as-of"},
		{"partial decision flags", []string{"-decision", "approve"}, "must all be supplied"},
		{"decision without reviewers", []string{"-decision", "approve", "-reviewer", "r1", "-reason", "ok"}, "-reviewers is required"},
		{"positional arg", []string{"extra.json"}, "unexpected positional"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps, _, stderr := cliTestDeps("")
			code := runCLI(context.Background(), tc.args, deps)
			if code != ExitUsage {
				t.Fatalf("exit = %d, want %d (stderr=%s)", code, ExitUsage, stderr.String())
			}
			if !strings.Contains(stderr.String(), tc.want) {
				t.Fatalf("stderr %q missing %q", stderr.String(), tc.want)
			}
		})
	}
}

func TestCLIOfflineJSONAndMarkdown(t *testing.T) {
	inputPath := filepath.Join("testdata", "three_period.json")
	deps, stdout, stderr := cliTestDeps("")
	code := runCLI(context.Background(), []string{
		"-input", inputPath,
		"-as-of", "2024-06-30",
		"-no-narrative",
		"-format", "json",
	}, deps)
	if code != ExitOK {
		t.Fatalf("json exit = %d, stderr = %s", code, stderr.String())
	}
	var pkt ReviewPacket
	if err := json.Unmarshal(stdout.Bytes(), &pkt); err != nil {
		t.Fatalf("decode packet: %v\n%s", err, stdout.String())
	}
	if pkt.Review.FileID == "" || !pkt.Review.ReviewRequired || pkt.Decision != nil || pkt.Narrative != nil {
		t.Fatalf("unexpected packet: fileId=%q required=%v decision=%v narrative=%v",
			pkt.Review.FileID, pkt.Review.ReviewRequired, pkt.Decision, pkt.Narrative)
	}
	if pkt.Review.Conclusion.Status != StatusReadyForReview {
		t.Fatalf("three_period fixture should be ready_for_review, got %s (blocking=%v)",
			pkt.Review.Conclusion.Status, pkt.Review.Conclusion.BlockingGapIDs)
	}

	tmpExport := filepath.Join(t.TempDir(), "out", "packet.md")
	deps, stdout, stderr = cliTestDeps("")
	code = runCLI(context.Background(), []string{
		"-input", inputPath,
		"-as-of", "2024-06-30",
		"-no-narrative",
		"-format", "markdown",
		"-export", tmpExport,
	}, deps)
	if code != ExitOK {
		t.Fatalf("md exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "# Credit review packet:") {
		t.Fatalf("markdown stdout missing title:\n%s", stdout.String())
	}
	exported, err := os.ReadFile(tmpExport)
	if err != nil {
		t.Fatal(err)
	}
	if string(exported) != stdout.String() {
		t.Fatal("exported file must match stdout byte-for-byte")
	}
}

func TestCLIReadsStdin(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "three_period.json"))
	if err != nil {
		t.Fatal(err)
	}
	deps, stdout, stderr := cliTestDeps(string(data))
	code := runCLI(context.Background(), []string{"-input", "-", "-as-of", "2024-06-30", "-no-narrative"}, deps)
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"reviewRequired": true`) {
		t.Fatalf("unexpected stdin output:\n%s", stdout.String())
	}
}

func TestCLIMissingCredentialsDiagnostic(t *testing.T) {
	t.Setenv("GOOGLE_API_KEY", "")
	deps, _, stderr := cliTestDeps("")
	deps.explain = Explain
	code := runCLI(context.Background(), []string{
		"-input", filepath.Join("testdata", "three_period.json"),
		"-as-of", "2024-06-30",
	}, deps)
	if code != ExitError {
		t.Fatalf("exit = %d, want %d", code, ExitError)
	}
	if !strings.Contains(stderr.String(), "GOOGLE_API_KEY") || !strings.Contains(stderr.String(), "-no-narrative") {
		t.Fatalf("missing credential message should name GOOGLE_API_KEY and -no-narrative, got: %s", stderr.String())
	}
}

func TestCLIProtectedDataRejected(t *testing.T) {
	deps, stdout, stderr := cliTestDeps("")
	code := runCLI(context.Background(), []string{
		"-input", filepath.Join("testdata", "protected_data.json"),
		"-no-narrative",
	}, deps)
	if code != ExitError {
		t.Fatalf("exit = %d, want %d", code, ExitError)
	}
	if stdout.Len() != 0 {
		t.Fatalf("protected file must not produce partial output: %s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "protected data") {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
	if strings.Contains(stderr.String(), "jane.doe@example.com") {
		t.Fatalf("stderr must not echo protected email: %s", stderr.String())
	}
}

func TestCLIDecisionGateAndAuditChain(t *testing.T) {
	auditPath := filepath.Join(t.TempDir(), "audit.jsonl")
	reviewersPath := filepath.Join("examples", "reviewers.json")
	inputPath := filepath.Join("testdata", "three_period.json")

	// Unauthorized analyst trying to approve must be refused with exit 3 and audited.
	deps, stdout, stderr := cliTestDeps("")
	code := runCLI(context.Background(), []string{
		"-input", inputPath,
		"-as-of", "2024-06-30",
		"-no-narrative",
		"-reviewers", reviewersPath,
		"-decision", "approve",
		"-reviewer", "analyst-01",
		"-reason", "Looks okay to me",
		"-audit", auditPath,
	}, deps)
	if code != ExitReviewRequired {
		t.Fatalf("analyst approve exit = %d, want %d (stderr=%s)", code, ExitReviewRequired, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("refused decision must not emit a packet: %s", stdout.String())
	}

	// Authorized officer recording a decision succeeds and appends to the same audit chain.
	deps, stdout, stderr = cliTestDeps("")
	code = runCLI(context.Background(), []string{
		"-input", inputPath,
		"-as-of", "2024-06-30",
		"-no-narrative",
		"-reviewers", reviewersPath,
		"-decision", "refer",
		"-reviewer", "officer-01",
		"-reason", "Escalate watch risks to committee.",
		"-audit", auditPath,
	}, deps)
	if code != ExitOK {
		t.Fatalf("officer refer exit = %d, stderr = %s", code, stderr.String())
	}
	var pkt ReviewPacket
	if err := json.Unmarshal(stdout.Bytes(), &pkt); err != nil {
		t.Fatal(err)
	}
	if pkt.Decision == nil || pkt.Decision.Outcome != OutcomeRefer || pkt.Decision.ReviewerID != "officer-01" {
		t.Fatalf("unexpected decision: %+v", pkt.Decision)
	}

	raw, err := os.ReadFile(auditPath)
	if err != nil {
		t.Fatal(err)
	}
	log, err := LoadAuditLog(bytes.NewReader(raw), cliFixedClock)
	if err != nil {
		t.Fatalf("audit chain invalid: %v", err)
	}
	entries := log.Entries()
	if len(entries) != 4 {
		t.Fatalf("want 4 audit entries (computed, refused, computed, recorded), got %d", len(entries))
	}
	wantActions := []AuditAction{
		AuditReviewComputed,
		AuditDecisionRefused,
		AuditReviewComputed,
		AuditDecisionRecorded,
	}
	for i, want := range wantActions {
		if entries[i].Action != want {
			t.Fatalf("entry[%d].Action = %s, want %s", i, entries[i].Action, want)
		}
	}
}
