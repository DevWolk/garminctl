package gc

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

func TestDoRetriesTooManyRequests(t *testing.T) {
	t.Parallel()

	var bodies []string

	client := profileTestClient(t, func(req *http.Request) (*http.Response, error) {
		buf := make([]byte, 16)
		n, _ := req.Body.Read(buf)
		bodies = append(bodies, string(buf[:n]))

		if req.Header.Get("Sec-Fetch-Site") != "same-origin" {
			t.Errorf("header missing on attempt %d", len(bodies))
		}

		if len(bodies) < 3 {
			r := profileResponse("slow down", http.StatusTooManyRequests)
			r.Header.Set("Retry-After", "0")

			return r, nil
		}

		return profileResponse(`{}`, http.StatusOK), nil
	})

	ctx := WithHeader(t.Context(), "Sec-Fetch-Site", "same-origin")

	st, _, err := client.Do(ctx, http.MethodPost, "/x", "text/plain", []byte("payload"))
	if err != nil || st != http.StatusOK || len(bodies) != 3 || bodies[2] != "payload" {
		t.Fatalf("status %d, %v after %q", st, err, bodies)
	}
}

func TestDoWithoutRetrySendsOnce(t *testing.T) {
	t.Parallel()

	requests := 0
	client := profileTestClient(t, func(*http.Request) (*http.Response, error) {
		requests++
		r := profileResponse("", http.StatusTooManyRequests)
		r.Header.Set("Retry-After", "0")

		return r, nil
	})

	st, _, err := client.Do(WithoutRetry(t.Context()), http.MethodGet, "/x", "", nil)
	if err != nil || st != http.StatusTooManyRequests || requests != 1 {
		t.Fatalf("status %d, %v after %d requests", st, err, requests)
	}
}

func TestRetryWait(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	resp := &http.Response{Header: http.Header{}}

	if d, ok := retryWait(context.Background(), resp.Header, 1, now); !ok || d != 4*time.Second {
		t.Fatalf("default = %v %v", d, ok)
	}

	resp.Header.Set("Retry-After", now.Add(30*time.Second).Format(http.TimeFormat))

	if d, ok := retryWait(context.Background(), resp.Header, 0, now); !ok || d != 30*time.Second {
		t.Fatalf("date = %v %v", d, ok)
	}

	resp.Header.Set("Retry-After", "3600")

	if _, ok := retryWait(context.Background(), resp.Header, 0, now); ok {
		t.Fatal("an hour's wait was retried")
	}

	if _, ok := retryWait(context.Background(), http.Header{}, maxRetries, now); ok {
		t.Fatal("retried past the limit")
	}
}

func TestARecordThatConnectDoesNotHaveIsMissing(t *testing.T) {
	t.Parallel()

	client := profileTestClient(t, func(*http.Request) (*http.Response, error) { return profileResponse("", http.StatusNotFound), nil })

	err := client.GetJSON(t.Context(), "/x", nil)
	if answer, ok := errors.AsType[*HTTPError](err); !ok || answer.Status != http.StatusNotFound || refusal.KindOf(err) != refusal.Missing {
		t.Fatalf("error=%v", err)
	}
}

// A part of a file must not pass for the whole.
func TestAnAnswerAboveTheLimitIsAnError(t *testing.T) {
	t.Parallel()

	if body, err := readAll(strings.NewReader("12345"), 5); err != nil || string(body) != "12345" {
		t.Errorf("at the limit: %q, %v", body, err)
	}

	if body, err := readAll(strings.NewReader("123456"), 5); err == nil || body != nil {
		t.Errorf("above the limit: %q, %v", body, err)
	}
}
