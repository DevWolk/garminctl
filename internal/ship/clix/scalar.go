package clix

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// Pairs reads words of the form KEY=VALUE.
func Pairs(words []string, value func(string) any) (map[string]any, error) {
	pairs := make(map[string]any, len(words))

	for _, word := range words {
		key, text, ok := strings.Cut(word, "=")
		if !ok {
			return nil, refusal.Invalidf("expected KEY=VALUE, got %q", word)
		}

		pairs[key] = value(text)
	}

	return pairs, nil
}

// ID reads the id of something Garmin Connect stores.
func ID(word string) (int64, error) {
	id, err := strconv.ParseInt(word, 10, 64)
	if err != nil || id <= 0 {
		return 0, refusal.Invalidf("%q is not a Garmin Connect id", word)
	}

	return id, nil
}

// ParseScalar accepts booleans, numbers and JSON objects or arrays, otherwise a string.
func ParseScalar(v string) any {
	switch v {
	case "true":
		return true
	case "false":
		return false
	}

	if n, err := strconv.ParseFloat(v, 64); err == nil && strconv.FormatFloat(n, 'g', -1, 64) == v {
		return n
	}

	if strings.HasPrefix(v, "{") || strings.HasPrefix(v, "[") {
		var j any
		if json.Unmarshal([]byte(v), &j) == nil {
			return j
		}
	}

	return v
}
