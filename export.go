package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Notice texts shown on every rendering so no reader mistakes the packet for a decision.
const (
	NoticePending  = "Human review required. This packet is evidence for a qualified reviewer, not a credit decision."
	NoticeDecided  = "A decision was recorded by an authorized human reviewer. This tool made no credit decision."
	noNarrativeMsg = "No narrative was attached. Every figure above was computed by deterministic Go code."
)

// ReviewPacket is what a qualified human receives: the deterministic review,
// an optional validated narrative, and (only after a human acts) the decision.
type ReviewPacket struct {
	Review     CreditReview    `json:"review"`
	Narrative  *Narrative      `json:"narrative,omitempty"`
	Decision   *DecisionRecord `json:"decision,omitempty"`
	ReviewHash string          `json:"reviewHash"`
	Notice     string          `json:"notice"`
}

// NewReviewPacket assembles a packet and picks the matching notice.
func NewReviewPacket(rep Report, reviewHash string, decision *DecisionRecord) ReviewPacket {
	notice := NoticePending
	if decision != nil {
		notice = NoticeDecided
	}
	return ReviewPacket{
		Review:     rep.Review.Normalized(),
		Narrative:  rep.Narrative,
		Decision:   decision,
		ReviewHash: reviewHash,
		Notice:     notice,
	}
}

// RenderJSON renders one packet or a list of packets as indented JSON with a
// trailing newline. One packet renders as an object, several as an array.
func RenderJSON(packets []ReviewPacket) ([]byte, error) {
	var v any = packets
	if len(packets) == 1 {
		v = packets[0]
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// RenderMarkdown renders one packet as a deterministic Markdown document.
func RenderMarkdown(p ReviewPacket) string {
	r := p.Review
	var b strings.Builder
	fmt.Fprintf(&b, "# Credit review packet: %s\n\n", mdCell(r.FileID))
	fmt.Fprintf(&b, "> %s\n\n", p.Notice)

	b.WriteString("## Overview\n\n| Field | Value |\n| --- | --- |\n")
	row := func(k, v string) { fmt.Fprintf(&b, "| %s | %s |\n", k, mdCell(v)) }
	row("File", r.FileID)
	row("Subject", r.SubjectRef)
	row("Currency", r.Currency)
	row("As of", r.AsOf)
	row("Review version", r.Version)
	row("Policy version", r.PolicyVersion)
	row("Schema version", r.SchemaVersion)
	row("Review hash", p.ReviewHash)
	row("Evidence status", string(r.Conclusion.Status))
	row("Human review required", strconv.FormatBool(r.ReviewRequired))
	b.WriteString("\n## Conclusion\n\n")
	fmt.Fprintf(&b, "%s\n\n", r.Conclusion.Statement)
	if len(r.Conclusion.BlockingGapIDs) > 0 {
		fmt.Fprintf(&b, "Blocking gaps: %s\n\n", strings.Join(r.Conclusion.BlockingGapIDs, ", "))
	}

	b.WriteString("## Ratios\n\n")
	if len(r.Ratios) == 0 {
		b.WriteString("None.\n\n")
	} else {
		b.WriteString("| ID | Name | Period | Status | Value | Unit | Unusual | Reason |\n| --- | --- | --- | --- | --- | --- | --- | --- |\n")
		for _, x := range r.Ratios {
			val := "unknown"
			if x.Value != nil {
				val = strconv.FormatFloat(*x.Value, 'f', 4, 64)
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %t | %s |\n",
				mdCell(x.ID), mdCell(x.Name), mdCell(x.Period), x.Status, val, mdCell(x.Unit), x.Unusual, mdCell(x.UnknownReason))
		}
		b.WriteString("\n")
	}

	b.WriteString("## Risks\n\n")
	if len(r.Risks) == 0 {
		b.WriteString("None.\n\n")
	} else {
		b.WriteString("| ID | Severity | Code | Period | Ratios | Evidence | Unknown | Summary |\n| --- | --- | --- | --- | --- | --- | --- | --- |\n")
		for _, x := range r.Risks {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %t | %s |\n",
				mdCell(x.ID), x.Severity, mdCell(x.Code), mdCell(x.Period),
				mdCell(strings.Join(x.RatioIDs, ", ")), mdCell(strings.Join(x.EvidenceIDs, ", ")), x.Unknown, mdCell(x.Summary))
		}
		b.WriteString("\n")
	}

	b.WriteString("## Gaps\n\n")
	if len(r.Gaps) == 0 {
		b.WriteString("None.\n\n")
	} else {
		b.WriteString("| ID | Code | Period | Field | Blocking | Description |\n| --- | --- | --- | --- | --- | --- |\n")
		for _, x := range r.Gaps {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %t | %s |\n",
				mdCell(x.ID), mdCell(x.Code), mdCell(x.Period), mdCell(x.Field), x.Blocking, mdCell(x.Description))
		}
		b.WriteString("\n")
	}

	b.WriteString("## Questions for the applicant\n\n")
	if len(r.Questions) == 0 {
		b.WriteString("None.\n\n")
	} else {
		for _, q := range r.Questions {
			ref := q.GapID
			if ref == "" {
				ref = q.RiskID
			}
			if ref != "" {
				ref = " (" + ref + ")"
			}
			fmt.Fprintf(&b, "- %s%s: %s\n", q.ID, ref, strings.TrimSpace(q.Text))
		}
		b.WriteString("\n")
	}

	b.WriteString("## Warnings\n\n")
	if len(r.Warnings) == 0 {
		b.WriteString("None.\n\n")
	} else {
		for _, w := range r.Warnings {
			scope := ""
			if w.Period != "" {
				scope = " [" + w.Period + "]"
			}
			fmt.Fprintf(&b, "- `%s`%s: %s\n", w.Code, scope, w.Message)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Restatements\n\n")
	if len(r.Restatements) == 0 {
		b.WriteString("None.\n\n")
	} else {
		for _, x := range r.Restatements {
			fmt.Fprintf(&b, "- %s: revision %d replaced by %d (material: %t, explained: %t)\n",
				x.Period, x.FromRevision, x.ToRevision, x.Material, x.Explained)
			for _, c := range x.Changes {
				fmt.Fprintf(&b, "  - %s: %s -> %s (%+.2f%%)\n", c.Field,
					strconv.FormatFloat(c.Old, 'f', -1, 64), strconv.FormatFloat(c.New, 'f', -1, 64), c.DeltaPct*100)
			}
		}
		b.WriteString("\n")
	}

	b.WriteString("## Narrative\n\n")
	if p.Narrative == nil {
		fmt.Fprintf(&b, "%s\n\n", noNarrativeMsg)
	} else {
		n := p.Narrative.Normalized()
		fmt.Fprintf(&b, "%s\n\n", strings.TrimSpace(n.Summary))
		writeNotes := func(title string, notes []Note) {
			if len(notes) == 0 {
				return
			}
			fmt.Fprintf(&b, "### %s\n\n", title)
			for _, x := range notes {
				fmt.Fprintf(&b, "- %s: %s\n", x.ID, strings.TrimSpace(x.Text))
			}
			b.WriteString("\n")
		}
		writeNotes("Ratio notes", n.RatioNotes)
		writeNotes("Risk notes", n.RiskNotes)
		writeNotes("Gap notes", n.GapNotes)
		fmt.Fprintf(&b, "### Uncertainty\n\n%s\n\n", strings.TrimSpace(n.Uncertainty))
		if len(n.ProposedQuestions) > 0 {
			b.WriteString("### Proposed follow-up questions\n\n")
			for _, q := range n.ProposedQuestions {
				fmt.Fprintf(&b, "- %s\n", strings.TrimSpace(q))
			}
			b.WriteString("\n")
		}
	}

	b.WriteString("## Decision\n\n")
	if p.Decision == nil {
		b.WriteString("No decision recorded. Only an authorized human reviewer can make the credit decision.\n")
	} else {
		d := p.Decision
		fmt.Fprintf(&b, "- Outcome: %s\n- Reviewer: %s (%s)\n- Reason: %s\n- Decided at: %s\n- Bound to review hash: %s\n",
			d.Outcome, d.ReviewerID, d.Authority, strings.TrimSpace(d.Reason), d.DecidedAt, d.ReviewHash)
	}
	return b.String()
}

// RenderMarkdownAll renders several packets separated by a horizontal rule.
func RenderMarkdownAll(packets []ReviewPacket) string {
	parts := make([]string, len(packets))
	for i, p := range packets {
		parts[i] = RenderMarkdown(p)
	}
	return strings.Join(parts, "\n---\n\n")
}

func mdCell(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.ReplaceAll(s, "|", `\|`)
}
