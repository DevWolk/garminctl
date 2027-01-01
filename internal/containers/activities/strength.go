package activities

import (
	"math"
	"strings"
	"unicode"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

// FIT set message (225) fields.
const (
	setMessage         = 225
	setDuration        = 0
	setRepetitions     = 3
	setWeight          = 4
	setType            = 5
	setCategory        = 7
	setCategorySubtype = 8
	setActive          = 1
	setWeightScale     = 16
	setDurationScale   = 1000
)

// strengthSets reads the active sets the watch recorded in an activity.
func strengthSets(p *fit.Profile, f *fit.File) []StrengthSet {
	var out []StrengthSet

	for _, m := range f.MessagesByNum(setMessage) {
		if t, ok := asNumber(m.Value(setType)); !ok || t != setActive {
			continue
		}

		set := StrengthSet{Exercise: exerciseName(p, first(m.Value(setCategory)), first(m.Value(setCategorySubtype)))}

		if r, ok := asNumber(m.Value(setRepetitions)); ok {
			set.Reps = int(r)
		}

		if w, ok := asNumber(m.Value(setWeight)); ok {
			set.WeightKg = math.Round(w/setWeightScale*100) / 100
		}

		if d, ok := asNumber(m.Value(setDuration)); ok {
			set.DurationSec = math.Round(d/setDurationScale*10) / 10
		}

		out = append(out, set)
	}

	return out
}

func first(v any) any {
	if a, ok := v.([]any); ok {
		if len(a) == 0 {
			return nil
		}

		return a[0]
	}

	return v
}

func asNumber(v any) (float64, bool) {
	if v == nil {
		return 0, false
	}

	n := num(v)

	return n, !math.IsNaN(n)
}

// exerciseName names an exercise CATEGORY/NAME in Garmin Connect's spelling,
// or the category alone when the name is unknown; "" when neither is known.
func exerciseName(p *fit.Profile, category, subtype any) string {
	c, ok := asNumber(category)
	if !ok {
		return ""
	}

	cat, ok := p.EnumName("exerciseCategory", int64(c))
	if !ok {
		return ""
	}

	out := upperSnake(cat)

	if s, ok := asNumber(subtype); ok {
		if name, ok := p.EnumName(cat+"ExerciseName", int64(s)); ok {
			out += "/" + upperSnake(name)
		}
	}

	return out
}

// upperSnake turns the profile's benchPress, stretch90_90 or 45DegreePlank into
// Garmin Connect's BENCH_PRESS, STRETCH_90_90 or _45_DEGREE_PLANK.
func upperSnake(s string) string {
	var b strings.Builder

	var prev rune

	for i, r := range s {
		capital := i > 0 && unicode.IsUpper(r)
		number := unicode.IsDigit(r) && (i == 0 || unicode.IsLetter(prev))

		if capital || number {
			b.WriteByte('_')
		}

		b.WriteRune(unicode.ToUpper(r))
		prev = r
	}

	return b.String()
}
