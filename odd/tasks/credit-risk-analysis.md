# credit-risk-analysis — v1 deterministic credit-review evidence packet

Public Go portfolio project (case 65): a deterministic Go ratio/gap/risk engine over a supplied credit file plus a
Google ADK (Go v2) agent that only explains the computed evidence. Ratios, risks, gaps and questions are always produced
by Go; prose never scores, approves or denies credit. Only an authorized human reviewer records a decision.
Repo: `github.com/GhandyP/credit-risk-analysis` (MIT). Branch: `main`, one work-unit commit per slice. Runner: `go test ./... -count=1`.
Delivery: local work-unit commits first; publishing (`gh repo create --public`) needs the user's explicit go-ahead at close.

## Specs

S1 — README "Goal" (verbatim): "Explain financial ratios and missing evidence for a credit review without making an automatic solvency decision."

S2 — README "Run the current prototype" (verbatim): "The shared `internal/adkhelper.Run` uses ADK Go v2.2.0, Gemini, and `gemini-flash-latest`; set `ADK_MODEL` to override the model." Sample prompt (verbatim): "Analyze these anonymized accounts, explain each risk, and list missing evidence. Do not approve credit."

S3 — README "What exists now" (verbatim): "`main.go (exists)` sends account text to one focused Gemini ADK agent. It has no ratio calculator, evidence provenance, policy version, or review record. This is intentionally text-only: it does not access credit files or approve a facility."

S4 — README "Missing elements" → Contract (verbatim): "**Contract:** Define `CreditFile{periods, liabilities, income, evidence[]}` -> `CreditReview{ratios, risks, gaps, questions, version}`."

S5 — README "Missing elements" → ADK layer (verbatim): "**ADK layer:** Add read-only evidence retrieval and a schema-constrained explanation agent; keep approval out of the tool set."

S6 — README "Missing elements" → Domain boundary (verbatim): "**Domain boundary:** Add financial import, ratio/calculation, policy, reviewer, and decision-record adapters."

S7 — README "Missing elements" → Fixtures and safety (verbatim): "**Fixtures and safety:** Test incomplete accounts, unusual ratios, restatements, protected data, and mandatory human review."

S8 — README "Target structure" (verbatim):

```text
65-credit-risk-analysis/
├── main.go (exists)
├── README.md (exists)
├── schema.go (next)
├── analysis.go (next)
├── adapters/credit_file.go (next)
├── testdata/credit_cases.json (next)
└── main_test.go (next)
```

S9 — README "Implementation order" (verbatim, five steps): "1. Define periods, ratios, evidence, risk, gap, and policy-version types." / "2. Implement pure ratio calculations and missing-data rules." / "3. Add evidence retrieval and structured narrative only." / "4. Test unusual ratios, restatements, incomplete files, and policy changes." / "5. Send a review packet to a qualified human; do not automate approval."

S10 — README "Done when" (verbatim): "Every risk has a ratio/evidence reference or is marked unknown." / "Missing evidence blocks a definitive conclusion." / "Calculations are deterministic and tested." / "Only an authorized reviewer can make the credit decision."

S11 — README "Next improvement" (verbatim): "Implement the ratio calculator and a three-period anonymized fixture."

S12 — user request (verbatim): "mira vamos a hacer un odd para hacer este programa para mi portafolio de gtihub como siempre , con un x100 de velocidad y sin perder elementos , estructuras y calidad"

S13 — prototype agent instruction (verbatim, from `main.go`): "Analyze the financial evidence supplied by the user for credit-risk indicators. Show ratio inputs when provided, list missing data, and never approve or deny credit."

S14 — Assumptions (not user-stated; same defaults as sibling cases 62/63, to be confirmed at close): repo/module `credit-risk-analysis`, MIT license, full README scope, delivery on `main`, publishing as a public GitHub repo only after explicit go-ahead.

Non-goals (v1, from S3 and S13): no connection to a credit bureau, core banking, or any credit file store; no write tools bound to the agent; the LLM never approves, denies, scores, or recomputes; no third-party data or network service beyond the optional Gemini narrative call; no automatic decision of any kind.

## Tasks

| ID | Task | Specs | Route | Commit |
| --- | --- | --- | --- | --- |
| T1 | Bootstrap: `git init -b main`, MIT `LICENSE`, `.gitignore`, archive legacy `README.md`/`main.go` under `.legacy-prototype/`, standalone `go.mod` (ADK v2.9.2, go 1.26.10), compiling stub `main.go`, ADK deps resolved | S12, S14 | inline | |
| T2 | Contract (`schema.go`, RED tests first): `CreditFile{periods, liabilities, income, evidence[]}`, `Statement` with nullable amounts (missing != 0), `Evidence` with provenance, `Ratio`/`Risk`/`Gap`/`Question`/`Warning`, `CreditReview{ratios, risks, gaps, questions, version}`, `DecisionRecord`, validation (every risk has a ratio/evidence ref or is unknown), empty slices marshal as `[]` | S4, S9.1, S10 | inline | |
| T3 | Policy and ratio calculator (`policy.go`, `ratios.go`): versioned thresholds, 9 pure ratios, non-meaningful denominators, plausibility ranges | S9.2, S10, S11 | delegated writer W1 | |
| T4 | Gaps, questions, restatements, risks and orchestrator (`gaps.go`, `risks.go`, `analysis.go`) + `testdata/credit_cases.json` three-period fixture and edge fixtures | S4, S7, S9.2/9.4, S10, S11 | delegated writer W1 | |
| T5 | Import and protected-data guard (`import.go`, `protect.go`, `adapters/credit_file.go`) | S6, S7, S8 | delegated writer W2 | |
| T6 | Read-only evidence tool, ADK explainer agent, narrative merger with decision-language guard (`adapters/evidence.go`, `agent.go`, `report.go`) | S1, S5, S9.3, S10, S13 | delegated writer W3 | |
| T7 | Governance: hash-chained append-only audit log, reviewer registry, decision gate (`audit.go`, `review.go`, `adapters/reviewers.go`, `adapters/decision_store.go`) | S6, S7, S9.5, S10 | delegated writer W4 | |
| T8 | Deterministic JSON/Markdown export with goldens (`export.go`) | S4, S8, S9.5 | inline | |
| T9 | CLI (`main.go`, `main_test.go`): flags, exit codes, offline deterministic path, examples | S2, S3, S8, S10 | inline | |
| T10 | README rewrite + CI workflow + `examples/` | S1, S2, S3, S8, S10, S11 | inline | |
| T11 | Full verification (`gofmt`, `vet`, `build`, `test`), seam check of parallel units, honest gap report | S10 | inline | |
| T12 | Closure: reconcile README "Done when", record commits, ask for publish go-ahead | S10, S12, S14 | inline | |

## Log

L1 — user request (verbatim): "mira vamos a hacer un odd para hacer este programa para mi portafolio de gtihub como siempre , con un x100 de velocidad y sin perder elementos , estructuras y calidad"

L2 — exploration evidence (2026-12-28): case directory holds only `README.md`, `main.go`, `.atl/`; no git repo above it. `go1.26.4`, `GOTOOLCHAIN=auto`, ADK v2 cached through `v2.11.0` (`v2.9.2` needs go 1.26.10, resolved offline by cached toolchains), genai cached to `v1.82.0`. Sibling cases 62/63 are documented in Engram (`odd/financial-analysis-reporting-go/tasks`, `odd/risk-fraud-detection/tasks`) but their source trees are not on disk; their pattern is reused: standalone module off the private `internal/adkhelper`, deterministic Go core, text-only output schema, injected `model.LLM` for offline agent tests, hash-friendly goldens, CI with gofmt/vet/build/test. Lessons carried: `git init` first (default branch must be renamed to `main`), no history rewrite (fix-forward commits), single `go mod tidy` before parallel work, MAD-style test expectations computed by hand first.

L3 — speed plan (the user asked for x100 speed without losing structure): T2 lands first as the shared contract; T3-T4, T5, T6, T7 run as four parallel writers with disjoint edit surfaces, each validating inside a scratch copy of `schema.go` + its own files (the package does not compile until all land); the parent owns git, `go.mod`, `main.go`, export, CLI, docs; one seam check (full suite) at the end.
