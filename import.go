package main

import (
	"fmt"
	"sort"

	"github.com/GhandyP/credit-risk-analysis/adapters"
)

// LoadCreditFiles reads, strictly decodes, screens for protected data,
// validates, and deduplicates credit files from src. It returns the files
// sorted by FileID. On any protected-data finding it returns a
// *ProtectedDataError with no partial results and without echoing matched text.
func LoadCreditFiles(src adapters.Source) ([]CreditFile, error) {
	data, err := adapters.ReadAll(src)
	if err != nil {
		return nil, err
	}
	files, err := adapters.DecodeDocuments[CreditFile](data, "files")
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool, len(files))
	for i, f := range files {
		if findings := ScanProtectedData(f); len(findings) > 0 {
			return nil, &ProtectedDataError{Findings: findings}
		}
		if err := ValidateCreditFile(f); err != nil {
			return nil, fmt.Errorf("credit file[%d] (fileId=%s): %w", i, f.FileID, err)
		}
		if seen[f.FileID] {
			return nil, fmt.Errorf("credit file[%d]: duplicate fileId %q", i, f.FileID)
		}
		seen[f.FileID] = true
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].FileID < files[j].FileID
	})
	return files, nil
}
