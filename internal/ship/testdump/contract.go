package testdump

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// maxShownOutput bounds the fixture output a failed digest check prints.
const maxShownOutput = 8 << 10

// CheckDigest compares exact fixture output with its captured contract digest.
// On a mismatch it prints the output, so a failure on another host shows what
// differs.
func CheckDigest(tb testing.TB, data []byte, want string) {
	tb.Helper()

	got := fmt.Sprintf("%x", sha256.Sum256(data))
	if got != want {
		tb.Fatalf("contract SHA256=%s bytes=%d; want %s\noutput: %q", got, len(data), want, data[:min(len(data), maxShownOutput)])
	}
}

// NormalizePendingPath checks real UUID filenames and normalizes only these generated
// paths in an apply response, including MCP text/structured copies. Each file keeps a
// name of its own, so two copies of an answer cannot name different files unnoticed.
func NormalizePendingPath(tb testing.TB, data []byte) []byte {
	tb.Helper()

	pattern := regexp.MustCompile(`GARMIN/NewFiles/[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\.FIT`)
	names := map[string]string{}

	data = pattern.ReplaceAllFunc(data, func(path []byte) []byte {
		if names[string(path)] == "" {
			names[string(path)] = "GARMIN/NewFiles/<uuid" + strings.Repeat("'", len(names)) + ">.FIT"
		}

		return []byte(names[string(path)])
	})

	if len(names) == 0 {
		tb.Fatal("apply response has no UUID NewFiles path")
	}

	return data
}

// CheckJSON compares deterministic JSON encoding of a fixture result.
func CheckJSON(tb testing.TB, value any, want string) {
	tb.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		tb.Fatal(err)
	}

	CheckDigest(tb, data, want)
}
