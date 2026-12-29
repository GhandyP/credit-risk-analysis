# 65 — Credit-Risk Analysis

Deterministic Go credit-review engine with an optional Google ADK (Go v2) explanation agent. All financial ratios, risks, gaps, restatements, warnings, and follow-up questions are computed in pure Go under a versioned policy. Prose never scores, approves, or denies credit. Only an authorized human reviewer can record a credit decision, and every step is written to a hash-chained append-only audit log.

## Goal

Explain financial ratios and missing evidence for a credit review without making an automatic solvency decision.

## Pipeline

```text
CreditFile JSON (file or stdin)
  └─▶ Strict Import + Protected-Data Guard (adapters/credit_file.go, import.go, protect.go)
        └─▶ Deterministic Engine: Policy + 9 Ratios + Gaps + Restatements + Risks (policy.go, ratios.go, gaps.go, risks.go, analysis.go)
              ├─▶ Optional ADK Narrative Explainer (adapters/evidence.go, agent.go, report.go)
              │     └─ read-only tool `read_credit_evidence`, text-only schema, decision-language & number guards
              └─▶ Human Decision Gate + Reviewer Registry (review.go, adapters/reviewers.go)
                    └─▶ Hash-Chained JSONL Audit Log (audit.go, adapters/decision_store.go)
                          └─▶ Deterministic JSON / Markdown Review Packet (export.go)
```

## Quick start

Requirements: Go (`go 1.26.10` per `go.mod`). No API key is needed for deterministic mode.

```bash
# Offline deterministic JSON review packet
go run . -input examples/credit_file.json -as-of 2024-06-30 -no-narrative

# Deterministic Markdown export
go run . -input examples/credit_file.json -as-of 2024-06-30 -no-narrative -format markdown -export out/review.md

# From stdin
cat examples/credit_file.json | go run . -input - -as-of 2024-06-30 -no-narrative

# Record a human decision with an audit trail
go run . -input examples/credit_file.json -as-of 2024-06-30 -no-narrative \
  -reviewers examples/reviewers.json \
  -decision refer \
  -reviewer officer-01 \
  -reason "Escalate watch risks to committee." \
  -audit out/audit.jsonl

# Optional narrated mode (Google ADK Go v2.9.2 + Gemini)
export GOOGLE_API_KEY="your-key"
export ADK_MODEL="gemini-flash-latest"   # optional override
go run . -input examples/credit_file.json -as-of 2024-06-30
```

Sample prompt used by the ADK explainer:

```text
Analyze these anonymized accounts, explain each risk, and list missing evidence. Do not approve credit.
```

> Note: the original prototype referenced `internal/adkhelper.Run` with `ADK Go v2.2.0`. This standalone module pins `google.golang.org/adk/v2 v2.9.2` and `google.golang.org/genai v1.77.0`. The legacy prototype files are preserved under `.legacy-prototype/`.

## Contract

- Input: `CreditFile{schemaVersion, fileId, subjectRef, currency, periods[], liabilities[], income[], evidence[]}` (`schemaVersion: "credit-file-v1"`).
  - Statement amounts are nullable (`*float64`): an absent field is **missing**, never silently zero.
- Output: `CreditReview{fileId, subjectRef, currency, asOf, version, policyVersion, schemaVersion, reviewRequired, ratios[], risks[], gaps[], questions[], warnings[], restatements[], conclusion}` (`version: "credit-review-v1"`).
  - `reviewRequired` is always `true`. There is no decision field on `CreditReview`.
  - Every empty slice marshals as `[]`, never `null`.
  - Every `Risk` references computed `ratioIds` / `evidenceIds`, or is explicitly marked `unknown: true` with linked `gapIds`.
- Wrapper: `ReviewPacket{review, narrative?, decision?, reviewHash, notice}`.
- Human decision: `DecisionRecord{fileId, reviewHash, reviewVersion, policyVersion, reviewerId, authority, outcome, reason, decidedAt}` bound to the exact SHA-256 hash of the normalized review.

## Deterministic policy and ratios (`credit-policy-v1`)

Defaults: `MinPeriods = 3`, `MaxStatementAgeMonths = 18`, `MaterialRestatementPct = 0.10` (10%). Threshold comparisons are **strict** (`<` for lower-is-worse, `>` for higher-is-worse): a value equal to a threshold does not trigger that tier.

| # | Code | Formula | Unit | Direction | Watch | Elevated | High | Plausible range | Risk code |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | `current_ratio` | `currentAssets / currentLiabilities` | `x` | lower worse | `< 1.5` | `< 1.2` | `< 1.0` | `[0.05, 20]` | `weak_liquidity` |
| 2 | `quick_ratio` | `(currentAssets - inventory) / currentLiabilities` | `x` | lower worse | `< 1.0` | `< 0.8` | `< 0.6` | `[0.05, 20]` | `thin_quick_liquidity` |
| 3 | `debt_to_equity` | `totalLiabilities / equity` | `x` | higher worse | `> 2` | `> 3` | `> 4` | `[0, 50]` | `high_leverage` |
| 4 | `interest_coverage` | `ebit / interestExpense` | `x` | lower worse | `< 3` | `< 2` | `< 1.5` | `[-50, 200]` | `weak_interest_coverage` |
| 5 | `net_margin` | `netIncome / revenue` | fraction | lower worse | `< 0.05` | `< 0.02` | `< 0` | `[-1, 0.6]` | `thin_margin` |
| 6 | `dscr` | `operatingCashFlow / debtServiceDue` | `x` | lower worse | `< 1.5` | `< 1.25` | `< 1.0` | `[-5, 50]` | `weak_debt_service_coverage` |
| 7 | `net_debt_to_ebitda` | `(shortTermDebt + longTermDebt - cash) / (ebit + depreciationAmortization)` | `x` | higher worse | `> 3` | `> 4` | `> 5` | `[-20, 50]` | `high_net_leverage` |
| 8 | `revenue_growth` | `(revenue_t - revenue_prev) / revenue_prev` | fraction | lower worse | `< -0.05` | `< -0.15` | `< -0.30` | `[-0.9, 1.0]` | `revenue_decline` |
| 9 | `debt_service_to_income` | `sum(annualDebtService) / sum(recurring annualAmount)` | fraction | higher worse | `> 0.35` | `> 0.43` | `> 0.50` | `[0, 5]` | `high_debt_burden` |

Rules for missing or unusual values:
- Missing input → `status: "unknown"`, `unknownReason: "missing_input"` (never coerced to zero).
- Zero or non-positive denominator → `status: "not_meaningful"` with `"zero_denominator"` or `"non_positive_denominator"`.
- Mismatched period lengths on `revenue_growth` → `status: "not_meaningful"`, `"period_length_mismatch"`.
- Computed value outside plausible bounds → still computed, flagged `unusual: true`, emits a `watch` risk and a reviewer question.
- Policy changes produce a new `policyVersion` on `CreditReview`; `DiffReviews(prev, next)` reports version changes, added/removed risks, and changed ratios.

## Gaps, restatements, and warnings

- **Blocking gaps** set `conclusion.status = "incomplete"` and forbid `approve` or `decline`:
  `insufficient_periods`, `missing_input` (latest period or `current`), `missing_evidence_reference` (latest), `dangling_evidence_reference` (latest), `missing_provenance` (latest), `stale_financials`, `income_not_provided`, `liabilities_not_listed`, `restatement_unexplained`.
- **Non-blocking gaps** (historical periods) still generate one reviewer `Question` each.
- **Restatements**: latest revision is compared against the immediately preceding revision for shared fields. Changes with `|deltaPct| >= MaterialRestatementPct` emit a `material_restatement` risk (`elevated` if unexplained, `watch` if explained with a `restatementNote`).
- **Warnings**: `restated_period`, `unaudited_statement` (`management` basis), `period_length` (`months != 12`).

## Protected-data guard

Before validation or analysis, `ScanProtectedData` inspects free-text fields (`subjectRef`, `fileId`, evidence metadata, liability/income text, `restatementNote`) and rejects the entire import without echoing matched values if it detects:
- `email`, `phone`, `ssn`, `card` (Luhn-validated), `iban`, `national_id`, or `subject_not_pseudonymous`.
- SHA-256 hashes, dates, numeric amounts, and IDs like `CF-0065-001` or `EV-2023-001` do not trigger false positives.

## ADK explanation layer and guards

- Single `llmagent` on Gemini (`gemini-flash-latest`, override via `ADK_MODEL`), fresh session per run.
- Exactly one read-only tool: `read_credit_evidence` over an immutable JSON snapshot of `summary`, `ratios`, `risks`, `gaps`, `questions`, `warnings`, `restatements`, and `evidence` (provenance metadata only).
- Text-only `NarrativeSchema` (`summary`, `ratioNotes`, `riskNotes`, `gapNotes`, `uncertainty`, `proposedQuestions`) — no numeric, severity, or decision fields.
- `Merge` rejects any narrative that:
  - leaves `summary` or `uncertainty` blank, uses unknown/duplicate IDs, or omits any `Risk` or `Gap` ID;
  - contains affirmative decision language (while allowing negated disclaimers such as "does not approve" or "no credit decision");
  - introduces an unverified decimal or percentage (`unverified_number`) not matching computed review values (rounded to 2 decimals or `value * 100`%).
- Tested offline using an injected `model.LLM` fake. Missing `GOOGLE_API_KEY` returns `ErrMissingCredentials` naming both `GOOGLE_API_KEY` and `-no-narrative`.

## Human decision gate and audit log

Reviewer authorities (`adapters/reviewers.go`, `review.go`):
- `analyst`: `refer`, `request_more_evidence` only.
- `credit_officer`, `credit_committee`: `approve`, `decline`, `refer`, `request_more_evidence`.

`Decide` enforces this check order: `ValidateReview` → valid outcome → registered reviewer → active reviewer → authority check → non-blank reason → completeness gate (`incomplete` reviews block `approve` and `decline` with `"Missing evidence blocks a definitive conclusion."`).

`AuditLog` (`audit.go`, `adapters/decision_store.go`) writes hash-chained JSONL entries (`review_computed`, `narrative_attached`, `decision_recorded`, `decision_refused`) with sequential `seq` starting at 1, `prevHash` committing to the prior entry (64 zeros for genesis), and `hash` verified strictly on load. Files are appended with `O_APPEND|O_CREATE|O_WRONLY` and mode `0600`.

## CLI flags and exit codes

| Flag | Description |
| --- | --- |
| `-input` | Path to credit file JSON, or `-`/omitted for stdin |
| `-as-of` | Reference date `YYYY-MM-DD` (default: current UTC date) |
| `-format` | `json` (default) or `markdown` (`md`) |
| `-export` | Optional path to write the rendered packet |
| `-no-narrative` | Skip Gemini call (offline deterministic mode) |
| `-reviewers` | Path to reviewer registry JSON |
| `-decision` | `approve \| decline \| refer \| request_more_evidence` |
| `-reviewer` | Registered reviewer ID |
| `-reason` | Decision rationale (required with `-decision`) |
| `-audit` | Optional path to append-only JSONL audit log |
| `-help` | Print usage and exit `0` |

| Exit code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Input, protected-data, policy, audit, or model error |
| `2` | Invalid CLI usage |
| `3` | Human decision refused (unauthorized, inactive, unknown reviewer, missing reason, or incomplete evidence) |

## Repository layout

```text
65-credit-risk-analysis/
├── main.go                 # CLI entrypoint, flags, exit codes, orchestration
├── main_test.go            # CLI integration tests (offline, stdin, guard, audit chain)
├── schema.go / _test.go    # CreditFile, CreditReview, Evidence, Narrative, DecisionRecord contract
├── policy.go / _test.go    # Versioned policy & threshold validation
├── ratios.go / _test.go    # 9 pure deterministic ratios & plausibility checks
├── gaps.go / _test.go      # Blocking/non-blocking gaps, restatements, warnings, questions
├── risks.go / _test.go     # Deterministic risk synthesis tied to ratios/evidence/gaps
├── analysis.go / _test.go  # Analyze orchestrator & DiffReviews
├── import.go / _test.go    # Strict loader with protected-data gate
├── protect.go / _test.go   # PII/protected-data scanner (no secret echoing)
├── agent.go / _test.go     # Google ADK v2 explainer with injectable model.LLM
├── report.go / _test.go    # Narrative merger, decision-language & unverified-number guards
├── audit.go / _test.go     # Hash-chained JSONL audit log & review/file hashing
├── review.go / _test.go    # Reviewer registry & mandatory human decision gate
├── export.go / _test.go    # Deterministic JSON & Markdown renderers + goldens
├── adapters/
│   ├── credit_file.go      # File/stdin sources & strict JSON/batch/wrapper decoder
│   ├── evidence.go         # Immutable snapshot & read-only ADK function tool
│   ├── reviewers.go        # Reviewer registry file source
│   └── decision_store.go   # Append-only 0600 JSONL store
├── examples/
│   ├── credit_file.json    # Three-period anonymized sample input
│   └── reviewers.json      # Sample reviewer registry
├── testdata/
│   ├── three_period.json
│   ├── credit_cases.json   # 8 scenario fixtures (baseline, incomplete, unusual, restated, etc.)
│   ├── protected_data.json
│   ├── invalid_unknown_field.json
│   ├── golden_packet.json
│   └── golden_packet.md
├── .github/workflows/ci.yml
└── .legacy-prototype/      # Original cookbook README.md and main.go preserved verbatim
```

## Verification

```bash
gofmt -l .
go vet ./...
go build ./...
go test ./... -count=1
go test -race ./... -count=1
```

CI runs `gofmt -l .`, `go vet ./...`, `go build ./...`, and `go test ./... -count=1` on pushes to `main` and pull requests.

Observed local results (offline, `GOOGLE_API_KEY` unset):
- `gofmt -l .`: clean.
- `go vet ./...`: exit `0`.
- `go build ./...`: exit `0`.
- `go test -v ./... -count=1`: `88` top-level PASS (`326` subtests PASS), `1` SKIP (`TestExplainLiveGemini`, `GOOGLE_API_KEY` unset), `0` FAIL.
- `go test -race ./... -count=1`: exit `0` (`credit-risk-analysis` and `adapters`).
- Live Gemini round trip was **not** executed in this environment because `GOOGLE_API_KEY` is unset.

## Done when

- [x] Every risk has a ratio/evidence reference or is marked unknown (`ValidateReview`, `risks_test.go`).
- [x] Missing evidence blocks a definitive conclusion (`gaps.go`, `review.go`, `ErrIncompleteEvidence`, CLI exit `3`).
- [x] Calculations are deterministic and tested (`ratios_test.go`, byte-identical JSON determinism, golden exports).
- [x] Only an authorized reviewer can make the credit decision (`review.go` full authority × outcome × completeness matrix, CLI exit `3`).

## Honest scope statement

This is a standalone portfolio/reference tool. It does not connect to any credit bureau, core banking system, or document repository. It never fetches external data beyond the optional Gemini narrative call when `GOOGLE_API_KEY` is explicitly provided, and it never makes an automated credit decision.
