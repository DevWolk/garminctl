package gc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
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

// maxAnswer bounds the memory one answer takes. The files Connect queues for
// the watch are the largest answers.
const maxAnswer = 256 << 20

// plainHost is a name that net/http asks for as it is written. Of other letters it
// makes another name than strings.ToLower does, and an address may end like a name.
var plainHost = regexp.MustCompile(`^[A-Za-z0-9.-]+$`)

// garminHost is the one rule about where a credential may go: a password, a
// sign-in cookie, a token or a signature travels over https to garmin.com.
func garminHost(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") || !plainHost.MatchString(u.Hostname()) {
		return false
	}

	host := strings.ToLower(u.Hostname())

	return host == garminDomain || strings.HasSuffix(host, "."+garminDomain)
}

// checkRedirect applies garminHost to redirects. Without it net/http keeps the
// Authorization header from https to http on one host, and repeats the body of a
// sign-in at any address after a 307 or 308.
func checkRedirect(req *http.Request, via []*http.Request) error {
	switch {
	case len(via) >= 10:
		return errors.New("stopped after 10 redirects")
	case garminHost(req.URL):
		return nil
	case req.ContentLength != 0:
		return fmt.Errorf("garmin redirected a request with data to %s; nothing was sent there", req.URL.Host)
	}

	req.Header.Del("Authorization")
	req.Header.Del("Referer") // the address may hold the ticket of a sign-in

	return nil
}

// send performs one request and reads the whole answer.
func send(hc *http.Client, req *http.Request) (status int, body []byte, header http.Header, err error) {
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()

	body, err = readAll(resp.Body, maxAnswer)
	if err != nil {
		return 0, nil, nil, err
	}

	return resp.StatusCode, body, resp.Header, nil
}

// readAll refuses more than limit bytes: a part of a file must not reach the watch.
func readAll(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(body)) > limit {
		return nil, fmt.Errorf("the answer is larger than %d bytes", limit)
	}

	return body, err
}

// URL resolves a connectapi path ("/x") or returns an absolute URL as is.
func (c *Client) URL(p string) string {
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		return p
	}

	return apiURL + "/" + strings.TrimPrefix(p, "/")
}

// HTTPError is a non-2xx answer.
type HTTPError struct {
	Status int
	Body   string
	URL    string
}

func (e *HTTPError) Error() string {
	b := strings.TrimSpace(e.Body)
	if len(b) > 200 {
		b = b[:200] + "…"
	}

	if b == "" {
		return fmt.Sprintf("Garmin answered HTTP %d for %s", e.Status, e.URL)
	}

	return fmt.Sprintf("Garmin answered HTTP %d: %s", e.Status, b)
}

// Do performs an authenticated request and returns status and body. Connect
// hands out absolute URLs (message downloads, for one): a signed link outside
// Garmin is fetched without the session token. An HTTP 429 is retried up to
// twice after the wait Retry-After names, unless ctx comes from WithoutRetry.
func (c *Client) Do(ctx context.Context, method, p, contentType string, body []byte) (int, []byte, error) {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, c.URL(p), bytes.NewReader(body))
		if err != nil {
			return 0, nil, err
		}

		if garminHost(req.URL) {
			token, err := c.bearer(ctx)
			if err != nil {
				return 0, nil, err
			}

			req.Header.Set("Authorization", token)
		}

		req.Header.Set("User-Agent", apiUserAgent)
		req.Header.Set("Accept", "application/json, */*")

		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}

		applyHeaders(ctx, req)

		st, b, header, err := send(c.HTTP, req)
		if err != nil || st != http.StatusTooManyRequests {
			return st, b, err
		}

		wait, retry := retryWait(ctx, header, attempt, time.Now())
		if !retry {
			return st, b, nil
		}

		if err := pause(ctx, wait); err != nil {
			return 0, nil, err
		}
	}
}

// fetch sends a request and returns the body of a 2xx answer.
func (c *Client) fetch(ctx context.Context, method, p, contentType string, body []byte) ([]byte, error) {
	st, b, err := c.Do(ctx, method, p, contentType, body)
	if err != nil {
		return nil, err
	}

	if st >= 200 && st <= 299 {
		return b, nil
	}

	answer := &HTTPError{Status: st, Body: string(b), URL: p}
	if st == http.StatusNotFound {
		return nil, refusal.Missingf("%w", answer) // Connect does not have what the request asks for
	}

	return nil, answer
}

// call sends a request and decodes the JSON answer into out, unless out is nil.
func (c *Client) call(ctx context.Context, method, p, contentType string, body []byte, out any) error {
	b, err := c.fetch(ctx, method, p, contentType, body)
	if err != nil || out == nil || len(b) == 0 {
		return err
	}

	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("unexpected answer from Garmin Connect for %s: %w", p, err)
	}

	return nil
}

// GetJSON fetches JSON.
func (c *Client) GetJSON(ctx context.Context, p string, out any) error {
	return c.call(ctx, http.MethodGet, p, "", nil, out)
}

// SendJSON sends a JSON body with the given method and decodes the answer.
func (c *Client) SendJSON(ctx context.Context, method, p string, in, out any) error {
	var body []byte

	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}

		body = b
	}

	return c.call(ctx, method, p, "application/json", body, out)
}

// PostForm posts an empty form, whose parameters are in the query of p, and
// decodes the JSON answer.
func (c *Client) PostForm(ctx context.Context, p string, out any) error {
	return c.call(ctx, http.MethodPost, p, "application/x-www-form-urlencoded", nil, out)
}

// Download fetches bytes from a connectapi path or absolute URL.
func (c *Client) Download(ctx context.Context, p string) ([]byte, error) {
	return c.fetch(ctx, http.MethodGet, p, "", nil)
}

// Upload posts one file as multipart form field "file".
func (c *Client) Upload(ctx context.Context, p, filename string, data []byte) (int, []byte, error) {
	var buf bytes.Buffer

	w := multipart.NewWriter(&buf)

	fw, err := w.CreateFormFile("file", filename)
	if err != nil {
		return 0, nil, err
	}

	_, _ = fw.Write(data)
	_ = w.Close()

	return c.Do(ctx, http.MethodPost, p, w.FormDataContentType(), buf.Bytes())
}
