package gc

import "time"

// Day keeps the YYYY-MM-DD of a Connect time such as 2026-12-04T00:00:00.0.
func Day(ts string) string { return ts[:min(len(ts), len(time.DateOnly))] }
