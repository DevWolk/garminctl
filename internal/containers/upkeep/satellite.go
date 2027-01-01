package upkeep

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/hostfile"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// satelliteURL is Garmin's satellite prediction (ephemeris) service. It needs no
// account and receives nothing about the watch.
const satelliteURL = "https://api.gcs.garmin.com/ephemeris/cpe"

// Satellite data kinds and the folder that holds them.
const (
	SatelliteCPE        = "cpe"
	SatelliteRXNetworks = "rxnetworks"
	remoteSWDir         = "GARMIN/RemoteSW"
	cpeName             = "CPE.BIN"
	cpeBadName          = "CPE_BAD.bin"
	gpeName             = "GPE.bin"
	gpesName            = "GPES.bin"
	cpeBlock            = 2048
	maxDownload         = 4 << 20
	maxGPE              = 1 << 20 // of the unpacked data
	defaultRetryAfter   = time.Hour
	stateFile           = "state.json"
)

// ErrNoSatelliteFile reports a watch that holds no satellite data file
// garminctl knows how to refresh.
var ErrNoSatelliteFile = refusal.Unsupportedf("the watch holds no CPE.BIN, GPE.bin or GPES.bin in GARMIN/RemoteSW; garminctl refreshes only a file the watch already uses")

// satelliteService is the client of the service and the folder that keeps downloads
// and the server's rate limits between runs.
type satelliteService struct {
	client   *http.Client
	stateDir string
	now      func() time.Time
	turn     chan struct{} // the update that downloads holds it; the next one finds the copy and the limits
}

// SatelliteFile is one satellite data file on the watch. Created and Outdated are
// known only for GPE files.
type SatelliteFile struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Created  string `json:"created,omitempty"`  // when Garmin made the predictions
	Outdated bool   `json:"outdated,omitempty"` // they end before now
}

// Satellite is the satellite data the watch holds.
type Satellite struct {
	Kind         string          `json:"kind,omitempty"` // cpe, rxnetworks or empty
	Folder       string          `json:"folder"`
	Files        []SatelliteFile `json:"files"`
	Refused      bool            `json:"refused,omitempty"` // the watch renamed an earlier CPE.BIN to CPE_BAD.bin
	Updatable    []string        `json:"updatable"`
	BlockedUntil string          `json:"blockedUntil,omitempty"`
	Note         string          `json:"note"`
}

// WrittenSatellite is one file an update handled.
type WrittenSatellite struct {
	Name    string `json:"name"`
	Bytes   int    `json:"bytes"`
	Changed bool   `json:"changed"` // false: the watch already had these bytes
	Source  string `json:"source"`  // downloaded or cached (the server's max-age had not passed)
}

// SatelliteUpdate reports a refresh.
type SatelliteUpdate struct {
	Kind  string             `json:"kind"`
	Files []WrittenSatellite `json:"files"`
	Note  string             `json:"note"`
}

type satelliteSource struct {
	name, query string
	check       func([]byte) error
	covers      time.Duration // from the creation time a GPE file carries
}

var sources = map[string]satelliteSource{
	strings.ToLower(cpeName):  {name: cpeName, query: "/sony?coverage=WEEKS_1", check: checkCPE},
	strings.ToLower(gpeName):  {name: gpeName, query: "/rxnetworks/bytes?coverage=DAYS_7", check: checkGPE(64<<10, maxGPE), covers: 7 * 24 * time.Hour},
	strings.ToLower(gpesName): {name: gpesName, query: "/rxnetworks/bytes?coverage=HOURS_12", check: checkGPE(4<<10, 64<<10), covers: 12 * time.Hour},
}

// SatelliteStatusAction reports which satellite data the watch uses.
type SatelliteStatusAction struct{ service satelliteService }

// Run lists GARMIN/RemoteSW, hidden files included.
func (a SatelliteStatusAction) Run(ctx context.Context, sess *watchsession.Session) (*Satellite, error) {
	return satelliteStatus(ctx, sess, a.service)
}

func satelliteStatus(ctx context.Context, sess *watchsession.Session, service satelliteService) (*Satellite, error) {
	entries, err := listRemote(ctx, sess)
	if err != nil {
		return nil, err
	}

	out := &Satellite{Folder: remoteSWDir, Files: []SatelliteFile{}, Updatable: []string{}}

	for _, e := range entries {
		n := strings.ToLower(e.Name)

		switch {
		case n == strings.ToLower(cpeBadName):
			out.Refused = true
		case n == strings.ToLower(cpeName):
			out.Kind = SatelliteCPE
		case n == strings.ToLower(gpeName) || n == strings.ToLower(gpesName):
			out.Kind = SatelliteRXNetworks
		default:
			continue
		}

		src, ok := sources[n]

		file, err := describeSatellite(ctx, sess, e, src.covers, service.now())
		if err != nil {
			return nil, err
		}

		out.Files = append(out.Files, file)

		if ok && !slices.Contains(out.Updatable, src.name) {
			out.Updatable = append(out.Updatable, src.name)
		}
	}

	if out.Refused {
		out.Updatable = slices.DeleteFunc(out.Updatable, func(n string) bool { return n == cpeName })
	}

	st := loadState(service.stateDir)
	if st.BlockedUntil.After(service.now()) {
		out.BlockedUntil = st.BlockedUntil.UTC().Format(time.RFC3339)
	}

	out.Note = satelliteNote(out)

	return out, nil
}

// satelliteNote says what an update would do, and that the age of a file is missing.
func satelliteNote(status *Satellite) string {
	if status.Refused {
		return "The watch refused an earlier CPE.BIN (it renamed it CPE_BAD.bin); garminctl does not write CPE.BIN to it."
	}

	if status.Kind == "" {
		return "The watch holds no satellite data file garminctl refreshes; it gets satellite data from the phone."
	}

	note := "An update downloads fresh data from Garmin and writes it over this file; the watch reads it after unplug."

	if slices.ContainsFunc(status.Files, func(f SatelliteFile) bool { return sources[strings.ToLower(f.Name)].covers > 0 && f.Created == "" }) {
		note += " The age of the file on the watch could not be read."
	}

	return note
}

// describeSatellite reads the creation time of a GPE file. One that cannot be
// read or dated keeps its name and size; a lost watch is an error.
func describeSatellite(ctx context.Context, sess *watchsession.Session, e device.Entry, covers time.Duration, now time.Time) (SatelliteFile, error) {
	file := SatelliteFile{Name: e.Name, Size: e.Size}
	if covers == 0 || e.Size > maxGPE {
		return file, nil
	}

	data, err := readRemote(ctx, sess, e.Name)
	if lost := device.Lost(ctx, err); lost != nil {
		return file, lost
	}

	if err != nil {
		return file, nil //nolint:nilerr // the listing is still worth showing; the note says that the age is missing
	}

	if raw := unpackGPE(data); gpeHeader(raw) {
		created := time.Unix(int64(binary.BigEndian.Uint32(raw[2:6])), 0).UTC()
		file.Created = created.Format(time.RFC3339)
		file.Outdated = now.After(created.Add(covers))
	}

	return file, nil
}

// unpackGPE returns the content of a GPE file. Garmin serves it as gzip and the
// watch unpacks it when it takes it in, so a file on the watch may be either.
// Other data is returned as it is.
func unpackGPE(data []byte) []byte {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return data
	}

	raw, err := io.ReadAll(io.LimitReader(zr, maxGPE))
	if err != nil {
		return data
	}

	return raw
}

// gpeHeader reports whether unpacked data starts as the watch expects.
func gpeHeader(raw []byte) bool {
	return len(raw) >= 16 && raw[0] == 1 && raw[1] == 0 && bytes.Equal(raw[6:16], []byte{0x12, 0, 0, 0, 0, 0, 0, 0, 0x80, 0})
}

// SatelliteUpdateAction downloads satellite data and writes it over the
// file the watch holds, then reads it back.
type SatelliteUpdateAction struct {
	service satelliteService
	watch   *watchsession.Manager
}

// Run refreshes every file SatelliteStatusAction lists as updatable. The watch is free
// during a download, and one that is unplugged then ends the update.
func (a SatelliteUpdateAction) Run(ctx context.Context) (*SatelliteUpdate, error) {
	return a.watch.Job(ctx, a.update)
}

func (a SatelliteUpdateAction) update(ctx context.Context, epoch watchsession.ConnectionEpoch) (*SatelliteUpdate, error) {
	status, err := a.watch.UseAt(ctx, epoch, func(ctx context.Context, sess *watchsession.Session) (*Satellite, error) {
		return satelliteStatus(ctx, sess, a.service)
	})
	if err != nil {
		return nil, err
	}

	if status.Refused && status.Kind == SatelliteCPE {
		return nil, errors.New(status.Note)
	}

	if len(status.Updatable) == 0 {
		return nil, ErrNoSatelliteFile
	}

	out := &SatelliteUpdate{Kind: status.Kind, Files: []WrittenSatellite{}, Note: "The watch reads the new data after you unplug it."}

	for _, name := range status.Updatable {
		src := sources[strings.ToLower(name)]

		data, from, err := a.fetch(ctx, src)
		if err != nil {
			return out, err
		}

		w, err := a.watch.UseAt(ctx, epoch, func(ctx context.Context, sess *watchsession.Session) (*WrittenSatellite, error) {
			return writeSatellite(ctx, sess, src.name, data)
		})
		if err != nil {
			return out, err
		}

		w.Source = from
		out.Files = append(out.Files, *w)
	}

	return out, nil
}

// copiesOf lists the files of that name. Somebody may have deleted the last one during the
// download, and an update does not bring it back.
func copiesOf(ctx context.Context, sess *watchsession.Session, name string) ([]string, error) {
	entries, err := listRemote(ctx, sess)
	if err != nil {
		return nil, err
	}

	var matches []string

	for _, e := range entries {
		if !e.Dir && strings.EqualFold(e.Name, name) {
			matches = append(matches, e.Name)
		}
	}

	if len(matches) == 0 {
		return nil, refusal.Missingf("%s is no longer on the watch, so the new data was not written", name)
	}

	return matches, nil
}

// writeSatellite replaces every file of that name and reads the new one back.
func writeSatellite(ctx context.Context, sess *watchsession.Session, name string, data []byte) (*WrittenSatellite, error) {
	matches, err := copiesOf(ctx, sess, name)
	if err != nil {
		return nil, err
	}

	if len(matches) == 1 {
		old, err := readRemote(ctx, sess, matches[0])
		if err == nil && bytes.Equal(unpackGPE(old), unpackGPE(data)) {
			return &WrittenSatellite{Name: name, Bytes: len(data)}, nil
		}
	}

	// An update refreshes only a file the watch holds, so the deletes and the write
	// after them are one change.
	ctx, cancel, err := device.Detached(ctx, len(data))
	if err != nil {
		return nil, err
	}
	defer cancel()

	for _, m := range matches {
		if err := deleteRemote(ctx, sess, m); err != nil && !errors.Is(err, device.ErrNotFound) {
			return nil, fmt.Errorf("remove old %s: %w", m, err)
		}
	}

	if err := writeRemote(ctx, sess, name, data); err != nil {
		return nil, err
	}

	back, err := readRemote(ctx, sess, name)
	if err != nil {
		return nil, fmt.Errorf("read back %s: %w", name, err)
	}

	if !bytes.Equal(back, data) {
		return nil, fmt.Errorf("read back %s: %d bytes differ from the %d written", name, len(back), len(data))
	}

	return &WrittenSatellite{Name: name, Bytes: len(data), Changed: true}, nil
}

// checkCPE accepts whole 2048-byte blocks, 27 to 36 of them, that start with
// the CPE signature and declare a data length inside the file.
func checkCPE(b []byte) error {
	blocks := len(b) / cpeBlock
	if len(b)%cpeBlock != 0 || blocks < 27 || blocks > 36 {
		return fmt.Errorf("CPE data of %d bytes is not 27 to 36 blocks of 2048 bytes", len(b))
	}

	if !bytes.HasPrefix(b, []byte{0x2a, 0x12, 0xa0, 0x02}) {
		return errors.New("CPE data does not start with its signature")
	}

	if n := binary.LittleEndian.Uint32(b[4:8]); n == 0 || int(n) > len(b)-8 {
		return fmt.Errorf("CPE data declares %d bytes of data in a %d-byte file", n, len(b))
	}

	return nil
}

// checkGPE accepts gzip data whose unpacked size is within [lo, hi] and
// whose header is the one the watch expects.
func checkGPE(lo, hi int) func([]byte) error {
	return func(b []byte) error {
		zr, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return fmt.Errorf("GPE data is not gzip: %w", err)
		}

		raw, err := io.ReadAll(io.LimitReader(zr, int64(hi)+1))
		if err != nil {
			return fmt.Errorf("GPE data: %w", err)
		}

		if len(raw) < lo || len(raw) > hi {
			return fmt.Errorf("GPE data unpacks to %d bytes, expected %d to %d", len(raw), lo, hi)
		}

		if !gpeHeader(raw) {
			return errors.New("GPE data has an unknown header")
		}

		return nil
	}
}

// satelliteState keeps the server's limits between runs.
type satelliteState struct {
	BlockedUntil time.Time            `json:"blockedUntil"`
	Expires      map[string]time.Time `json:"expires"`
}

func loadState(dir string) satelliteState {
	st := satelliteState{Expires: map[string]time.Time{}}
	if dir == "" {
		return st
	}

	data, err := os.ReadFile(filepath.Join(dir, stateFile)) //nolint:gosec // the cache directory garminctl chose
	if err == nil {
		_ = json.Unmarshal(data, &st)
	}

	if st.Expires == nil {
		st.Expires = map[string]time.Time{}
	}

	return st
}

func saveState(dir string, st satelliteState) error {
	if dir == "" {
		return nil
	}

	data, err := json.Marshal(st)
	if err != nil {
		return err
	}

	return hostfile.WriteFile(filepath.Join(dir, stateFile), data)
}

// Sources of satellite data.
const (
	fromDownload = "downloaded"
	fromCache    = "cached"
)

// rateLimitError is the server's HTTP 429 with the time it asked to wait for.
type rateLimitError struct{ until time.Time }

func (e *rateLimitError) Error() string {
	return "garmin's satellite service asked to wait until " + e.until.Local().Format("2006-01-02 15:04")
}

// fetch returns the cached copy while the server's max-age lasts, refuses
// while a 429 Retry-After lasts, and downloads otherwise.
func (a SatelliteUpdateAction) fetch(ctx context.Context, src satelliteSource) ([]byte, string, error) {
	c := a.service

	select {
	case c.turn <- struct{}{}:
		defer func() { <-c.turn }()
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}

	now := c.now()
	st := loadState(c.stateDir)

	if st.BlockedUntil.After(now) {
		return nil, "", &rateLimitError{until: st.BlockedUntil}
	}

	cached := filepath.Join(c.stateDir, src.name)
	if st.Expires[src.name].After(now) {
		if data, err := os.ReadFile(cached); err == nil && src.check(data) == nil { //nolint:gosec // the cache directory garminctl chose
			return data, fromCache, nil
		}
	}

	data, age, err := a.download(ctx, src, now)

	if limited, ok := errors.AsType[*rateLimitError](err); ok {
		st.BlockedUntil = limited.until
		return nil, "", errors.Join(err, saveState(c.stateDir, st))
	}

	if err != nil {
		return nil, "", err
	}

	if age > 0 {
		// The data first: an expiry without them would make an older copy look fresh.
		if err := hostfile.WriteFile(cached, data); err != nil {
			return nil, "", err
		}

		st.Expires[src.name] = now.Add(age)
		if err := saveState(c.stateDir, st); err != nil {
			return nil, "", err
		}
	}

	return data, fromDownload, nil
}

// download sends one request and checks the answer; it returns the data and
// the server's max-age.
func (a SatelliteUpdateAction) download(ctx context.Context, src satelliteSource, now time.Time) ([]byte, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, satelliteURL+src.query, http.NoBody)
	if err != nil {
		return nil, 0, err
	}

	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", "garminctl")

	resp, err := a.service.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("satellite service: %w", err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, 0, &rateLimitError{until: now.Add(retryAfter(resp.Header.Get("Retry-After"), now))}
	case resp.StatusCode != http.StatusOK:
		return nil, 0, fmt.Errorf("satellite service answered %s", resp.Status)
	}

	if mt, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type")); err != nil || mt != "application/octet-stream" {
		return nil, 0, fmt.Errorf("satellite service sent %q, not application/octet-stream", resp.Header.Get("Content-Type"))
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, 0, fmt.Errorf("satellite service: %w", err)
	}

	if len(data) > maxDownload {
		return nil, 0, fmt.Errorf("satellite service sent more than %d bytes", maxDownload)
	}

	if err := src.check(data); err != nil {
		return nil, 0, err
	}

	return data, maxAge(resp.Header.Get("Cache-Control")), nil
}

// retryAfter reads seconds or an HTTP date; one hour when absent or unreadable.
func retryAfter(v string, now time.Time) time.Duration {
	if s, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}

	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}

	return defaultRetryAfter
}

func maxAge(cacheControl string) time.Duration {
	for part := range strings.SplitSeq(cacheControl, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || !strings.EqualFold(k, "max-age") {
			continue
		}

		if s, err := strconv.Atoi(strings.Trim(v, `"`)); err == nil && s > 0 {
			return time.Duration(s) * time.Second
		}
	}

	return 0
}

// The remote helpers use hidden-file access and fall back to ordinary file
// access on connections without it, such as a copied GARMIN folder.

func listRemote(ctx context.Context, sess *watchsession.Session) ([]device.Entry, error) {
	entries, err := sess.ListHidden(ctx, remoteSWDir)
	if errors.Is(err, watchsession.ErrCapabilityUnavailable) {
		entries, err = sess.List(ctx, remoteSWDir)
	}

	if errors.Is(err, device.ErrNotFound) {
		return nil, nil
	}

	return entries, err
}

func readRemote(ctx context.Context, sess *watchsession.Session, name string) ([]byte, error) {
	data, err := sess.ReadHidden(ctx, remoteSWDir, name)
	if errors.Is(err, watchsession.ErrCapabilityUnavailable) {
		return sess.ReadFile(ctx, remoteSWDir+"/"+name)
	}

	return data, err
}

func writeRemote(ctx context.Context, sess *watchsession.Session, name string, data []byte) error {
	err := sess.WriteHidden(ctx, remoteSWDir, name, data)
	if errors.Is(err, watchsession.ErrCapabilityUnavailable) {
		return sess.WriteFile(ctx, remoteSWDir+"/"+name, data)
	}

	return err
}

func deleteRemote(ctx context.Context, sess *watchsession.Session, name string) error {
	err := sess.DeleteHidden(ctx, remoteSWDir, name)
	if errors.Is(err, watchsession.ErrCapabilityUnavailable) {
		return sess.DeleteFile(ctx, remoteSWDir+"/"+name)
	}

	return err
}
