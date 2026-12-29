package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

// AuditAction names an event recorded in the hash-chained audit log.
type AuditAction string

const (
	// AuditReviewComputed records that a deterministic CreditReview was produced.
	AuditReviewComputed AuditAction = "review_computed"
	// AuditNarrativeAttached records that a validated narrative was attached.
	AuditNarrativeAttached AuditAction = "narrative_attached"
	// AuditDecisionRecorded records that an authorized human recorded a decision.
	AuditDecisionRecorded AuditAction = "decision_recorded"
	// AuditDecisionRefused records that a decision request was rejected by policy.
	AuditDecisionRefused AuditAction = "decision_refused"
)

// Valid reports whether a is a known audit action.
func (a AuditAction) Valid() bool {
	switch a {
	case AuditReviewComputed, AuditNarrativeAttached, AuditDecisionRecorded, AuditDecisionRefused:
		return true
	}
	return false
}

// govZeroHash is the predecessor hash of the first entry in an audit chain.
var govZeroHash = strings.Repeat("0", 64)

// AuditEntry is one immutable record in the append-only audit log. Its Hash
// commits to the canonical JSON of the entry with Hash empty, chaining each
// entry to its predecessor via PrevHash.
type AuditEntry struct {
	Seq        int             `json:"seq"`
	At         string          `json:"at"`
	Action     AuditAction     `json:"action"`
	FileID     string          `json:"fileId"`
	ReviewHash string          `json:"reviewHash"`
	Data       json.RawMessage `json:"data"`
	PrevHash   string          `json:"prevHash"`
	Hash       string          `json:"hash"`
}

// AuditLog is an in-memory, concurrency-safe, hash-chained audit log.
type AuditLog struct {
	mu      sync.Mutex
	clock   func() time.Time
	entries []AuditEntry
}

// NewAuditLog creates an empty audit log stamped with UTC RFC3339 timestamps
// from clock.
func NewAuditLog(clock func() time.Time) *AuditLog {
	return &AuditLog{clock: clock}
}

// HashReview returns the hex-encoded SHA-256 digest of the canonical JSON for
// r.Normalized().
func HashReview(r CreditReview) (string, error) {
	return govHashJSON(r.Normalized())
}

// HashFile returns the hex-encoded SHA-256 digest of the canonical JSON for f
// without mutating the caller's value.
func HashFile(f CreditFile) (string, error) {
	return govHashJSON(govNormalizeFile(f))
}

func govHashJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("marshal canonical JSON: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func govCloneSlice[T any](s []T) []T {
	if len(s) == 0 {
		return []T{}
	}
	out := make([]T, len(s))
	copy(out, s)
	return out
}

func govNormalizeFile(f CreditFile) CreditFile {
	out := f
	out.Periods = make([]Statement, len(f.Periods))
	for i, p := range f.Periods {
		p.EvidenceIDs = govCloneSlice(p.EvidenceIDs)
		out.Periods[i] = p
	}
	out.Liabilities = make([]Liability, len(f.Liabilities))
	for i, l := range f.Liabilities {
		l.EvidenceIDs = govCloneSlice(l.EvidenceIDs)
		out.Liabilities[i] = l
	}
	out.Income = make([]IncomeItem, len(f.Income))
	for i, it := range f.Income {
		it.EvidenceIDs = govCloneSlice(it.EvidenceIDs)
		out.Income[i] = it
	}
	out.Evidence = govCloneSlice(f.Evidence)
	return out
}

func govHashEntry(e AuditEntry) (string, error) {
	e.Hash = ""
	return govHashJSON(e)
}

func govCloneEntry(e AuditEntry) AuditEntry {
	if e.Data != nil {
		e.Data = append(json.RawMessage(nil), e.Data...)
	}
	return e
}

// Append validates action, marshals data once, chains the entry to the current
// tail, and returns a copy of the appended AuditEntry.
func (l *AuditLog) Append(action AuditAction, fileID, reviewHash string, data any) (AuditEntry, error) {
	if !action.Valid() {
		return AuditEntry{}, fmt.Errorf("unknown audit action %q", action)
	}
	if l.clock == nil {
		return AuditEntry{}, fmt.Errorf("audit log clock is required")
	}
	rawData, err := json.Marshal(data)
	if err != nil {
		return AuditEntry{}, fmt.Errorf("marshal audit data: %w", err)
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	prev := govZeroHash
	if n := len(l.entries); n > 0 {
		prev = l.entries[n-1].Hash
	}
	e := AuditEntry{
		Seq:        len(l.entries) + 1,
		At:         l.clock().UTC().Format(time.RFC3339),
		Action:     action,
		FileID:     fileID,
		ReviewHash: reviewHash,
		Data:       rawData,
		PrevHash:   prev,
	}
	hash, err := govHashEntry(e)
	if err != nil {
		return AuditEntry{}, err
	}
	e.Hash = hash
	l.entries = append(l.entries, govCloneEntry(e))
	return govCloneEntry(e), nil
}

// Entries returns a deep copy of all entries currently in the log.
func (l *AuditLog) Entries() []AuditEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]AuditEntry, len(l.entries))
	for i, e := range l.entries {
		out[i] = govCloneEntry(e)
	}
	return out
}

// Since returns a deep copy of all entries with Seq greater than n.
func (l *AuditLog) Since(n int) []AuditEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []AuditEntry
	for _, e := range l.entries {
		if e.Seq > n {
			out = append(out, govCloneEntry(e))
		}
	}
	if out == nil {
		return []AuditEntry{}
	}
	return out
}

// JSONL serializes the log as one compact JSON object per line with a single
// trailing newline. An empty log returns empty bytes and a nil error.
func (l *AuditLog) JSONL() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) == 0 {
		return []byte{}, nil
	}
	var buf bytes.Buffer
	for _, e := range l.entries {
		line, err := json.Marshal(e)
		if err != nil {
			return nil, fmt.Errorf("marshal entry %d: %w", e.Seq, err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

// LoadAuditLog strictly decodes a JSONL audit log and re-verifies contiguous
// sequence numbers starting at 1, valid RFC3339 timestamps, known actions,
// non-empty data, prevHash linkage, and entry hashes. Subsequent Append calls
// continue the verified chain using clock.
func LoadAuditLog(r io.Reader, clock func() time.Time) (*AuditLog, error) {
	br := bufio.NewReader(r)
	var entries []AuditEntry
	wantPrev := govZeroHash
	lineNum := 0

	for {
		line, readErr := br.ReadBytes('\n')
		if readErr != nil && readErr != io.EOF {
			return nil, fmt.Errorf("read audit log line %d: %w", lineNum+1, readErr)
		}
		if len(line) == 0 && readErr == io.EOF {
			break
		}
		lineNum++
		line = bytes.TrimSuffix(line, []byte("\n"))
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(bytes.TrimSpace(line)) == 0 {
			return nil, fmt.Errorf("line %d: empty line", lineNum)
		}

		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		var e AuditEntry
		if err := dec.Decode(&e); err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNum, err)
		}
		var trailing any
		if err := dec.Decode(&trailing); err != io.EOF {
			return nil, fmt.Errorf("line %d: trailing data after JSON object", lineNum)
		}

		if e.Seq != lineNum {
			return nil, fmt.Errorf("entry %d: seq %d does not match expected %d", lineNum, e.Seq, lineNum)
		}
		if _, err := time.Parse(time.RFC3339, e.At); err != nil {
			return nil, fmt.Errorf("entry %d: at %q must be RFC3339: %w", lineNum, e.At, err)
		}
		if !e.Action.Valid() {
			return nil, fmt.Errorf("entry %d: unknown audit action %q", lineNum, e.Action)
		}
		if len(e.Data) == 0 {
			return nil, fmt.Errorf("entry %d: data is required", lineNum)
		}
		if e.PrevHash != wantPrev {
			return nil, fmt.Errorf("entry %d: prevHash %q does not match expected %q", lineNum, e.PrevHash, wantPrev)
		}
		wantHash, err := govHashEntry(e)
		if err != nil {
			return nil, fmt.Errorf("entry %d: hash entry: %w", lineNum, err)
		}
		if e.Hash != wantHash {
			return nil, fmt.Errorf("entry %d: hash mismatch: got %q, want %q", lineNum, e.Hash, wantHash)
		}
		wantPrev = e.Hash
		entries = append(entries, govCloneEntry(e))

		if readErr == io.EOF {
			break
		}
	}

	return &AuditLog{
		clock:   clock,
		entries: entries,
	}, nil
}
