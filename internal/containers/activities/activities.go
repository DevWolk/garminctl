package activities

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/hostfile"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

type activityReader struct {
	session *watchsession.Session
	profile *fit.Profile
}

func newActivityReader(profile *fit.Profile, sess *watchsession.Session) *activityReader {
	return &activityReader{session: sess, profile: profile}
}

// ---------- activities from the files on the watch ----------

// ActivitySummary is the session of one activity file. A number that is missing in
// JSON is 0 or was not measured, or Garmin Connect's list does not have it.
type ActivitySummary struct {
	File       string    `json:"file"`
	Sport      string    `json:"sport"`
	SubSport   string    `json:"subSport,omitempty"`
	Start      time.Time `json:"start,omitzero"`
	Elapsed    float64   `json:"elapsedSec,omitempty"`
	Timer      float64   `json:"timerSec,omitempty"`
	Distance   float64   `json:"distanceM,omitempty"`
	Calories   int       `json:"calories,omitempty"`
	AvgHR      int       `json:"avgHr,omitempty"`
	MaxHR      int       `json:"maxHr,omitempty"`
	AvgSpeed   float64   `json:"avgSpeedMs,omitempty"`
	Ascent     int       `json:"ascentM,omitempty"`
	Descent    int       `json:"descentM,omitempty"`
	AvgCadence int       `json:"avgCadence,omitempty"`
	HasGPS     bool      `json:"hasGps,omitempty"`
}

// cacheName is the cache file of one watch, by its unit ID.
const cacheName = "activities-%s.json"

// activityCache keeps the summary of every file by its name.
type activityCache struct {
	Entries map[string]cachedActivity `json:"entries"`
	Pending int                       `json:"pending,omitempty"` // files of the watch that have no summary yet
}

type cachedActivity struct {
	ActivitySummary

	Size int64 `json:"size"` // of the file; another size means another recording
}

func num(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case float32:
		return float64(t)
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case uint64:
		return float64(t)
	case uint32:
		return float64(t)
	case uint16:
		return float64(t)
	case uint8:
		return float64(t)
	case int32:
		return float64(t)
	case int16:
		return float64(t)
	case int8:
		return float64(t)
	}

	return math.NaN()
}

func fieldNum(m *fit.NamedMessage, name string) float64 {
	f, ok := m.FieldByName(name)
	if !ok {
		return math.NaN()
	}

	return num(f.Value)
}

func fieldStr(m *fit.NamedMessage, name string) string {
	f, ok := m.FieldByName(name)
	if !ok || f.Value == nil {
		return ""
	}

	return fmt.Sprint(f.Value)
}

func semicircles(v float64) float64 { return v * 180 / 2147483648 }

// summarize reads the session of one activity file.
func (s *activityReader) summarize(f *fit.File, name string) (ActivitySummary, error) {
	sess := f.MessagesByNum(18)
	if len(sess) == 0 {
		return ActivitySummary{}, errors.New("no session message")
	}

	m := s.profile.DescribeMessage(sess[len(sess)-1])

	a := ActivitySummary{File: name, Sport: fieldStr(&m, "sport"), SubSport: fieldStr(&m, "subSport")}
	if a.SubSport == "generic" {
		a.SubSport = ""
	}

	if st := fieldNum(&m, "startTime"); !math.IsNaN(st) {
		a.Start = fit.TimestampTime(uint32(st))
	} else if ts := fieldNum(&m, "timestamp"); !math.IsNaN(ts) {
		a.Start = fit.TimestampTime(uint32(ts))
	}

	get := func(n string) float64 {
		v := fieldNum(&m, n)
		if math.IsNaN(v) {
			return 0
		}

		return v
	}
	a.Elapsed, a.Timer, a.Distance = get("totalElapsedTime"), get("totalTimerTime"), get("totalDistance")
	a.Calories, a.AvgHR, a.MaxHR = int(get("totalCalories")), int(get("avgHeartRate")), int(get("maxHeartRate"))

	a.AvgSpeed = get("enhancedAvgSpeed")
	if a.AvgSpeed == 0 {
		a.AvgSpeed = get("avgSpeed")
	}

	a.Ascent, a.Descent, a.AvgCadence = int(get("totalAscent")), int(get("totalDescent")), int(get("avgCadence"))
	a.HasGPS = !math.IsNaN(fieldNum(&m, "startPositionLat"))

	return a, nil
}

// ActivityList is what is known so far of the activities on the watch.
type ActivityList struct {
	Activities []ActivitySummary `json:"activities"`
	Pending    int               `json:"pending"` // files not decoded yet
	Total      int               `json:"total"`   // files on the watch, or the matches of a range of days

	cachePath string // the watch's summary cache, which also keeps deleted files
}

// activityCacheMu serialises access to the on-disk activity caches, which
// every Service for the same watch shares.
var activityCacheMu sync.Mutex

// loadActivityCache reads a cache file; a missing or damaged file is empty.
// The caller holds activityCacheMu.
func loadActivityCache(cp string) activityCache {
	cache := activityCache{Entries: map[string]cachedActivity{}}

	b, err := os.ReadFile(cp) //nolint:gosec // path is inside garminctl's cache directory
	if err == nil {
		_ = json.Unmarshal(b, &cache)
	}

	if cache.Entries == nil {
		cache.Entries = map[string]cachedActivity{}
	}

	return cache
}

// saveActivityCache replaces a complete cache. The caller holds activityCacheMu.
func saveActivityCache(cp string, cache activityCache) error {
	b, err := json.MarshalIndent(cache, "", " ")
	if err != nil {
		return err
	}

	return hostfile.WriteFile(cp, b)
}

// addToActivityCache adds a summary to what the cache holds now, which another
// process may have changed since it was read.
func addToActivityCache(cp string, a cachedActivity) error {
	activityCacheMu.Lock()
	defer activityCacheMu.Unlock()

	cache := loadActivityCache(cp)
	cache.Entries[a.File] = a
	cache.Pending = max(0, cache.Pending-1)

	return saveActivityCache(cp, cache)
}

// notePending remembers how many files a listing of the watch found without a summary, so
// that an answer without the watch can say what it lacks.
func notePending(cp string, files int) error {
	activityCacheMu.Lock()
	defer activityCacheMu.Unlock()

	cache := loadActivityCache(cp)
	if cache.Pending == files {
		return nil
	}

	cache.Pending = files

	return saveActivityCache(cp, cache)
}

// decodeInto adds the summary of one activity file to the cache, unless a job
// that ran since the folder was listed has done so.
func (s *activityReader) decodeInto(ctx context.Context, cp string, entry device.Entry) error {
	activityCacheMu.Lock()
	known, ok := loadActivityCache(cp).Entries[entry.Name]
	activityCacheMu.Unlock()

	if ok && known.Size == entry.Size {
		return nil
	}

	a, err := s.decodeActivity(ctx, entry)
	if err != nil || a == nil {
		return err
	}

	if err := addToActivityCache(cp, *a); err != nil {
		return fmt.Errorf("save activity cache: %w", err)
	}

	return nil
}

// decodeActivity reads and summarises one file. A file that cannot be read is
// skipped with a nil summary; only cancellation and a lost watch end the run.
func (s *activityReader) decodeActivity(ctx context.Context, entry device.Entry) (*cachedActivity, error) {
	data, err := s.session.ReadFile(ctx, "GARMIN/Activity/"+entry.Name)
	if lost := device.Lost(ctx, err); lost != nil {
		return nil, lost
	}

	if err != nil {
		return nil, nil //nolint:nilerr,nilnil // an unreadable file stays pending for the next run; the others are still decoded
	}

	var a ActivitySummary

	f, err := fit.Decode(data)
	if err == nil {
		a, err = s.summarize(f, entry.Name)
	}

	if err != nil {
		a = ActivitySummary{File: entry.Name, Sport: "unreadable"}
	}

	return &cachedActivity{ActivitySummary: a, Size: int64(len(data))}, nil
}

type activityScan struct {
	list      *ActivityList
	cachePath string
	todo      []device.Entry
}

func (s *activityReader) scanActivities(ctx context.Context, folder string) (*activityScan, error) {
	dx, err := s.session.DeviceXML(ctx)
	if err != nil {
		return nil, err
	}

	entries, err := s.session.List(ctx, "GARMIN/Activity")
	if err != nil {
		return nil, err
	}

	cp := filepath.Join(folder, fmt.Sprintf(cacheName, strconv.FormatUint(dx.UnitID, 10)))

	activityCacheMu.Lock()
	cache := loadActivityCache(cp)
	activityCacheMu.Unlock()

	var todo []device.Entry

	out := &ActivityList{Activities: []ActivitySummary{}, cachePath: cp}

	for _, e := range entries {
		if e.Dir || !strings.EqualFold(path.Ext(e.Name), ".fit") {
			continue
		}

		out.Total++
		if c, ok := cache.Entries[e.Name]; ok && c.Size == e.Size {
			out.Activities = append(out.Activities, c.ActivitySummary)
		} else {
			todo = append(todo, e)
		}
	}

	sort.Slice(out.Activities, func(i, j int) bool { return out.Activities[i].Start.After(out.Activities[j].Start) })
	out.Pending = len(todo)

	_ = notePending(cp, len(todo)) // a folder that cannot be written is reported with the first summary

	return &activityScan{list: out, cachePath: cp, todo: todo}, nil
}

// TrackPoint is one downsampled record of an activity. A field is missing when the
// record does not have it: standing still at the sea is speed 0 at altitude 0.
type TrackPoint struct {
	T    float64  `json:"t"` // seconds since start
	Lat  float64  `json:"lat,omitempty"`
	Lon  float64  `json:"lon,omitempty"`
	HR   int      `json:"hr,omitempty"`
	Spd  *float64 `json:"spd,omitempty"` // m/s
	Alt  *float64 `json:"alt,omitempty"`
	Dist *float64 `json:"dist,omitempty"`
	Cad  *int     `json:"cad,omitempty"`
}

// LapSummary is one lap; a number is missing as in ActivitySummary.
type LapSummary struct {
	Start    float64 `json:"startSec"`
	Elapsed  float64 `json:"elapsedSec,omitempty"`
	Distance float64 `json:"distanceM,omitempty"`
	Calories int     `json:"calories,omitempty"`
	AvgHR    int     `json:"avgHr,omitempty"`
	MaxHR    int     `json:"maxHr,omitempty"`
	AvgSpeed float64 `json:"avgSpeedMs,omitempty"`
}

// ActivityDetail is the summary plus track, laps and strength sets.
type ActivityDetail struct {
	ActivitySummary
	Points []TrackPoint  `json:"points,omitzero"`
	Laps   []LapSummary  `json:"laps"`
	Sets   []StrengthSet `json:"sets,omitempty"`
}

// How much of the track Activity returns.
const (
	PagePoints = 1500 // enough for a chart and a map on a screen
	AllPoints  = math.MaxInt
)

// Activity decodes one activity with its laps, sets and at most maxPoints of its
// track, which is thinned out evenly.
func (s *activityReader) Activity(ctx context.Context, name string, maxPoints int) (*ActivityDetail, error) {
	if strings.Contains(name, "/") || strings.Contains(name, "..") {
		return nil, refusal.Invalidf("bad activity name")
	}

	data, err := s.session.ReadFile(ctx, "GARMIN/Activity/"+name)
	if err != nil {
		return nil, err
	}

	f, err := fit.Decode(data)
	if err != nil {
		return nil, refusal.Unsupportedf("%w", err)
	}

	sum, err := s.summarize(f, name)
	if err != nil {
		return nil, refusal.Unsupportedf("%w", err)
	}

	d := &ActivityDetail{ActivitySummary: sum}
	start := float64(fit.Timestamp(sum.Start))

	if recs := f.MessagesByNum(20); maxPoints > 0 {
		d.Points = []TrackPoint{}

		step := 1 + (len(recs)-1)/maxPoints // rounded up
		for i := 0; i < len(recs); i += step {
			m := s.profile.DescribeMessage(recs[i])
			d.Points = append(d.Points, trackPoint(&m, start))
		}
	}

	for _, lm := range f.MessagesByNum(19) {
		m := s.profile.DescribeMessage(lm)
		d.Laps = append(d.Laps, lapSummary(&m, start))
	}

	d.Sets = strengthSets(s.profile, f)

	return d, nil
}

// numOr returns the first of the named fields that is present.
func numOr(m *fit.NamedMessage, names ...string) (float64, bool) {
	for _, n := range names {
		if v := fieldNum(m, n); !math.IsNaN(v) {
			return v, true
		}
	}

	return 0, false
}

// round drops the digits that say nothing: those a scale leaves behind the ones of a
// FIT file, and less than a centimetre of a coordinate.
func round(v float64, digits int) float64 {
	scale := math.Pow10(digits)

	return math.Round(v*scale) / scale
}

// trackPoint reads one record message.
func trackPoint(m *fit.NamedMessage, start float64) TrackPoint {
	p := TrackPoint{}
	if ts, ok := numOr(m, "timestamp"); ok {
		p.T = ts - start
	}

	if lat, lon := fieldNum(m, "positionLat"), fieldNum(m, "positionLong"); !math.IsNaN(lat) && !math.IsNaN(lon) {
		p.Lat, p.Lon = round(semicircles(lat), 7), round(semicircles(lon), 7)
	}

	if v, ok := numOr(m, "heartRate"); ok {
		p.HR = int(v)
	}

	if v, ok := numOr(m, "enhancedSpeed", "speed"); ok {
		p.Spd = new(round(v, 3))
	}

	if v, ok := numOr(m, "enhancedAltitude", "altitude"); ok {
		p.Alt = new(round(v, 1))
	}

	if v, ok := numOr(m, "distance"); ok {
		p.Dist = new(round(v, 2))
	}

	if v, ok := numOr(m, "cadence"); ok {
		p.Cad = new(int(v))
	}

	return p
}

// lapSummary reads one lap message.
func lapSummary(m *fit.NamedMessage, start float64) LapSummary {
	l := LapSummary{}
	if v, ok := numOr(m, "startTime"); ok {
		l.Start = v - start
	}

	if v, ok := numOr(m, "totalElapsedTime"); ok {
		l.Elapsed = v
	}

	if v, ok := numOr(m, "totalDistance"); ok {
		l.Distance = v
	}

	if v, ok := numOr(m, "totalCalories"); ok {
		l.Calories = int(v)
	}

	if v, ok := numOr(m, "avgHeartRate"); ok {
		l.AvgHR = int(v)
	}

	if v, ok := numOr(m, "maxHeartRate"); ok {
		l.MaxHR = int(v)
	}

	if v, ok := numOr(m, "enhancedAvgSpeed", "avgSpeed"); ok {
		l.AvgSpeed = v
	}

	return l
}
