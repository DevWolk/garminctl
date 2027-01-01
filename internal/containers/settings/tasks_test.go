package settings

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

const (
	deviceSettings = "deviceSettings"
	timeZoneOffset = "timeZoneOffset"
	alarm          = "alarm"   // message 222, which only the notes name
	enabledField   = "enabled" // its field 2
)

// rangeView holds deviceSettings (message 2) with an undocumented uint8 array
// field 104 and the documented sint8 timeZoneOffset (field 5), and the name of a
// paired sensor, an undocumented text.
func rangeView() *View {
	return &View{Messages: []fit.NamedMessage{{
		Num: 2, Name: deviceSettings, Known: true,
		Fields: []fit.NamedField{
			{Num: 104, Base: "uint8", Raw: []any{uint8(1), uint8(2), uint8(3), uint8(4), uint8(5)}},
			{Num: 5, Name: timeZoneOffset, Base: "sint8", Known: true, Raw: int64(0)},
		},
	}, {
		Num: 147, Fields: []fit.NamedField{{Num: 2, Base: "string", Raw: "Headphones"}},
	}}}
}

func TestResolveParsesTextForUndocumentedField(t *testing.T) {
	t.Parallel()

	change, err := ParseChangeSpec("deviceSettings.104[4]=8")
	if err != nil {
		t.Fatal(err)
	}

	rc, err := resolve(fit.MustProfile(), change, rangeView())
	if err != nil {
		t.Fatal(err)
	}

	if rc.MesgNum != 2 || rc.FieldNum != 104 || rc.Raw != 8 || rc.Previous != uint8(5) {
		t.Fatalf("resolved %+v", rc)
	}

	if _, err := resolve(fit.MustProfile(), Change{Mesg: "2", Field: "104", ArrayIndex: new(4), Value: "eight"}, rangeView()); err == nil {
		t.Fatal("non-numeric text accepted for an undocumented field")
	}
}

func TestResolveTakesTheNamesReadingShows(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		change Change
		mesg   uint16
		field  uint8
		raw    int64
	}{
		{change: Change{Mesg: alarm, Field: enabledField, Value: "on"}, mesg: 222, field: 2, raw: 1},
		{change: Change{Mesg: alarm, Field: "2", Value: 1}, mesg: 222, field: 2, raw: 1},
		{change: Change{Mesg: "mesg222", Field: "field2", Value: "1"}, mesg: 222, field: 2, raw: 1},
		{change: Change{Mesg: deviceSettings, Field: "controlsMenu", ArrayIndex: new(4), Value: "Music"}, mesg: 2, field: 104, raw: 4},
	} {
		rc, err := resolve(fit.MustProfile(), tt.change, rangeView())
		if err != nil || rc.MesgNum != tt.mesg || rc.FieldNum != tt.field || rc.Raw != tt.raw {
			t.Errorf("%+v: %d.%d raw %d, %v", tt.change, rc.MesgNum, rc.FieldNum, rc.Raw, err)
		}
	}

	for change, want := range map[Change]string{
		{Mesg: "", Field: enabledField, Value: 1}:                                         `unknown message ""`,
		{Mesg: deviceSettings, Field: "", Value: 1}:                                       `message 2 has no field ""`,
		{Mesg: deviceSettings, Field: "controlsMenu", Value: "music"}:                     "deviceSettings.controlsMenu holds a list of 5 values; give the index of the one to change, 0 to 4",
		{Mesg: deviceSettings, Field: "controlsMenu", ArrayIndex: new(5), Value: "music"}: "deviceSettings.controlsMenu has no index 5; the last one is 4",
		{Mesg: deviceSettings, Field: timeZoneOffset, ArrayIndex: new(1), Value: 1}:       "deviceSettings.timeZoneOffset has no index 1; the last one is 0",
		{Mesg: "sensorPairing", Field: "name", Value: "Buds"}:                             "field sensorPairing.name: string values cannot be sent as a settings change",
		{Mesg: "alarms", Field: enabledField, Value: 1}:                                   `unknown message "alarms"`,
		{Mesg: alarm, Field: "volume", Value: 1}:                                          `message 222 has no field "volume"`,
		{Mesg: alarm, Field: enabledField, Value: "loud"}:                                 `field alarm.enabled: value: cannot parse "loud"`,
		{Mesg: "dataScreen", Field: enabledField, Value: 1}:                               "data screens belong to an activity profile; change them on the watch or in Garmin Connect",
		{Mesg: "14", Field: "1", Value: 1}:                                                "data screens belong to an activity profile; change them on the watch or in Garmin Connect",
	} {
		if _, err := resolve(fit.MustProfile(), change, rangeView()); err == nil || err.Error() != want {
			t.Errorf("%+v: %v", change, err)
		}
	}
}

// Every message and field has one name, and that name leads back to it.
func TestReadNamesLeadBackToTheirNumbers(t *testing.T) {
	t.Parallel()

	sess, _ := actionFixture(t)

	view, err := loadSettingsTask(t.Context(), sess, fit.MustProfile())
	if err != nil {
		t.Fatal(err)
	}

	rows := view.rows(fit.MustProfile())
	for key, note := range view.Knowledge.Fields {
		var r Row
		if _, err := fmt.Sscanf(key, "%d.%d", &r.MesgNum, &r.FieldNum); err != nil {
			t.Fatal(err)
		}

		r.Mesg, r.Field = strconv.Itoa(int(r.MesgNum)), note.Name
		rows = append(rows, r)
	}

	known := names{fit.MustProfile(), view.Knowledge}

	for _, r := range rows {
		mesg, mesgErr := known.message(r.Mesg)

		field, fieldErr := known.field(mesg, r.Field)
		if mesg != r.MesgNum || field != r.FieldNum || mesgErr != nil || fieldErr != nil {
			t.Errorf("%s.%s is %d.%d, found %d.%d: %v %v", r.Mesg, r.Field, r.MesgNum, r.FieldNum, mesg, field, mesgErr, fieldErr)
		}
	}
}

func TestResolveRoundsNegativeScaledValue(t *testing.T) {
	t.Parallel()

	rc, err := resolve(fit.MustProfile(), Change{Mesg: deviceSettings, Field: timeZoneOffset, Value: "-5"}, rangeView())
	if err != nil || rc.Raw != -20 {
		t.Fatalf("timeZoneOffset -5 h: raw %d, %v, want -20", rc.Raw, err)
	}
}

func TestResolveRefusesValuesOutsideBaseType(t *testing.T) {
	t.Parallel()

	view := rangeView()
	cases := []Change{
		{Mesg: "2", Field: "104", ArrayIndex: new(0), Value: "300"},
		{Mesg: "2", Field: "104", ArrayIndex: new(0), Value: "-5"},
		{Mesg: deviceSettings, Field: timeZoneOffset, Value: "-40"}, // -160 raw
		{Mesg: deviceSettings, Field: timeZoneOffset, Value: 32},    // 128 raw
		{Mesg: deviceSettings, Field: "activeTimeZone", Value: 256}, // profile uint8, not in the view
		{Mesg: deviceSettings, Field: "activeTimeZone", Value: -1},
	}

	for _, c := range cases {
		if rc, err := resolve(fit.MustProfile(), c, view); err == nil {
			t.Fatalf("%+v accepted as raw %d", c, rc.Raw)
		}
	}

	for _, c := range []Change{
		{Mesg: "2", Field: "104", ArrayIndex: new(0), Value: "255"},
		{Mesg: deviceSettings, Field: timeZoneOffset, Value: "-32"},
		{Mesg: "65000", Field: "1", Value: -5}, // no definition to check against
	} {
		if _, err := resolve(fit.MustProfile(), c, view); err != nil {
			t.Fatalf("%+v refused: %v", c, err)
		}
	}
}
