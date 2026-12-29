package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// govTestClock returns a deterministic clock that advances one second per
// call, starting at start.
func govTestClock(start time.Time) func() time.Time {
	var mu sync.Mutex
	next := start
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		t := next
		next = next.Add(time.Second)
		return t
	}
}

var govTestStart = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func govTestSum(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// govTestBuildLog appends three entries and returns the log plus its JSONL
// lines (without trailing newline).
func govTestBuildLog(t *testing.T) (*AuditLog, []string) {
	t.Helper()
	l := NewAuditLog(govTestClock(govTestStart))
	steps := []struct {
		action AuditAction
		data   any
	}{
		{AuditReviewComputed, map[string]any{"step": 1}},
		{AuditNarrativeAttached, map[string]any{"step": 2}},
		{AuditDecisionRecorded, map[string]any{"step": 3}},
	}
	for _, s := range steps {
		if _, err := l.Append(s.action, "FILE-1", "reviewhash", s.data); err != nil {
			t.Fatalf("Append(%s): %v", s.action, err)
		}
	}
	raw, err := l.JSONL()
	if err != nil {
		t.Fatalf("JSONL: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 lines, got %d", len(lines))
	}
	return l, lines
}

func govTestJoin(lines ...string) string {
	return strings.Join(lines, "\n") + "\n"
}

func govTestLoad(s string) (*AuditLog, error) {
	return LoadAuditLog(strings.NewReader(s), govTestClock(govTestStart.Add(time.Hour)))
}

func govTestReplaceOnce(t *testing.T, line, old, repl string) string {
	t.Helper()
	if !strings.Contains(line, old) {
		t.Fatalf("fixture line %q does not contain %q", line, old)
	}
	return strings.Replace(line, old, repl, 1)
}

func TestAuditFirstEntryShape(t *testing.T) {
	// A non-UTC clock proves timestamps are normalized to UTC.
	zone := time.FixedZone("UTC+2", 2*60*60)
	l := NewAuditLog(func() time.Time { return time.Date(2026, 1, 2, 5, 4, 5, 0, zone) })

	e, err := l.Append(AuditReviewComputed, "FILE-1", "abc", map[string]string{"k": "v"})
	if err != nil {
		t.Fatalf("Append: %v", err)
	}
	zeros := strings.Repeat("0", 64)
	if e.Seq != 1 || e.At != "2026-01-02T03:04:05Z" || e.Action != AuditReviewComputed ||
		e.FileID != "FILE-1" || e.ReviewHash != "abc" || string(e.Data) != `{"k":"v"}` || e.PrevHash != zeros {
		t.Fatalf("unexpected first entry: %+v", e)
	}

	// Hand-written canonical bytes: the entry in struct field order with an
	// empty hash. The expected digest is computed independently here.
	canonical := `{"seq":1,"at":"2026-01-02T03:04:05Z","action":"review_computed","fileId":"FILE-1",` +
		`"reviewHash":"abc","data":{"k":"v"},"prevHash":"` + zeros + `","hash":""}`
	if want := govTestSum([]byte(canonical)); e.Hash != want {
		t.Fatalf("hash = %s, want sha256(canonical) = %s", e.Hash, want)
	}

	second, err := l.Append(AuditNarrativeAttached, "FILE-1", "abc", nil)
	if err != nil {
		t.Fatalf("Append second: %v", err)
	}
	if second.Seq != 2 || second.PrevHash != e.Hash || string(second.Data) != "null" {
		t.Fatalf("unexpected second entry: %+v", second)
	}
	canonical2 := `{"seq":2,"at":"2026-01-02T03:04:05Z","action":"narrative_attached","fileId":"FILE-1",` +
		`"reviewHash":"abc","data":null,"prevHash":"` + e.Hash + `","hash":""}`
	if want := govTestSum([]byte(canonical2)); second.Hash != want {
		t.Fatalf("second hash = %s, want %s", second.Hash, want)
	}
}

func TestAuditAppendRejects(t *testing.T) {
	tests := []struct {
		name   string
		clock  func() time.Time
		action AuditAction
		data   any
		want   string
	}{
		{"unknown action", govTestClock(govTestStart), AuditAction("approve_automatically"), nil, "unknown audit action"},
		{"empty action", govTestClock(govTestStart), AuditAction(""), nil, "unknown audit action"},
		{"unmarshalable data", govTestClock(govTestStart), AuditReviewComputed, make(chan int), "marshal"},
		{"no clock", nil, AuditReviewComputed, nil, "clock"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			l := NewAuditLog(tc.clock)
			if _, err := l.Append(tc.action, "F", "h", tc.data); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want containing %q", err, tc.want)
			}
			if n := len(l.Entries()); n != 0 {
				t.Fatalf("a rejected append left %d entries", n)
			}
		})
	}
}

func TestAuditActionsAccepted(t *testing.T) {
	l := NewAuditLog(govTestClock(govTestStart))
	for _, a := range []AuditAction{AuditReviewComputed, AuditNarrativeAttached, AuditDecisionRecorded, AuditDecisionRefused} {
		if _, err := l.Append(a, "F", "h", struct{}{}); err != nil {
			t.Errorf("Append(%q): %v", a, err)
		}
	}
	if got := AuditDecisionRefused; got != "decision_refused" {
		t.Errorf("AuditDecisionRefused = %q", got)
	}
}

func TestAuditEntriesReturnsCopy(t *testing.T) {
	l, _ := govTestBuildLog(t)
	got := l.Entries()
	got[0].FileID = "TAMPERED"
	got[0].Data[0] = 'X'
	again := l.Entries()
	if again[0].FileID != "FILE-1" || again[0].Data[0] != '{' {
		t.Fatalf("Entries leaked internal state: %+v", again[0])
	}
}

func TestAuditJSONL(t *testing.T) {
	t.Run("empty log", func(t *testing.T) {
		raw, err := NewAuditLog(govTestClock(govTestStart)).JSONL()
		if err != nil || len(raw) != 0 {
			t.Fatalf("JSONL() = %q, %v; want empty", raw, err)
		}
	})
	t.Run("one compact object per line", func(t *testing.T) {
		l, lines := govTestBuildLog(t)
		raw, _ := l.JSONL()
		if !bytes.HasSuffix(raw, []byte("\n")) || bytes.HasSuffix(raw, []byte("\n\n")) {
			t.Fatalf("JSONL must end with exactly one newline: %q", raw)
		}
		for i, line := range lines {
			var e AuditEntry
			if err := json.Unmarshal([]byte(line), &e); err != nil {
				t.Fatalf("line %d is not JSON: %v", i+1, err)
			}
			var compact bytes.Buffer
			if err := json.Compact(&compact, []byte(line)); err != nil || compact.String() != line {
				t.Fatalf("line %d is not compact: %q", i+1, line)
			}
			if e.Seq != i+1 {
				t.Fatalf("line %d has seq %d", i+1, e.Seq)
			}
		}
		if !strings.HasPrefix(lines[0], `{"seq":1,"at":"2026-01-02T03:04:05Z","action":"review_computed"`) {
			t.Fatalf("unexpected field order: %q", lines[0])
		}
	})
	t.Run("deterministic", func(t *testing.T) {
		a, _ := govTestBuildLog(t)
		b, _ := govTestBuildLog(t)
		ja, _ := a.JSONL()
		jb, _ := b.JSONL()
		if !bytes.Equal(ja, jb) {
			t.Fatal("same inputs and clock must produce identical JSONL")
		}
	})
}

func TestAuditRoundTripContinuesChain(t *testing.T) {
	orig, _ := govTestBuildLog(t)
	raw, _ := orig.JSONL()

	loaded, err := LoadAuditLog(bytes.NewReader(raw), govTestClock(govTestStart.Add(time.Hour)))
	if err != nil {
		t.Fatalf("LoadAuditLog: %v", err)
	}
	if got, want := loaded.Entries(), orig.Entries(); len(got) != len(want) {
		t.Fatalf("loaded %d entries, want %d", len(got), len(want))
	} else {
		for i := range got {
			if got[i].Hash != want[i].Hash || got[i].Seq != want[i].Seq {
				t.Fatalf("entry %d differs after load", i+1)
			}
		}
	}
	again, _ := loaded.JSONL()
	if !bytes.Equal(raw, again) {
		t.Fatal("load then JSONL must be byte-identical")
	}

	next, err := loaded.Append(AuditDecisionRefused, "FILE-1", "reviewhash", map[string]string{"why": "x"})
	if err != nil {
		t.Fatalf("Append after load: %v", err)
	}
	entries := orig.Entries()
	if next.Seq != 4 || next.PrevHash != entries[2].Hash || next.At != "2026-01-02T04:04:05Z" {
		t.Fatalf("chain not continued: %+v", next)
	}
	// The extended log must itself reload cleanly.
	full, _ := loaded.JSONL()
	if _, err := govTestLoad(string(full)); err != nil {
		t.Fatalf("extended log failed to reload: %v", err)
	}
}

func TestAuditLoadEmpty(t *testing.T) {
	l, err := govTestLoad("")
	if err != nil {
		t.Fatalf("empty input: %v", err)
	}
	if len(l.Entries()) != 0 {
		t.Fatal("empty input must give an empty log")
	}
	e, err := l.Append(AuditReviewComputed, "F", "h", nil)
	if err != nil || e.Seq != 1 || e.PrevHash != strings.Repeat("0", 64) {
		t.Fatalf("first append after empty load: %+v, %v", e, err)
	}
}

func TestAuditLoadAcceptsMissingTrailingNewline(t *testing.T) {
	_, lines := govTestBuildLog(t)
	l, err := govTestLoad(strings.Join(lines, "\n"))
	if err != nil || len(l.Entries()) != 3 {
		t.Fatalf("load without trailing newline: %v", err)
	}
}

func TestAuditTamperDetection(t *testing.T) {
	_, lines := govTestBuildLog(t)
	zeros := strings.Repeat("0", 64)

	tests := []struct {
		name string
		text func(t *testing.T) string
		want string
	}{
		{"edit data", func(t *testing.T) string {
			return govTestJoin(lines[0], govTestReplaceOnce(t, lines[1], `"step":2`, `"step":9`), lines[2])
		}, "entry 2: hash mismatch"},
		{"edit file id", func(t *testing.T) string {
			return govTestJoin(govTestReplaceOnce(t, lines[0], `"fileId":"FILE-1"`, `"fileId":"FILE-2"`), lines[1], lines[2])
		}, "entry 1: hash mismatch"},
		{"edit timestamp", func(t *testing.T) string {
			return govTestJoin(lines[0], govTestReplaceOnce(t, lines[1], "03:04:06Z", "03:04:07Z"), lines[2])
		}, "entry 2: hash mismatch"},
		{"edit last hash", func(t *testing.T) string {
			var e AuditEntry
			_ = json.Unmarshal([]byte(lines[2]), &e)
			return govTestJoin(lines[0], lines[1], govTestReplaceOnce(t, lines[2], e.Hash, zeros))
		}, "entry 3: hash mismatch"},
		{"delete middle", func(t *testing.T) string {
			return govTestJoin(lines[0], lines[2])
		}, "entry 2: seq 3"},
		{"delete first", func(t *testing.T) string {
			return govTestJoin(lines[1], lines[2])
		}, "entry 1: seq 2"},
		{"swap two", func(t *testing.T) string {
			return govTestJoin(lines[0], lines[2], lines[1])
		}, "entry 2: seq 3"},
		{"insert duplicate", func(t *testing.T) string {
			return govTestJoin(lines[0], lines[0], lines[1], lines[2])
		}, "entry 2: seq 1"},
		{"modify prevHash", func(t *testing.T) string {
			var e AuditEntry
			_ = json.Unmarshal([]byte(lines[1]), &e)
			return govTestJoin(lines[0], govTestReplaceOnce(t, lines[1], e.PrevHash, zeros), lines[2])
		}, "entry 2: prevHash"},
		{"wrong seq", func(t *testing.T) string {
			return govTestJoin(lines[0], govTestReplaceOnce(t, lines[1], `"seq":2`, `"seq":5`), lines[2])
		}, "entry 2: seq 5"},
		{"seq starts at zero", func(t *testing.T) string {
			return govTestJoin(govTestReplaceOnce(t, lines[0], `"seq":1`, `"seq":0`), lines[1], lines[2])
		}, "entry 1: seq 0"},
		{"unknown action", func(t *testing.T) string {
			return govTestJoin(lines[0], govTestReplaceOnce(t, lines[1], `"narrative_attached"`, `"auto_approved"`), lines[2])
		}, "entry 2: unknown audit action"},
		{"forged entry with recomputed hash breaks the successor", func(t *testing.T) string {
			var e AuditEntry
			_ = json.Unmarshal([]byte(lines[1]), &e)
			e.Data = json.RawMessage(`{"step":9}`)
			e.Hash = ""
			canonical, _ := json.Marshal(e)
			e.Hash = govTestSum(canonical)
			forged, _ := json.Marshal(e)
			return govTestJoin(lines[0], string(forged), lines[2])
		}, "entry 3: prevHash"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := govTestLoad(tc.text(t))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestAuditStrictDecoding(t *testing.T) {
	_, lines := govTestBuildLog(t)
	tests := []struct {
		name string
		text string
		want string
	}{
		{"unknown field", govTestJoin(govTestReplaceOnce(t, lines[0], `{"seq"`, `{"extra":1,"seq"`)), "unknown field"},
		{"not json", "not json\n", "line 1"},
		{"trailing garbage", govTestJoin(lines[0] + " {}"), "line 1"},
		{"blank line", govTestJoin(lines[0], "", lines[1]), "line 2: empty line"},
		{"missing data", govTestJoin(govTestReplaceOnce(t, lines[0], `"data":{"step":1},`, "")), "data is required"},
		{"bad timestamp", govTestJoin(govTestReplaceOnce(t, lines[0], `"2026-01-02T03:04:05Z"`, `"yesterday"`)), "entry 1: at"},
		{"wrong type", govTestJoin(govTestReplaceOnce(t, lines[0], `"seq":1`, `"seq":"1"`)), "line 1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := govTestLoad(tc.text)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestAuditSince(t *testing.T) {
	l, _ := govTestBuildLog(t)
	tests := []struct {
		n    int
		want []int
	}{
		{-5, []int{1, 2, 3}},
		{0, []int{1, 2, 3}},
		{1, []int{2, 3}},
		{2, []int{3}},
		{3, []int{}},
		{99, []int{}},
	}
	for _, tc := range tests {
		got := l.Since(tc.n)
		if len(got) != len(tc.want) {
			t.Fatalf("Since(%d) = %d entries, want %d", tc.n, len(got), len(tc.want))
		}
		for i, e := range got {
			if e.Seq != tc.want[i] {
				t.Errorf("Since(%d)[%d].Seq = %d, want %d", tc.n, i, e.Seq, tc.want[i])
			}
		}
	}
	got := l.Since(0)
	got[0].Data[0] = 'X'
	if l.Entries()[0].Data[0] != '{' {
		t.Fatal("Since leaked internal state")
	}
}

func TestAuditAppendConcurrentKeepsChain(t *testing.T) {
	l := NewAuditLog(govTestClock(govTestStart))
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := l.Append(AuditReviewComputed, "F", "h", struct{}{}); err != nil {
				t.Errorf("Append: %v", err)
			}
		}()
	}
	wg.Wait()
	raw, _ := l.JSONL()
	loaded, err := govTestLoad(string(raw))
	if err != nil || len(loaded.Entries()) != 20 {
		t.Fatalf("concurrent log failed verification: %v", err)
	}
}

func TestHashReview(t *testing.T) {
	r := govTestReview(true)
	got, err := HashReview(r)
	if err != nil {
		t.Fatalf("HashReview: %v", err)
	}
	canonical, _ := json.Marshal(r.Normalized())
	if want := govTestSum(canonical); got != want {
		t.Fatalf("HashReview = %s, want %s", got, want)
	}

	t.Run("nil and empty slices hash the same", func(t *testing.T) {
		a, b := govTestReview(true), govTestReview(true)
		a.Warnings, b.Warnings = nil, []Warning{}
		a.Restatements, b.Restatements = nil, []Restatement{}
		ha, _ := HashReview(a)
		hb, _ := HashReview(b)
		if ha != hb {
			t.Fatal("normalization must make nil and empty collections equivalent")
		}
	})
	t.Run("any change alters the hash", func(t *testing.T) {
		a, b := govTestReview(true), govTestReview(true)
		b.PolicyVersion = "policy-v2"
		ha, _ := HashReview(a)
		hb, _ := HashReview(b)
		if ha == hb {
			t.Fatal("different reviews must hash differently")
		}
	})
}

func TestHashFile(t *testing.T) {
	f := CreditFile{
		SchemaVersion: SchemaVersion, FileID: "F-1", SubjectRef: "S-1", Currency: "USD",
		Periods: []Statement{{Period: "FY2024", Revenue: F(100)}},
	}
	got, err := HashFile(f)
	if err != nil {
		t.Fatalf("HashFile: %v", err)
	}
	canonical := `{"schemaVersion":"credit-file-v1","fileId":"F-1","subjectRef":"S-1","currency":"USD",` +
		`"periods":[{"period":"FY2024","endDate":"","months":0,"basis":"","revision":0,"evidenceIds":[],"revenue":100}],` +
		`"liabilities":[],"income":[],"evidence":[]}`
	if want := govTestSum([]byte(canonical)); got != want {
		t.Fatalf("HashFile = %s, want %s", got, want)
	}

	t.Run("does not mutate its input", func(t *testing.T) {
		if f.Periods[0].EvidenceIDs != nil || f.Liabilities != nil {
			t.Fatal("HashFile normalized the caller's value")
		}
	})
	t.Run("nil and empty collections hash the same", func(t *testing.T) {
		g := f
		g.Periods = []Statement{{Period: "FY2024", Revenue: F(100), EvidenceIDs: []string{}}}
		g.Liabilities, g.Income, g.Evidence = []Liability{}, []IncomeItem{}, []Evidence{}
		if h, _ := HashFile(g); h != got {
			t.Fatal("nil and empty collections must be equivalent")
		}
	})
	t.Run("amount change alters the hash", func(t *testing.T) {
		g := f
		g.Periods = []Statement{{Period: "FY2024", Revenue: F(101)}}
		if h, _ := HashFile(g); h == got {
			t.Fatal("different files must hash differently")
		}
	})
}
