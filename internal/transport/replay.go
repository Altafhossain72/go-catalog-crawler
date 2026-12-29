package transport

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"

	"github.com/Altafhossain72/go-catalog-crawler/internal/domain"
)

// StreamRawBundles streams RawBundle JSONL records line-by-line with bounded memory
// (never loading an entire huge dump into RAM at once).
func StreamRawBundles(path string, fn func(bundle domain.RawBundle) error) (skipped int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, fmt.Errorf("open raw JSONL %q: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	// Support up to 8 MiB per product bundle line.
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)

	lineNo := 0
	for scanner.Scan() {
		lineNo++
		raw := scanner.Bytes()
		if len(raw) == 0 {
			continue
		}
		var b domain.RawBundle
		if uErr := json.Unmarshal(raw, &b); uErr != nil {
			skipped++
			continue
		}
		if err := fn(b); err != nil {
			return skipped, fmt.Errorf("process bundle line %d (%s): %w", lineNo, b.ProductID, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return skipped, fmt.Errorf("scan raw JSONL: %w", err)
	}
	return skipped, nil
}
