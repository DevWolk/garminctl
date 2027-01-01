package connect

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// CloudSetting is one key of Connect's device settings record.
type CloudSetting struct {
	Key     string        `json:"key"`
	Value   any           `json:"value"`
	Type    string        `json:"type"` // string, bool, number, list, object
	Options []CloudOption `json:"options,omitempty"`
	Hint    string        `json:"hint,omitempty"`
}

// CloudOption is a selectable value.
type CloudOption struct {
	Value any    `json:"value"`
	Label string `json:"label"`
}

var cloudSettingHints = map[string]string{
	"timeFormat":                "Also in Watch settings as deviceSettings.timeMode; Connect pushes this copy back on every sync.",
	"dateFormat":                "Connect's copy of the date format.",
	"measurementUnits":          "statute or metric; overrides the per-unit choices on the watch.",
	"mountingSide":              "Wrist the watch is worn on.",
	"language":                  "Watch language; the number is Connect's language id.",
	"autoSyncStepsBeforeSync":   "Auto-sync after this many steps.",
	"autoSyncMinutesBeforeSync": "Auto-sync after this many minutes.",
	"alarms":                    "Alarm list in Connect's JSON form.",
	"connectIQ":                 "autoUpdate: let Connect update Connect IQ apps automatically.",
}

var cloudSettingSkip = map[string]bool{"deviceId": true, "supportedLanguages": true, "supportedAlarmModes": true, "supportedAudioPromptDialects": true, "enabledScreens": true, "visibleScreens": true, "screenLists": true}

// cloudFixedOptions are the enum spellings Connect uses for a few keys. They
// are offered only when the current value is among them, because the
// spellings vary by device.
var cloudFixedOptions = map[string][]CloudOption{
	"timeFormat":       {{Value: "time_twelve_hr", Label: "12-hour"}, {Value: "time_twenty_four_hr", Label: "24-hour"}},
	"dateFormat":       {{Value: "date_month_day", Label: "Month/Day"}, {Value: "date_day_month", Label: "Day/Month"}},
	"measurementUnits": {{Value: "metric", Label: "Metric"}, {Value: "statute_us", Label: "Statute (US)"}, {Value: "statute_uk", Label: "Statute (UK)"}},
	"mountingSide":     {{Value: "LEFT", Label: "Left wrist"}, {Value: "RIGHT", Label: "Right wrist"}},
	"startOfWeek":      {{Value: "MONDAY", Label: "Monday"}, {Value: "SATURDAY", Label: "Saturday"}, {Value: "SUNDAY", Label: "Sunday"}},
	"dataRecording":    {{Value: "SMART", Label: "Smart"}, {Value: "EVERY_SECOND", Label: "Every second"}},
}

// SettingsAction reads the device settings Connect keeps for the watch.
type SettingsAction struct{ cloudFor CloudFor }

// Run leaves out null keys, which the device does not support.
func (a SettingsAction) Run(ctx context.Context) ([]CloudSetting, error) {
	cloud := a.cloudFor(0)

	unitID, err := cloud.unitID(ctx)
	if err != nil {
		return nil, err
	}

	var raw map[string]any
	if err := cloud.gc.GetJSON(ctx, fmt.Sprintf("/device-service/deviceservice/device-info/settings/%d", unitID), &raw); err != nil {
		return nil, err
	}

	langs := languageOptions(raw["supportedLanguages"])

	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	var out []CloudSetting

	for _, k := range keys {
		v := raw[k]
		if skipCloudSetting(k, v) {
			continue
		}

		out = append(out, CloudSetting{Key: k, Value: v, Type: cloudValueType(v), Options: cloudSettingOptions(k, v, langs), Hint: cloudSettingHints[k]})
	}

	return out, nil
}

// languageOptions turns Connect's supportedLanguages list into options.
func languageOptions(v any) []CloudOption {
	ls, ok := v.([]any)
	if !ok {
		return nil
	}

	var langs []CloudOption

	for _, l := range ls {
		if m, ok := l.(map[string]any); ok {
			langs = append(langs, CloudOption{Value: m["id"], Label: fmt.Sprint(m["name"])})
		}
	}

	return langs
}

// skipCloudSetting hides keys the device does not support or that are not settings.
func skipCloudSetting(k string, v any) bool {
	if v == nil || cloudSettingSkip[k] || strings.HasPrefix(k, "supported") {
		return true
	}

	m, ok := v.(map[string]any)

	return ok && len(m) == 0
}

func cloudValueType(v any) string {
	switch v.(type) {
	case bool:
		return "bool"
	case float64:
		return "number"
	case string:
		return "string"
	case []any:
		return "list"
	case map[string]any:
		return "object"
	default:
		return ""
	}
}

// cloudSettingOptions lists the selectable values of a key, if known.
func cloudSettingOptions(k string, v any, langs []CloudOption) []CloudOption {
	if k == "language" {
		return langs
	}

	opts := cloudFixedOptions[k]
	if !optionsContain(opts, v) {
		return nil
	}

	return opts
}

func optionsContain(opts []CloudOption, v any) bool {
	for _, o := range opts {
		if fmt.Sprint(o.Value) == fmt.Sprint(v) {
			return true
		}
	}

	return false
}

// CloudApplyResult reports a settings change pushed through Connect.
type CloudApplyResult struct {
	Applied []string     `json:"applied"`
	Pulled  []PulledFile `json:"pulled"`
	Note    string       `json:"note"`
}

// ApplySettingsAction changes device settings in Connect.
type ApplySettingsAction struct {
	cloudFor CloudFor
	watch    *watchsession.Manager
	pull     PullTask
}

// Run sends a sparse PUT to Connect, then pulls the generated settings-change
// file into GARMIN/NewFiles for application on disconnect.
func (a ApplySettingsAction) Run(ctx context.Context, changes map[string]any) (*CloudApplyResult, error) {
	if len(changes) == 0 {
		return nil, refusal.Invalidf("nothing to change")
	}

	return a.watch.Job(ctx, func(ctx context.Context, epoch watchsession.ConnectionEpoch) (*CloudApplyResult, error) {
		return a.apply(ctx, a.cloudFor(epoch), changes)
	})
}

func (a ApplySettingsAction) apply(ctx context.Context, cloud *Cloud, changes map[string]any) (*CloudApplyResult, error) {
	unitID, err := cloud.unitID(ctx)
	if err != nil {
		return nil, err
	}

	body := map[string]any{"deviceId": unitID}

	var keys []string

	for k, v := range changes {
		if cloudSettingSkip[k] {
			return nil, refusal.Invalidf("%s cannot be changed", k)
		}

		body[k] = v
		keys = append(keys, k)
	}

	sort.Strings(keys)

	p := fmt.Sprintf("/device-service/deviceservice/device-info/settings/%d", unitID)

	pulled, saved, err := a.pull.Deliver(ctx, cloud, "settings-change", func() error {
		return cloud.gc.SendJSON(ctx, http.MethodPut, p, body, nil)
	})
	if !saved {
		return nil, err
	}

	// Connect saved the settings; a pull problem is reported in Note.
	return &CloudApplyResult{Applied: keys, Pulled: pulled, Note: applyNote(OutcomeOf(pulled), err)}, nil
}

// applyNote tells what became of the settings file; err is what ended its delivery.
func applyNote(file Outcome, err error) string {
	if err != nil && !file.Written && file.Failure == "" {
		file.Failure = err.Error()
	}

	if file.Failure != "" {
		return "Saved in Garmin Connect, but the delivery to the watch is not complete: " + file.Failure + ". Press Sync to try again."
	}

	note := "Saved in Garmin Connect. Connect has not queued a settings file yet; press Sync later or let the phone sync."
	if file.Written {
		note = "Saved in Garmin Connect and written to GARMIN/NewFiles; unplug the watch to apply."
	}

	if file.Waited != "" {
		note += " Another file from the queue was not delivered: " + file.Waited + "."
	}

	return note
}
