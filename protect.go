package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// ProtectedFinding identifies the field path and category of protected data
// detected in a credit file. It never stores the matched value.
type ProtectedFinding struct {
	Path string
	Kind string
}

// ProtectedDataError reports one or more protected-data findings without ever
// echoing any matched value.
type ProtectedDataError struct {
	Findings []ProtectedFinding
}

// Error formats all findings deterministically without revealing matched text.
func (e *ProtectedDataError) Error() string {
	if e == nil || len(e.Findings) == 0 {
		return "protected data detected - remove or anonymize it before import"
	}
	sorted := make([]ProtectedFinding, len(e.Findings))
	copy(sorted, e.Findings)
	impSortFindings(sorted)

	parts := make([]string, len(sorted))
	for i, f := range sorted {
		parts[i] = f.Path + ": " + f.Kind
	}
	return fmt.Sprintf(
		"protected data detected (%d finding(s)): %s - remove or anonymize it before import",
		len(sorted),
		strings.Join(parts, "; "),
	)
}

var (
	impPseudonymRe  = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{2,31}$`)
	impEmailRe      = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	impSSNRe        = regexp.MustCompile(`\d{3}-\d{2}-\d{4}`)
	impCardRe       = regexp.MustCompile(`\d(?:[ -]?\d){12,18}`)
	impIBANRe       = regexp.MustCompile(`[A-Z]{2}\d{2}(?:[ ]?[A-Z0-9]){11,30}`)
	impNationalIDRe = regexp.MustCompile(`\d{9,12}`)
	impPhoneRe      = regexp.MustCompile(`\+?[\d(][\d().\- ]{7,}[\d)]`)
	impISODateRe    = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
)

// ScanProtectedData inspects every free-text field in f for protected data and
// checks that subjectRef is a pseudonym. Structured hashes, dates, amounts, and
// short-group document IDs are not flagged. Findings are returned sorted by
// Path then Kind.
func ScanProtectedData(f CreditFile) []ProtectedFinding {
	seen := make(map[ProtectedFinding]struct{})
	var findings []ProtectedFinding
	add := func(path, kind string) {
		item := ProtectedFinding{Path: path, Kind: kind}
		if _, exists := seen[item]; exists {
			return
		}
		seen[item] = struct{}{}
		findings = append(findings, item)
	}

	if !impPseudonymRe.MatchString(f.SubjectRef) {
		add("subjectRef", "subject_not_pseudonymous")
	}

	impScanField("fileId", f.FileID, add)
	impScanField("subjectRef", f.SubjectRef, add)

	for i, e := range f.Evidence {
		impScanField(fmt.Sprintf("evidence[%d].kind", i), e.Kind, add)
		impScanField(fmt.Sprintf("evidence[%d].description", i), e.Description, add)
		impScanField(fmt.Sprintf("evidence[%d].source", i), e.Source, add)
	}
	for i, l := range f.Liabilities {
		impScanField(fmt.Sprintf("liabilities[%d].kind", i), l.Kind, add)
		impScanField(fmt.Sprintf("liabilities[%d].lender", i), l.Lender, add)
	}
	for i, it := range f.Income {
		impScanField(fmt.Sprintf("income[%d].description", i), it.Description, add)
	}
	for i, s := range f.Periods {
		impScanField(fmt.Sprintf("periods[%d].restatementNote", i), s.RestatementNote, add)
	}

	impSortFindings(findings)
	return findings
}

func impScanField(path, text string, add func(path, kind string)) {
	if text == "" {
		return
	}
	if impEmailRe.MatchString(text) {
		add(path, "email")
	}

	masked := []byte(text)

	for _, span := range impBoundedMatches(text, impIBANRe) {
		if impValidIBANShape(text[span[0]:span[1]]) {
			add(path, "iban")
			impBlankSpan(masked, span[0], span[1])
		}
	}

	afterIBAN := string(masked)
	for _, span := range impBoundedMatches(afterIBAN, impSSNRe) {
		add(path, "ssn")
		impBlankSpan(masked, span[0], span[1])
	}

	afterSSN := string(masked)
	for _, span := range impBoundedMatches(afterSSN, impCardRe) {
		if impIsValidCard(afterSSN[span[0]:span[1]]) {
			add(path, "card")
			impBlankSpan(masked, span[0], span[1])
		}
	}

	remaining := string(masked)
	if len(impBoundedMatches(remaining, impNationalIDRe)) > 0 {
		add(path, "national_id")
	}
	for _, span := range impBoundedMatches(remaining, impPhoneRe) {
		if impIsPhoneCandidate(remaining[span[0]:span[1]]) {
			add(path, "phone")
			break
		}
	}
}

func impBoundedMatches(s string, re *regexp.Regexp) [][2]int {
	var out [][2]int
	offset := 0
	for offset < len(s) {
		loc := re.FindStringIndex(s[offset:])
		if loc == nil {
			break
		}
		start := offset + loc[0]
		end := offset + loc[1]
		leftOK := start == 0 || !impIsAlnum(s[start-1])
		rightOK := end == len(s) || !impIsAlnum(s[end])
		if leftOK && rightOK {
			out = append(out, [2]int{start, end})
			offset = end
			continue
		}
		offset = start + 1
	}
	return out
}

func impIsAlnum(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func impBlankSpan(buf []byte, start, end int) {
	for i := start; i < end; i++ {
		buf[i] = ' '
	}
}

func impValidIBANShape(s string) bool {
	if !strings.ContainsRune(s, ' ') {
		return len(s) >= 15 && len(s) <= 34
	}
	groups := strings.Split(s, " ")
	total := 0
	for i, g := range groups {
		if i < len(groups)-1 {
			if len(g) != 4 {
				return false
			}
		} else if len(g) < 1 || len(g) > 4 {
			return false
		}
		total += len(g)
	}
	return total >= 15 && total <= 34
}

func impIsValidCard(s string) bool {
	digits := make([]byte, 0, 19)
	nonZero := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			if c != '0' {
				nonZero = true
			}
			digits = append(digits, c-'0')
		}
	}
	if !nonZero || len(digits) < 13 || len(digits) > 19 {
		return false
	}
	return impLuhnValid(digits)
}

func impLuhnValid(digits []byte) bool {
	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i])
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

func impIsPhoneCandidate(s string) bool {
	cleaned := impISODateRe.ReplaceAllString(s, "")
	digits := 0
	for i := 0; i < len(cleaned); i++ {
		if cleaned[i] >= '0' && cleaned[i] <= '9' {
			digits++
		}
	}
	return digits >= 10
}

func impSortFindings(findings []ProtectedFinding) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Path != findings[j].Path {
			return findings[i].Path < findings[j].Path
		}
		return findings[i].Kind < findings[j].Kind
	})
}
