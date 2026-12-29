package adapters

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
)

// MaxInputBytes is the maximum number of bytes ReadAll will accept from a Source.
const MaxInputBytes = 5 << 20

// Source opens a byte stream containing credit-file JSON input.
type Source interface {
	Open() (io.ReadCloser, error)
}

// FileSource reads input from a local filesystem path.
type FileSource struct {
	Path string
}

// Open opens the file at s.Path for reading.
func (s FileSource) Open() (io.ReadCloser, error) {
	f, err := os.Open(s.Path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", s.Path, err)
	}
	return f, nil
}

// ReaderSource adapts an existing io.Reader (such as stdin) to Source.
type ReaderSource struct {
	R io.Reader
}

// Open returns s.R wrapped in a no-op closer.
func (s ReaderSource) Open() (io.ReadCloser, error) {
	if s.R == nil {
		return nil, fmt.Errorf("reader source is nil")
	}
	return io.NopCloser(s.R), nil
}

// ReadAll reads up to MaxInputBytes from src. It rejects nil sources, empty
// (or whitespace-only) input, and payloads larger than MaxInputBytes.
func ReadAll(src Source) ([]byte, error) {
	if src == nil {
		return nil, fmt.Errorf("input source is nil")
	}
	rc, err := src.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, MaxInputBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read input: %w", err)
	}
	if len(data) > MaxInputBytes {
		return nil, fmt.Errorf("input exceeds maximum allowed size of %d bytes", MaxInputBytes)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("input is empty")
	}
	return data, nil
}

// DecodeStrict decodes a single JSON value from data into v, rejecting unknown
// fields and any trailing data after the first value.
func DecodeStrict(data []byte, v any) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return fmt.Errorf("decode json: input is empty")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("decode json: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err == nil {
			return fmt.Errorf("decode json: unexpected trailing data after JSON value")
		}
		return fmt.Errorf("decode json: unexpected trailing data: %w", err)
	}
	return nil
}

// DecodeDocuments decodes one or more JSON objects of type T from data. It
// accepts a single JSON object, a JSON array of objects, or a wrapper object
// of the form {"<wrapperKey>":[...]}. Empty arrays and wrapper objects with
// extra keys are rejected, and every document is decoded strictly.
func DecodeDocuments[T any](data []byte, wrapperKey string) ([]T, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("decode documents: input is empty")
	}

	switch trimmed[0] {
	case '[':
		return impDecodeArray[T](trimmed)
	case '{':
		var rawMap map[string]json.RawMessage
		if err := DecodeStrict(trimmed, &rawMap); err != nil {
			return nil, err
		}
		if wrapperKey != "" {
			if rawItems, ok := rawMap[wrapperKey]; ok {
				if len(rawMap) > 1 {
					extras := make([]string, 0, len(rawMap)-1)
					for k := range rawMap {
						if k != wrapperKey {
							extras = append(extras, k)
						}
					}
					sort.Strings(extras)
					return nil, fmt.Errorf("decode documents: wrapper object contains unknown field %q", extras[0])
				}
				return impDecodeArray[T](rawItems)
			}
		}
		var item T
		if err := DecodeStrict(trimmed, &item); err != nil {
			return nil, err
		}
		return []T{item}, nil
	default:
		return nil, fmt.Errorf("decode documents: expected JSON object or array")
	}
}

func impDecodeArray[T any](data []byte) ([]T, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, fmt.Errorf("decode documents: expected JSON array")
	}
	var rawItems []json.RawMessage
	if err := DecodeStrict(trimmed, &rawItems); err != nil {
		return nil, err
	}
	if len(rawItems) == 0 {
		return nil, fmt.Errorf("decode documents: document array is empty")
	}
	out := make([]T, len(rawItems))
	for i, raw := range rawItems {
		itemTrimmed := bytes.TrimSpace(raw)
		if len(itemTrimmed) == 0 || itemTrimmed[0] != '{' {
			return nil, fmt.Errorf("decode documents: item[%d]: expected JSON object", i)
		}
		if err := DecodeStrict(itemTrimmed, &out[i]); err != nil {
			return nil, fmt.Errorf("decode documents: item[%d]: %w", i, err)
		}
	}
	return out, nil
}
