# Credit review packet: CF-EXPORT-01

> Human review required. This packet is evidence for a qualified reviewer, not a credit decision.

## Overview

| Field | Value |
| --- | --- |
| File | CF-EXPORT-01 |
| Subject | SUBJ-EXPORT-A |
| Currency | USD |
| As of | 2024-06-30 |
| Review version | credit-review-v1 |
| Policy version | credit-policy-v1 |
| Schema version | credit-file-v1 |
| Review hash | aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa |
| Evidence status | incomplete |
| Human review required | true |

## Conclusion

Evidence is incomplete: 1 blocking gap(s) prevent a definitive conclusion. This tool makes no credit decision.

Blocking gaps: G1

## Ratios

| ID | Name | Period | Status | Value | Unit | Unusual | Reason |
| --- | --- | --- | --- | --- | --- | --- | --- |
| current_ratio@FY2023 | Current ratio | FY2023 | computed | 1.3500 | x | false |  |
| dscr@FY2023 | Debt service coverage ratio | FY2023 | unknown | unknown | x | false | missing_input |

## Risks

| ID | Severity | Code | Period | Ratios | Evidence | Unknown | Summary |
| --- | --- | --- | --- | --- | --- | --- | --- |
| R1 | watch | weak_liquidity | FY2023 | current_ratio@FY2023 | EV-2023 | false | Current ratio 1.3500 is below the watch threshold 1.5000 under credit-policy-v1. |

## Gaps

| ID | Code | Period | Field | Blocking | Description |
| --- | --- | --- | --- | --- | --- |
| G1 | missing_input | FY2023 | debtServiceDue | true | Missing debtServiceDue for FY2023. |

## Questions for the applicant

- Q1 (G1): Provide debt service due for FY2023.

## Warnings

- `unaudited_statement` [FY2023]: Statement FY2023 is management-prepared.

## Restatements

- FY2022: revision 1 replaced by 2 (material: true, explained: true)
  - revenue: 1000 -> 900 (-10.00%)

## Narrative

Liquidity sits on watch and debt service due is missing.

### Ratio notes

- current_ratio@FY2023: Current ratio is 1.35x.

### Risk notes

- R1: Short-term buffer is modest.

### Gap notes

- G1: Debt service schedule is required.

### Uncertainty

Missing FY2023 debt service prevents full coverage assessment.

### Proposed follow-up questions

- Share the FY2023 amortization schedule.

## Decision

No decision recorded. Only an authorized human reviewer can make the credit decision.
