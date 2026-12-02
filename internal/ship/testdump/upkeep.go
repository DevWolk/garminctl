package testdump

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// UpkeepErrLog is a synthetic error log: two traps 20 s apart, an assert and
// a field that must never be reported.
const UpkeepErrLog = `[
 {"error_cause":"RTL Trap","system_version":"12.34","ms_since_epoch":1764000000000,"proprietary_info":{"Unit ID":"FIXTURE-UNIT","programCounter":"0x1"}},
 {"error_cause":"RTL Trap","system_version":"12.34","ms_since_epoch":1764000020000,"proprietary_info":{"Unit ID":"FIXTURE-UNIT"}},
 {"error_cause":"Assert","system_version":12.34,"ms_since_epoch":"1764100000000"}
]`

// UpkeepErrBak holds an older entry and a copy of a current one.
const UpkeepErrBak = `[
 {"error_cause":"Abnormal Powerdown","system_version":"12.30","ms_since_epoch":1760000000000},
 {"error_cause":"Assert","system_version":12.34,"ms_since_epoch":"1764100000000"}
]`

// Memory dump fixtures, newest first.
var (
	UpkeepDumps     = []string{"RAM.zip", "RAM_bak1.zip", "RAM_bak2.zip"}
	UpkeepDumpSizes = []int{3000, 2000, 1000}
	upkeepDumpTimes = []time.Time{
		time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC),
	}
)

// UpkeepActivityBytes is the size of the one activity in UpkeepRoot.
const UpkeepActivityBytes = 4096

// UpkeepRoot adds error logs, memory dumps, an activity and a CPE.BIN to a dump.
func UpkeepRoot(tb testing.TB) string {
	tb.Helper()

	root := Root(tb)
	files := map[string][]byte{
		"GARMIN/Debug/err_log.txt":    []byte(UpkeepErrLog),
		"GARMIN/Debug/err_log.bak":    []byte(UpkeepErrBak),
		"GARMIN/Debug/notes.txt":      []byte("other"),
		"GARMIN/Activity/fixture.fit": bytes.Repeat([]byte{1}, UpkeepActivityBytes),
		"GARMIN/RemoteSW/CPE.BIN":     UpkeepCPE(1),
	}

	for i, name := range UpkeepDumps {
		files["GARMIN/Debug/dump/"+name] = bytes.Repeat([]byte{byte(i)}, UpkeepDumpSizes[i])
	}

	fixed := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

	for name, content := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		writeFixture(tb, file, content)

		if err := os.Chtimes(file, fixed, fixed); err != nil {
			tb.Fatal(err)
		}
	}

	for i, name := range UpkeepDumps {
		p := filepath.Join(root, "GARMIN", "Debug", "dump", name)
		if err := os.Chtimes(p, upkeepDumpTimes[i], upkeepDumpTimes[i]); err != nil {
			tb.Fatal(err)
		}
	}

	return root
}

func writeFixture(tb testing.TB, file string, content []byte) {
	tb.Helper()

	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		tb.Fatal(err)
	}

	if err := os.WriteFile(file, content, 0o600); err != nil {
		tb.Fatal(err)
	}
}

// UpkeepCPE is a synthetic CPE.BIN of 27 blocks filled with seed.
func UpkeepCPE(seed byte) []byte {
	b := bytes.Repeat([]byte{seed}, 27*2048)
	copy(b, []byte{0x2a, 0x12, 0xa0, 0x02})
	binary.LittleEndian.PutUint32(b[4:8], 1000)

	return b
}

// UpkeepGPE is synthetic gzip GPE data that unpacks to size bytes.
func UpkeepGPE(tb testing.TB, size int) []byte {
	tb.Helper()

	raw := make([]byte, size)
	copy(raw, []byte{1, 0, 0, 0, 0, 1, 0x12, 0, 0, 0, 0, 0, 0, 0, 0x80, 0})

	var buf bytes.Buffer

	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		tb.Fatal(err)
	}

	if err := zw.Close(); err != nil {
		tb.Fatal(err)
	}

	return buf.Bytes()
}

// SatelliteTransport answers satellite data requests offline: CPE data
// filled with 2, GPE data, or 429 when Limited is set.
type SatelliteTransport struct {
	TB       testing.TB
	Limited  bool
	Requests *int
}

// RoundTrip serves the request.
func (s SatelliteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if s.Requests != nil {
		*s.Requests++
	}

	h := http.Header{}

	if s.Limited {
		h.Set("Retry-After", "120")

		return &http.Response{StatusCode: http.StatusTooManyRequests, Status: "429 Too Many Requests", Header: h, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	}

	var body []byte

	switch {
	case strings.Contains(r.URL.Path, "/sony"):
		body = UpkeepCPE(2)
	case r.URL.Query().Get("coverage") == "DAYS_7":
		body = UpkeepGPE(s.TB, 128<<10)
	default:
		body = UpkeepGPE(s.TB, 8<<10)
	}

	h.Set("Content-Type", "application/octet-stream")
	h.Set("Cache-Control", "public, max-age=14400")

	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: h, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Request: r}, nil
}
