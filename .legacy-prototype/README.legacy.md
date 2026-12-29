# 65 — Credit-risk analysis

## Goal

Explain financial ratios and missing evidence for a credit review without making an automatic solvency decision.

## Run the current prototype

From this case directory:

```bash
export GOOGLE_API_KEY="your-key"
go run .
```

The shared `internal/adkhelper.Run` uses ADK Go v2.2.0, Gemini, and `gemini-flash-latest`; set `ADK_MODEL` to override the model.

Sample prompt:

```text
Analyze these anonymized accounts, explain each risk, and list missing evidence. Do not approve credit.
```

## What exists now

- `main.go (exists)` sends account text to one focused Gemini ADK agent. It has no ratio calculator, evidence provenance, policy version, or review record. This is intentionally text-only: it does not access credit files or approve a facility.

## Missing elements

- **Contract:** Define `CreditFile{periods, liabilities, income, evidence[]}` -> `CreditReview{ratios, risks, gaps, questions, version}`.
- **ADK layer:** Add read-only evidence retrieval and a schema-constrained explanation agent; keep approval out of the tool set.
- **Domain boundary:** Add financial import, ratio/calculation, policy, reviewer, and decision-record adapters.
- **Fixtures and safety:** Test incomplete accounts, unusual ratios, restatements, protected data, and mandatory human review.

## Target structure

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

## Implementation order

1. Define periods, ratios, evidence, risk, gap, and policy-version types.
2. Implement pure ratio calculations and missing-data rules.
3. Add evidence retrieval and structured narrative only.
4. Test unusual ratios, restatements, incomplete files, and policy changes.
5. Send a review packet to a qualified human; do not automate approval.

## Done when

- [ ] Every risk has a ratio/evidence reference or is marked unknown.
- [ ] Missing evidence blocks a definitive conclusion.
- [ ] Calculations are deterministic and tested.
- [ ] Only an authorized reviewer can make the credit decision.

## Next improvement

Implement the ratio calculator and a three-period anonymized fixture.
