package gc

import (
	"context"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type (
	headerKey  struct{}
	noRetryKey struct{}
)

// Retries of an HTTP 429 answer.
const (
	maxRetries       = 2
	maxRetryWait     = time.Minute
	defaultRetryWait = 2 * time.Second
)

// WithHeader returns a context whose Connect requests also carry the header.
// Some services check headers a browser sends, such as Sec-Fetch-Site.
func WithHeader(ctx context.Context, key, value string) context.Context {
	h := http.Header{}
	if prev, ok := ctx.Value(headerKey{}).(http.Header); ok {
		h = prev.Clone()
	}

	h.Set(key, value)

	return context.WithValue(ctx, headerKey{}, h)
}

// WithoutRetry returns a context whose Connect requests are sent once even
// when Garmin answers HTTP 429: for requests that change something and must
// not be repeated on garminctl's own initiative.
func WithoutRetry(ctx context.Context) context.Context {
	return context.WithValue(ctx, noRetryKey{}, true)
}

func applyHeaders(ctx context.Context, req *http.Request) {
	if h, ok := ctx.Value(headerKey{}).(http.Header); ok {
		maps.Copy(req.Header, h)
	}
}

// retryWait returns how long to wait before attempt+1 after a 429, and false
// when the request is not retried: retries are off, used up, or Garmin asks
// for longer than a minute.
func retryWait(ctx context.Context, header http.Header, attempt int, now time.Time) (time.Duration, bool) {
	if off, _ := ctx.Value(noRetryKey{}).(bool); off || attempt >= maxRetries {
		return 0, false
	}

	wait := defaultRetryWait << attempt

	v := strings.TrimSpace(header.Get("Retry-After"))
	if s, err := strconv.Atoi(v); err == nil && s >= 0 {
		wait = time.Duration(s) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		wait = max(t.Sub(now), 0)
	}

	return wait, wait <= maxRetryWait
}

// pause waits d or until ctx ends.
func pause(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}

	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
