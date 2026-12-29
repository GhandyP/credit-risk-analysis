package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/GhandyP/credit-risk-analysis/adapters"
)

// CLI exit codes.
const (
	ExitOK             = 0
	ExitError          = 1
	ExitUsage          = 2
	ExitReviewRequired = 3
)

// cliConfig holds parsed command-line options.
type cliConfig struct {
	input       string
	asOf        string
	format      string
	exportPath  string
	noNarrative bool
	reviewers   string
	decision    string
	reviewer    string
	reason      string
	auditPath   string
	help        bool
}

// cliDeps injects I/O and time for deterministic CLI tests.
type cliDeps struct {
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
	now     func() time.Time
	explain func(context.Context, CreditReview, []Evidence, ExplainOptions) (Narrative, error)
}

func main() {
	deps := cliDeps{
		stdin:   os.Stdin,
		stdout:  os.Stdout,
		stderr:  os.Stderr,
		now:     time.Now,
		explain: Explain,
	}
	os.Exit(runCLI(context.Background(), os.Args[1:], deps))
}

func runCLI(ctx context.Context, args []string, deps cliDeps) int {
	cfg, err := parseFlags(args, deps.stdout, deps.stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		fmt.Fprintf(deps.stderr, "error: %v\n", err)
		return ExitUsage
	}
	if cfg.help {
		return ExitOK
	}

	if cfg.format != "json" && cfg.format != "markdown" && cfg.format != "md" {
		fmt.Fprintf(deps.stderr, "error: unsupported -format %q (use json or markdown)\n", cfg.format)
		return ExitUsage
	}

	asOf := deps.now().UTC()
	if strings.TrimSpace(cfg.asOf) != "" {
		parsed, err := time.Parse("2006-01-02", cfg.asOf)
		if err != nil {
			fmt.Fprintf(deps.stderr, "error: invalid -as-of %q (expected YYYY-MM-DD)\n", cfg.asOf)
			return ExitUsage
		}
		asOf = parsed.UTC()
	}

	decisionMode := cfg.decision != "" || cfg.reviewer != "" || cfg.reason != ""
	if decisionMode && (cfg.decision == "" || cfg.reviewer == "" || cfg.reason == "") {
		fmt.Fprintf(deps.stderr, "error: -decision, -reviewer, and -reason must all be supplied together\n")
		return ExitUsage
	}
	if decisionMode && cfg.reviewers == "" {
		fmt.Fprintf(deps.stderr, "error: -reviewers is required when recording a decision\n")
		return ExitUsage
	}

	src, err := selectSource(cfg.input, deps.stdin)
	if err != nil {
		fmt.Fprintf(deps.stderr, "error: %v\n", err)
		return ExitUsage
	}

	files, err := LoadCreditFiles(src)
	if err != nil {
		fmt.Fprintf(deps.stderr, "error: %v\n", err)
		return ExitError
	}
	if decisionMode && len(files) != 1 {
		fmt.Fprintf(deps.stderr, "error: recording a decision requires exactly one credit file, got %d\n", len(files))
		return ExitUsage
	}

	var reg ReviewerRegistry
	if cfg.reviewers != "" {
		reg, err = loadReviewerRegistry(cfg.reviewers)
		if err != nil {
			fmt.Fprintf(deps.stderr, "error: %v\n", err)
			return ExitError
		}
	}

	auditLog, existingSeq, err := openAuditLog(cfg.auditPath, deps.now)
	if err != nil {
		fmt.Fprintf(deps.stderr, "error: %v\n", err)
		return ExitError
	}

	policy := DefaultPolicy()
	packets := make([]ReviewPacket, 0, len(files))
	refused := false
	var refusedErr error

	for _, f := range files {
		review, err := Analyze(f, policy, asOf)
		if err != nil {
			fmt.Fprintf(deps.stderr, "error: analyze %s: %v\n", f.FileID, err)
			return ExitError
		}
		reviewHash, err := HashReview(review)
		if err != nil {
			fmt.Fprintf(deps.stderr, "error: hash review %s: %v\n", f.FileID, err)
			return ExitError
		}
		fileHash, err := HashFile(f)
		if err != nil {
			fmt.Fprintf(deps.stderr, "error: hash file %s: %v\n", f.FileID, err)
			return ExitError
		}
		if _, err := auditLog.Append(AuditReviewComputed, f.FileID, reviewHash, map[string]any{
			"fileHash":      fileHash,
			"policyVersion": review.PolicyVersion,
			"reviewVersion": review.Version,
			"status":        review.Conclusion.Status,
			"ratioCount":    len(review.Ratios),
			"riskCount":     len(review.Risks),
			"gapCount":      len(review.Gaps),
		}); err != nil {
			fmt.Fprintf(deps.stderr, "error: audit review %s: %v\n", f.FileID, err)
			return ExitError
		}

		rep := Report{Review: review.Normalized()}
		if !cfg.noNarrative {
			explainer := deps.explain
			if explainer == nil {
				explainer = Explain
			}
			narrative, err := explainer(ctx, review, f.Evidence, ExplainOptions{
				ModelName: ModelNameFromEnv(),
			})
			if err != nil {
				fmt.Fprintf(deps.stderr, "error: narrative %s: %v\n", f.FileID, err)
				return ExitError
			}
			merged, err := Merge(review, narrative)
			if err != nil {
				fmt.Fprintf(deps.stderr, "error: narrative guard %s: %v\n", f.FileID, err)
				return ExitError
			}
			rep = merged
			if _, err := auditLog.Append(AuditNarrativeAttached, f.FileID, reviewHash, map[string]any{
				"model":             ModelNameFromEnv(),
				"ratioNotes":        len(merged.Narrative.RatioNotes),
				"riskNotes":         len(merged.Narrative.RiskNotes),
				"gapNotes":          len(merged.Narrative.GapNotes),
				"proposedQuestions": len(merged.Narrative.ProposedQuestions),
			}); err != nil {
				fmt.Fprintf(deps.stderr, "error: audit narrative %s: %v\n", f.FileID, err)
				return ExitError
			}
		}

		var decisionPtr *DecisionRecord
		if decisionMode {
			req := DecisionRequest{
				ReviewerID: cfg.reviewer,
				Outcome:    DecisionOutcome(cfg.decision),
				Reason:     cfg.reason,
			}
			rec, err := Decide(review, reg, req, deps.now().UTC())
			if err != nil {
				if _, auditErr := auditLog.Append(AuditDecisionRefused, f.FileID, reviewHash, map[string]any{
					"reviewerId": req.ReviewerID,
					"outcome":    req.Outcome,
					"error":      err.Error(),
				}); auditErr != nil {
					fmt.Fprintf(deps.stderr, "error: audit refusal %s: %v\n", f.FileID, auditErr)
					return ExitError
				}
				refused = true
				refusedErr = err
			} else {
				decisionPtr = &rec
				if _, err := auditLog.Append(AuditDecisionRecorded, f.FileID, reviewHash, rec); err != nil {
					fmt.Fprintf(deps.stderr, "error: audit decision %s: %v\n", f.FileID, err)
					return ExitError
				}
			}
		}

		packets = append(packets, NewReviewPacket(rep, reviewHash, decisionPtr))
	}

	if cfg.auditPath != "" {
		if err := persistNewAuditEntries(cfg.auditPath, auditLog, existingSeq); err != nil {
			fmt.Fprintf(deps.stderr, "error: persist audit log: %v\n", err)
			return ExitError
		}
	}

	if refused {
		fmt.Fprintf(deps.stderr, "review required: %v\n", refusedErr)
		return ExitReviewRequired
	}

	rendered, err := renderPackets(packets, cfg.format)
	if err != nil {
		fmt.Fprintf(deps.stderr, "error: render output: %v\n", err)
		return ExitError
	}

	if cfg.exportPath != "" {
		if err := writeOutputFile(cfg.exportPath, rendered); err != nil {
			fmt.Fprintf(deps.stderr, "error: write export %s: %v\n", cfg.exportPath, err)
			return ExitError
		}
	}

	if _, err := deps.stdout.Write(rendered); err != nil {
		fmt.Fprintf(deps.stderr, "error: write stdout: %v\n", err)
		return ExitError
	}
	return ExitOK
}

func parseFlags(args []string, stdout, stderr io.Writer) (cliConfig, error) {
	var cfg cliConfig
	fs := flag.NewFlagSet("credit-risk-analysis", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&cfg.input, "input", "", "Path to credit file JSON (or '-' / omitted for stdin)")
	fs.StringVar(&cfg.asOf, "as-of", "", "Reference date YYYY-MM-DD (defaults to current UTC date)")
	fs.StringVar(&cfg.format, "format", "json", "Output format: json or markdown")
	fs.StringVar(&cfg.exportPath, "export", "", "Optional path to write the rendered review packet")
	fs.BoolVar(&cfg.noNarrative, "no-narrative", false, "Skip Gemini narrative generation (offline deterministic mode)")
	fs.StringVar(&cfg.reviewers, "reviewers", "", "Path to reviewer registry JSON")
	fs.StringVar(&cfg.decision, "decision", "", "Human decision outcome: approve|decline|refer|request_more_evidence")
	fs.StringVar(&cfg.reviewer, "reviewer", "", "Registered reviewer ID recording the decision")
	fs.StringVar(&cfg.reason, "reason", "", "Reason recorded with the human decision")
	fs.StringVar(&cfg.auditPath, "audit", "", "Optional path to append-only JSONL audit log")
	fs.BoolVar(&cfg.help, "help", false, "Show usage and exit")
	fs.Usage = func() {
		printUsage(stdout, fs)
	}
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	if cfg.help {
		printUsage(stdout, fs)
		return cfg, nil
	}
	if fs.NArg() > 0 {
		return cfg, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	return cfg, nil
}

func printUsage(w io.Writer, fs *flag.FlagSet) {
	fmt.Fprintln(w, "credit-risk-analysis — deterministic credit-review evidence packet with optional ADK narrative")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "This tool computes financial ratios, risks, gaps, and follow-up questions without making")
	fmt.Fprintln(w, "an automatic credit decision. Only an authorized human reviewer can record a decision.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Flags:")
	prev := fs.Output()
	fs.SetOutput(w)
	fs.PrintDefaults()
	fs.SetOutput(prev)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Environment:")
	fmt.Fprintln(w, "  GOOGLE_API_KEY   Required unless -no-narrative is set")
	fmt.Fprintf(w, "  ADK_MODEL        Optional Gemini model override (default %s)\n", DefaultModelName)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Exit codes:")
	fmt.Fprintln(w, "  0  success")
	fmt.Fprintln(w, "  1  input, protected-data, policy, audit, or model error")
	fmt.Fprintln(w, "  2  invalid CLI usage")
	fmt.Fprintln(w, "  3  human decision refused (unauthorized, incomplete evidence, or invalid request)")
}

func selectSource(input string, stdin io.Reader) (adapters.Source, error) {
	if input == "" || input == "-" {
		if stdin == nil {
			return nil, fmt.Errorf("no input supplied")
		}
		return adapters.ReaderSource{R: stdin}, nil
	}
	return adapters.FileSource{Path: input}, nil
}

func loadReviewerRegistry(path string) (ReviewerRegistry, error) {
	rc, err := (adapters.FileReviewerSource{Path: path}).Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return LoadReviewers(rc)
}

func openAuditLog(path string, clock func() time.Time) (*AuditLog, int, error) {
	if path == "" {
		return NewAuditLog(clock), 0, nil
	}
	data, err := (adapters.JSONLStore{Path: path}).ReadAll()
	if err != nil {
		return nil, 0, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return NewAuditLog(clock), 0, nil
	}
	log, err := LoadAuditLog(bytes.NewReader(data), clock)
	if err != nil {
		return nil, 0, fmt.Errorf("load audit log %s: %w", path, err)
	}
	entries := log.Entries()
	return log, len(entries), nil
}

func persistNewAuditEntries(path string, log *AuditLog, sinceSeq int) error {
	entries := log.Since(sinceSeq)
	if len(entries) == 0 {
		return nil
	}
	var buf bytes.Buffer
	for _, e := range entries {
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return (adapters.JSONLStore{Path: path}).Append(buf.Bytes())
}

func renderPackets(packets []ReviewPacket, format string) ([]byte, error) {
	switch format {
	case "json":
		return RenderJSON(packets)
	case "markdown", "md":
		return []byte(RenderMarkdownAll(packets)), nil
	default:
		return nil, fmt.Errorf("unsupported format %q", format)
	}
}

func writeOutputFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, data, 0o600)
}
