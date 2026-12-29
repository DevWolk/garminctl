package settings

import (
	"fmt"
	"strings"
)

// findRows returns the rows whose message, field, value, its meaning, units,
// note or option names contain the query, ignoring case. An empty query matches
// every row.
func findRows(rows []Row, query string) []Row {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Row, 0, len(rows))

	for _, r := range rows {
		if q == "" || rowMatches(r, q) {
			out = append(out, r)
		}
	}

	return out
}

func rowMatches(r Row, q string) bool {
	texts := []string{r.Mesg, r.Field, r.Units, r.Meaning, r.Note}
	if r.Value != nil {
		texts = append(texts, fmt.Sprint(r.Value))
	}

	texts = append(texts, r.Options...)

	for _, t := range texts {
		if strings.Contains(strings.ToLower(t), q) {
			return true
		}
	}

	return false
}
