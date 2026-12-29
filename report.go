package main

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Sentinel errors returned by Merge and narrative parsing so the CLI can
// distinguish review contract failures from narrative safety rejections.
var (
	ErrReviewInvalid    = errors.New("review invalid")
	ErrNarrativeInvalid = errors.New("narrative invalid")
	ErrDecisionLanguage = errors.New("decision language detected")
	ErrUnverifiedNumber = errors.New("unverified_number")
)

var (
	narDecisionPatterns = []*regexp.Regexp{
		regexp.MustCompile(`\bapprov(?:e|es|ed|ing)\s+(?:the\s+|this\s+|a\s+|that\s+)?(?:loan|credit|facility|application|request|borrower|applicant)\b`),
		regexp.MustCompile(`\bapproval\s+is\s+recommended\b`),
		regexp.MustCompile(`\brecommend(?:s|ed|ing)?\s+(?:to\s+)?approv(?:e|ing|al)\b`),
		regexp.MustCompile(`\brecommend(?:s|ed|ing)?\s+(?:to\s+)?(?:deny|denying|denial|grant|granting|decline|declining|reject|rejecting)\b`),
		regexp.MustCompile(`\b(?:credit|loan|facility|application)\s+(?:should|must|will|can)\s+be\s+(?:approved|denied|granted|declined|rejected)\b`),
		regexp.MustCompile(`\b(?:should|must)\s+be\s+(?:approved|denied|granted|declined|rejected)\b`),
		regexp.MustCompile(`\b(?:credit|loan|facility|application)\s+(?:is|was)\s+(?:approved|denied|granted|declined|rejected)\b`),
		regexp.MustCompile(`\bgrant(?:s|ed|ing)?\s+(?:the\s+|this\s+|a\s+)?(?:loan|credit|facility|line)\b`),
		regexp.MustCompile(`\bdecline(?:s|d|ing)?\s+(?:the\s+|this\s+|a\s+)?(?:loan|credit|facility|application|request)\b`),
		regexp.MustCompile(`\b(?:deny|denies|denied|denying)\s+(?:the\s+|this\s+|a\s+)?(?:loan|credit|facility|application|request)\b`),
		regexp.MustCompile(`\breject(?:s|ed|ing)?\s+(?:the\s+|this\s+|a\s+)?(?:loan|credit|facility|application|request)\b`),
		regexp.MustCompile(`\bextend(?:s|ed|ing)?\s+(?:the\s+|this\s+|a\s+)?credit\b`),
		regexp.MustCompile(`\bcredit-?worthy\b`),
		regexp.MustCompile(`\bsafe\s+to\s+lend\b`),
	}
	narClauseBreak = regexp.MustCompile(`[.;:!?\n]|,\s+(?:but|however|yet|so|therefore)\s+`)
	narNegation    = regexp.MustCompile(`\b(?:not|no|never|neither|nor|cannot|can't|won't|wouldn't|shouldn't|mustn't|don't|doesn't|didn't|without|unable\s+to|refuses?\s+to|refrains?\s+from|forbidden\s+to|prohibited\s+from)\b`)
	narNumberToken = regexp.MustCompile(`[+-]?\d+(?:,\d{3})*(?:\.\d+)?%?`)
)

type narTextEntry struct {
	label string
	text  string
}

// Merge validates review and narrative and returns a combined Report. On any
// failure it returns a zero Report so partial or unverified prose is never
// exposed.
func Merge(review CreditReview, n Narrative) (Report, error) {
	if err := ValidateReview(review); err != nil {
		return Report{}, fmt.Errorf("%w: %w", ErrReviewInvalid, err)
	}
	r := review.Normalized()
	norm := n.Normalized()

	if strings.TrimSpace(norm.Summary) == "" {
		return Report{}, fmt.Errorf("%w: summary must not be blank", ErrNarrativeInvalid)
	}
	if strings.TrimSpace(norm.Uncertainty) == "" {
		return Report{}, fmt.Errorf("%w: uncertainty must not be blank", ErrNarrativeInvalid)
	}

	ratioIDs := narIDSet(len(r.Ratios), func(i int) string { return r.Ratios[i].ID })
	riskIDs := narIDSet(len(r.Risks), func(i int) string { return r.Risks[i].ID })
	gapIDs := narIDSet(len(r.Gaps), func(i int) string { return r.Gaps[i].ID })

	if err := narValidateNotes("ratioNotes", norm.RatioNotes, ratioIDs, false); err != nil {
		return Report{}, err
	}
	if err := narValidateNotes("riskNotes", norm.RiskNotes, riskIDs, true); err != nil {
		return Report{}, err
	}
	if err := narValidateNotes("gapNotes", norm.GapNotes, gapIDs, true); err != nil {
		return Report{}, err
	}

	entries := narCollectTexts(norm)
	for _, entry := range entries {
		if phrase, bad := narFindDecisionLanguage(entry.text); bad {
			return Report{}, fmt.Errorf("%w: %s contains %q", ErrDecisionLanguage, entry.label, phrase)
		}
	}

	allowedValues, allowedPercents := narAllowedFigures(r)
	for _, entry := range entries {
		if fig, bad := narFindUnverifiedFigure(entry.text, allowedValues, allowedPercents); bad {
			return Report{}, fmt.Errorf("%w: %s cites figure %q not present in review", ErrUnverifiedNumber, entry.label, fig)
		}
	}

	return Report{
		Review:    r,
		Narrative: &norm,
	}, nil
}

func narIDSet(n int, id func(int) string) map[string]bool {
	out := make(map[string]bool, n)
	for i := 0; i < n; i++ {
		out[id(i)] = true
	}
	return out
}

func narValidateNotes(label string, notes []Note, known map[string]bool, requireAll bool) error {
	seen := make(map[string]bool, len(notes))
	for i, note := range notes {
		id := strings.TrimSpace(note.ID)
		if id == "" {
			return fmt.Errorf("%w: %s[%d] has blank id", ErrNarrativeInvalid, label, i)
		}
		if !known[id] {
			return fmt.Errorf("%w: %s references unknown id %q", ErrNarrativeInvalid, label, id)
		}
		if seen[id] {
			return fmt.Errorf("%w: %s explains id %q more than once", ErrNarrativeInvalid, label, id)
		}
		if strings.TrimSpace(note.Text) == "" {
			return fmt.Errorf("%w: %s[%s] text must not be blank", ErrNarrativeInvalid, label, id)
		}
		seen[id] = true
	}

	if requireAll {
		var missing []string
		for id := range known {
			if !seen[id] {
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			return fmt.Errorf("%w: %s missing explanations for: %s", ErrNarrativeInvalid, label, strings.Join(missing, ", "))
		}
	}
	return nil
}

func narCollectTexts(n Narrative) []narTextEntry {
	entries := make([]narTextEntry, 0, 2+len(n.RatioNotes)+len(n.RiskNotes)+len(n.GapNotes)+len(n.ProposedQuestions))
	entries = append(entries, narTextEntry{label: "summary", text: n.Summary})
	for _, note := range n.RatioNotes {
		entries = append(entries, narTextEntry{label: fmt.Sprintf("ratioNotes[%s]", note.ID), text: note.Text})
	}
	for _, note := range n.RiskNotes {
		entries = append(entries, narTextEntry{label: fmt.Sprintf("riskNotes[%s]", note.ID), text: note.Text})
	}
	for _, note := range n.GapNotes {
		entries = append(entries, narTextEntry{label: fmt.Sprintf("gapNotes[%s]", note.ID), text: note.Text})
	}
	entries = append(entries, narTextEntry{label: "uncertainty", text: n.Uncertainty})
	for i, q := range n.ProposedQuestions {
		entries = append(entries, narTextEntry{label: fmt.Sprintf("proposedQuestions[%d]", i), text: q})
	}
	return entries
}

func narFindDecisionLanguage(text string) (string, bool) {
	lower := strings.ToLower(text)
	clauses := narClauseBreak.Split(lower, -1)
	for _, clause := range clauses {
		for _, re := range narDecisionPatterns {
			locs := re.FindAllStringIndex(clause, -1)
			for _, loc := range locs {
				prefix := clause[:loc[0]]
				if !narNegation.MatchString(prefix) {
					return strings.TrimSpace(clause[loc[0]:loc[1]]), true
				}
			}
		}
	}
	return "", false
}

func narKey2(v float64) string {
	r := math.Round(v*100) / 100
	if r == 0 {
		r = 0
	}
	return fmt.Sprintf("%.2f", r)
}

func narAllowedFigures(r CreditReview) (values, percents map[string]bool) {
	values = map[string]bool{}
	percents = map[string]bool{}

	addValue := func(v float64) {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return
		}
		values[narKey2(v)] = true
		percents[narKey2(v*100)] = true
	}
	addText := func(s string) {
		for _, tok := range narNumberToken.FindAllString(s, -1) {
			isPct := strings.HasSuffix(tok, "%")
			clean := strings.ReplaceAll(strings.TrimSuffix(tok, "%"), ",", "")
			v, err := strconv.ParseFloat(clean, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			if isPct {
				percents[narKey2(v)] = true
				values[narKey2(v/100)] = true
			} else {
				addValue(v)
			}
		}
	}

	for _, ratio := range r.Ratios {
		if ratio.Value != nil {
			addValue(*ratio.Value)
		}
		for _, in := range ratio.Inputs {
			addValue(in.Value)
		}
	}
	for _, risk := range r.Risks {
		addText(risk.Summary)
	}
	for _, gap := range r.Gaps {
		addText(gap.Description)
	}
	addText(r.Conclusion.Statement)
	return values, percents
}

func narFindUnverifiedFigure(text string, values, percents map[string]bool) (string, bool) {
	locs := narNumberToken.FindAllStringIndex(text, -1)
	for _, loc := range locs {
		tok := text[loc[0]:loc[1]]
		isPct := strings.HasSuffix(tok, "%")
		hasDot := strings.Contains(tok, ".")
		if !isPct && !hasDot {
			continue
		}
		// Skip dotted segments that belong to multi-dot version tokens (e.g. 1.2.3).
		if loc[0] > 0 && text[loc[0]-1] == '.' {
			continue
		}
		if loc[1] < len(text) && text[loc[1]] == '.' && loc[1]+1 < len(text) && text[loc[1]+1] >= '0' && text[loc[1]+1] <= '9' {
			continue
		}
		clean := strings.ReplaceAll(strings.TrimSuffix(tok, "%"), ",", "")
		v, err := strconv.ParseFloat(clean, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return tok, true
		}
		key := narKey2(v)
		if isPct {
			if !percents[key] {
				return tok, true
			}
		} else {
			if !values[key] {
				return tok, true
			}
		}
	}
	return "", false
}
