package workouts

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	reRange = regexp.MustCompile(`^(\S+)\s*[-–]\s*(\S+)$`)
	// Every other way to write hr at the start of a target.
	reHeartRate = regexp.MustCompile(`^(heart ?rate|heart|bpm)\b`)
	reDuration  = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*(h|min|m|sec|s)?`)
	reDistance  = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*(km|k|m|mi|miles?|yd)?$`)
)

func badDuration(s string) error {
	return fmt.Errorf("bad duration %q; write it as 10:00, 90s, 10m or 1h30", s)
}

func parseDurationSec(s string) (float64, error) {
	s = strings.TrimSpace(strings.ToLower(s))

	if strings.Contains(s, ":") {
		parts := strings.Split(s, ":")
		total := 0.0

		for _, p := range parts {
			v, err := strconv.ParseFloat(p, 64)
			if err != nil || v < 0 {
				return 0, badDuration(s)
			}

			total = total*60 + v
		}

		return total, nil
	}

	return parseDurationUnits(s)
}

func parseDurationUnits(s string) (float64, error) {
	if strings.TrimSpace(reDuration.ReplaceAllString(s, "")) != "" {
		return 0, badDuration(s)
	}

	total := 0.0
	matched := false
	bare := 60.0 // a number without a unit means minutes, after minutes seconds

	for _, m := range reDuration.FindAllStringSubmatch(s, -1) {
		v, _ := strconv.ParseFloat(m[1], 64)
		switch m[2] {
		case "h":
			total += v * 3600
		case "m", "min":
			total += v * 60
			bare = 1
		case "s", "sec":
			total += v
			bare = 1
		default:
			total += v * bare
		}

		matched = true
	}

	if !matched {
		return 0, badDuration(s)
	}

	return total, nil
}

func parseDistanceM(s string) (float64, error) {
	s = strings.TrimSpace(strings.ToLower(s))

	m := reDistance.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("bad distance %q; write it as 400m, 2km, 1mi or 100yd", s)
	}

	v, _ := strconv.ParseFloat(m[1], 64)
	switch m[2] {
	case "km", "k":
		return v * 1000, nil
	case "mi", "mile", "miles":
		return v * 1609.344, nil
	case "yd":
		return v * 0.9144, nil
	}

	return v, nil
}

// target is a parsed target.
type target struct {
	kind    string  // none, hr, hrzone, pace, speed, cadence, power
	low, hi float64 // hr bpm, speed m/s, rpm, watts
	zone    int
}

func parsePaceSec(s string) (float64, error) {
	if strings.Contains(s, ":") {
		return parseDurationSec(s)
	}

	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}

	return v * 60, nil
}

// targetForms shows how to write a target of each kind.
const targetForms = "hr 140-160, hr zone 3, pace 4:30-4:45, speed 10-12, cadence 170-180 or power 200-250"

// rangeTargets are the kinds of a target that take a range.
var rangeTargets = []string{targetHR, targetPace, targetSpeed, targetCadence, targetPower}

func parseTarget(spec string) (target, error) {
	s := strings.Join(strings.Fields(strings.ToLower(spec)), " ")
	if s == "" || s == targetNone || s == "no target" {
		return target{kind: targetNone}, nil
	}

	kind, rest, _ := strings.Cut(reHeartRate.ReplaceAllString(s, targetHR), " ")
	if isZoneTarget(kind, rest) {
		return parseZoneTarget(spec, rest)
	}

	rest, per := paceUnit(rest)

	m := reRange.FindStringSubmatch(rest)
	if m == nil {
		return target{}, fmt.Errorf("target %q needs a range without a unit; write %s", spec, targetForms)
	}

	if !slices.Contains(rangeTargets, kind) {
		return target{}, fmt.Errorf("unknown target %q; write %s", spec, targetForms)
	}

	t, err := rangeTarget(kind, m[1], m[2], spec, per)
	if err != nil {
		return target{}, err
	}

	if t.low > t.hi {
		t.low, t.hi = t.hi, t.low
	}

	return t, nil
}

// isZoneTarget recognises "zone 3" and "hr zone 3".
func isZoneTarget(kind, rest string) bool {
	return kind == "zone" || kind == targetHR && strings.HasPrefix(rest, "zone")
}

func parseZoneTarget(spec, rest string) (target, error) {
	z, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(rest, "zone")))
	if err != nil || z < 1 || z > 5 {
		return target{}, fmt.Errorf("bad heart-rate zone in %q", spec)
	}

	return target{kind: targetHRZone, zone: z}, nil
}

// Pace units: a pace is per kilometre, or per 100 metres with the /100m suffix.
const (
	paceKm      = 1000.0
	pace100m    = 100.0
	pace100mTag = "/100m"
)

// paceUnit strips a /km or /100m suffix from a range and returns the
// distance the pace is per.
func paceUnit(rest string) (string, float64) {
	for tag, per := range map[string]float64{pace100mTag: pace100m, "/km": paceKm} {
		if r, ok := strings.CutSuffix(rest, tag); ok {
			return strings.TrimSpace(r), per
		}
	}

	return rest, paceKm
}

// rangeTarget converts the two ends of a range into the target's unit, in the order
// they were given; per is the distance in metres a pace is given for.
func rangeTarget(kind, lo, hi, spec string, per float64) (target, error) {
	t := target{kind: kind}

	switch kind {
	case targetPace:
		a, err1 := parsePaceSec(lo)

		b, err2 := parsePaceSec(hi)
		if err1 != nil || err2 != nil || !validPaceDuration(a) || !validPaceDuration(b) {
			return target{}, fmt.Errorf("bad pace in %q (use min:sec per km, or per 100 m for swimming)", spec)
		}

		t.low, t.hi = per/a, per/b // m/s
	case targetSpeed:
		a, b, err := numericTargetRange(lo, hi, spec)
		if err != nil {
			return target{}, err
		}

		t.low, t.hi = a/3.6, b/3.6
	default: // hr, cadence, power: plain numbers
		a, b, err := numericTargetRange(lo, hi, spec)
		if err != nil {
			return target{}, err
		}

		t.low, t.hi = a, b
	}

	return t, nil
}
