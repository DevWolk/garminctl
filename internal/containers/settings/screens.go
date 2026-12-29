package settings

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// The undocumented message of a data screen in an activity profile, and its
// fields as device_settings.json names them.
const (
	mesgDataScreen = 14

	screenEnabled    = 1
	screenFieldCount = 3
	screenFields     = 7
	screenPosition   = 9
	screenKind       = 10
	screenHidden     = 12
)

// firstBuiltInScreen is the lowest number of a page the watch lays out itself,
// the clock. Lower ones are pages whose fields the user picks.
const firstBuiltInScreen = 21

// dataPage is the kind of a page whose fields the user picks.
const dataPage = "data"

// ActivityProfile is an activity of the watch with its data screens.
type ActivityProfile struct {
	File     string       `json:"file"`
	Name     string       `json:"name,omitempty"`
	Sport    string       `json:"sport,omitempty"`
	SubSport string       `json:"subSport,omitempty"`
	Screens  []DataScreen `json:"screens"`
	Error    string       `json:"error,omitempty"` // why the file could not be read
}

// DataScreen is one page shown during an activity.
type DataScreen struct {
	Kind   string   `json:"kind"` // dataPage, or what the watch shows on a page of its own
	On     bool     `json:"on"`
	Fields []string `json:"fields"`
}

// ScreensAction reads the data screens of the activity profiles.
type ScreensAction struct{ profile *fit.Profile }

// Run returns the activity profiles of the watch by name, with the screens in
// the order the watch shows them. query keeps the ones whose name, sport or
// file contains it, ignoring case. A file that cannot be read or decoded
// carries an error.
func (a ScreensAction) Run(ctx context.Context, sess *watchsession.Session, query string) ([]ActivityProfile, error) {
	profiles := []ActivityProfile{}

	entries, err := sess.List(ctx, watchsession.PathSports)
	if errors.Is(err, device.ErrNotFound) {
		return profiles, nil
	}

	if err != nil {
		return nil, fmt.Errorf("list %s: %w", watchsession.PathSports, err)
	}

	for _, e := range entries {
		if e.Dir || !strings.EqualFold(path.Ext(e.Name), ".fit") {
			continue
		}

		data, err := sess.ReadCached(ctx, watchsession.PathSports+"/"+e.Name)
		if errors.Is(err, device.ErrDisconnected) || ctx.Err() != nil {
			return nil, errors.Join(err, ctx.Err())
		}

		profile := ActivityProfile{File: e.Name, Screens: []DataScreen{}}
		if err != nil {
			profile.Error = err.Error()
		} else {
			a.decode(&profile, data)
		}

		if strings.Contains(strings.ToLower(strings.Join([]string{profile.Name, profile.Sport, profile.SubSport, profile.File}, "\n")), strings.ToLower(query)) {
			profiles = append(profiles, profile)
		}
	}

	slices.SortStableFunc(profiles, func(x, y ActivityProfile) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.File, y.File))
	})

	return profiles, nil
}

// decode fills in the names and screens of a file, or why it does not decode.
func (a ScreensAction) decode(profile *ActivityProfile, data []byte) {
	f, err := fit.Decode(data)
	if err != nil {
		profile.Error = err.Error()
		return
	}

	type placed struct {
		DataScreen

		position uint64
	}

	var screens []placed

	for _, m := range a.profile.Describe(f) {
		if m.Name == "sport" {
			profile.Name, profile.Sport, profile.SubSport = text(m, "name"), text(m, "sport"), text(m, "subSport")
		}

		if m.Num != mesgDataScreen {
			continue
		}

		if screen, position, ok := dataScreen(m); ok {
			screens = append(screens, placed{screen, position})
		}
	}

	slices.SortStableFunc(screens, func(x, y placed) int { return cmp.Compare(x.position, y.position) })

	for _, s := range screens {
		profile.Screens = append(profile.Screens, s.DataScreen)
	}
}

// text returns a named field as text, "" when the message leaves it out.
func text(m fit.NamedMessage, name string) string {
	f, ok := m.FieldByName(name)
	if !ok || f.Value == nil {
		return ""
	}

	return fmt.Sprint(f.Value)
}

// dataScreen reads one screen and its position; a screen without one comes
// last. An unused slot is not a screen.
func dataScreen(m fit.NamedMessage) (DataScreen, uint64, bool) {
	kind, used := unsigned(m, screenKind)
	if !used {
		return DataScreen{}, 0, false
	}

	enabled, _ := unsigned(m, screenEnabled)
	hidden, _ := unsigned(m, screenHidden)
	count, _ := unsigned(m, screenFieldCount)

	position, ok := unsigned(m, screenPosition)
	if !ok {
		position = math.MaxUint64
	}

	screen := DataScreen{Kind: screenName(screenKind, kind), On: enabled == 1 && hidden != 1, Fields: []string{}}
	if screen.Kind == "" {
		screen.Kind = fmt.Sprintf("kind %d", kind)
	}

	if kind < firstBuiltInScreen {
		screen.Kind = dataPage
	}

	// Entries past the count are left over from another layout.
	ids := elements(rawField(m, screenFields))
	for _, id := range ids[:min(count, uint64(len(ids)))] {
		n, ok := id.(uint64)
		if !ok {
			continue
		}

		screen.Fields = append(screen.Fields, cmp.Or(screenName(screenFields, n), fmt.Sprintf("field %d", n)))
	}

	return screen, position, true
}

func screenName(field uint8, value uint64) string {
	return defaultKnowledge().Fields[fmt.Sprintf("%d.%d", mesgDataScreen, field)].Values[strconv.FormatUint(value, 10)]
}

// rawField returns the raw value of a field, nil when the message has none.
func rawField(m fit.NamedMessage, num uint8) any {
	for _, f := range m.Fields {
		if f.Num == num {
			return f.Raw
		}
	}

	return nil
}

func unsigned(m fit.NamedMessage, num uint8) (uint64, bool) {
	n, ok := rawField(m, num).(uint64)
	return n, ok
}
