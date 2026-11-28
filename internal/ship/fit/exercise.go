package fit

import (
	"math"
	"strings"
)

// Exercise returns the workout_step exercise_category and exercise_name values
// of an exercise named in upper snake case, the spelling of the FIT SDK's C
// constants and of Garmin Connect: ("POSE", "DOWNWARD_FACING_DOG") is pose (36)
// and downwardFacingDog (21). A leading underscore, which Garmin Connect puts
// before a name that starts with a digit ("_45_DEGREE_PLANK"), is ignored.
func (p *Profile) Exercise(category, name string) (uint16, uint16, bool) {
	cat := camelName(category)

	c, ok := p.EnumValue("exerciseCategory", cat)
	if !ok || c < 0 || c > math.MaxUint16 {
		return 0, 0, false
	}

	n, ok := p.EnumValue(cat+"ExerciseName", camelName(name))
	if !ok || n < 0 || n > math.MaxUint16 {
		return 0, 0, false
	}

	return uint16(c), uint16(n), true
}

// camelName turns DOWNWARD_FACING_DOG into downwardFacingDog, the profile's
// spelling of the same enum value. The profile keeps the underscore between
// two numbers: STRETCH_90_90 is stretch90_90.
func camelName(key string) string {
	var b strings.Builder

	prev := ""

	for i, w := range strings.Split(strings.TrimPrefix(key, "_"), "_") {
		w = strings.ToLower(w)

		switch {
		case w == "" || i == 0 || prev == "":
		case isDigit(prev[len(prev)-1]) && isDigit(w[0]):
			b.WriteByte('_')
		default:
			w = strings.ToUpper(w[:1]) + w[1:]
		}

		b.WriteString(w)

		if w != "" {
			prev = w
		}
	}

	return b.String()
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
