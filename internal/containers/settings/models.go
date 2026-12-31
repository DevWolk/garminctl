package settings

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Settings paths on the watch.
const (
	PathSettings = watchsession.PathSettings
	PathNewFiles = watchsession.PathNewFiles
)

// fieldMessageIndex numbers the entries of a repeated message in every FIT file.
const fieldMessageIndex = 254

// View is the decoded Settings.fit plus notes.
type View struct {
	Path      string             `json:"path"`
	Messages  []fit.NamedMessage `json:"messages"`
	Knowledge *Knowledge         `json:"knowledge"`
}

// Message returns the message with the given name or number and index.
func (v *View) Message(nameOrNum string, index int) (*fit.NamedMessage, bool) {
	for i := range v.Messages {
		m := &v.Messages[i]
		if m.Index != index {
			continue
		}

		if m.Name == nameOrNum || strconv.Itoa(int(m.Num)) == nameOrNum {
			return m, true
		}
	}

	return nil, false
}

// Change is one requested settings edit.
type Change struct {
	Mesg       string `json:"mesg"`                 // name as read ("deviceSettings", "alarm") or number ("2")
	Index      int    `json:"index,omitempty"`      // message index for repeated messages (alarms, zones)
	Field      string `json:"field"`                // name as read ("backlightMode", "enabled") or number ("12")
	ArrayIndex *int   `json:"arrayIndex,omitempty"` // element for array fields
	Value      any    `json:"value"`                // enum name, meaning as read, number, or scaled value
}

// ResolvedChange is a Change mapped to numeric identifiers.
type ResolvedChange struct {
	Change
	MesgNum  uint16 `json:"mesgNum"`
	FieldNum uint8  `json:"fieldNum"`
	Raw      int64  `json:"raw"`
	Previous any    `json:"previous,omitempty"`
	// AlreadySet marks a change whose raw value the watch already has.
	AlreadySet bool `json:"alreadySet,omitempty"`
}

// ApplyResult reports what was written to the watch, or for a dry run what
// would be written; a dry run leaves Path empty.
type ApplyResult struct {
	DryRun  bool             `json:"dryRun,omitempty"`
	Path    string           `json:"path"`
	Bytes   int              `json:"bytes"`
	Changes []ResolvedChange `json:"changes"`
	Note    string           `json:"note"`
}

// Row is one field of the flattened view, with notes merged in.
type Row struct {
	Mesg      string   `json:"mesg"`
	MesgNum   uint16   `json:"mesgNum"`
	Index     int      `json:"index"`
	Field     string   `json:"field"`
	FieldNum  uint8    `json:"fieldNum"`
	Type      string   `json:"type,omitempty"`
	Units     string   `json:"units,omitempty"`
	Known     bool     `json:"known"`
	Value     any      `json:"value"`
	Raw       any      `json:"raw"`
	Meaning   string   `json:"meaning,omitempty"` // of Raw, for an undocumented field whose values have names
	Note      string   `json:"note,omitempty"`
	Confident string   `json:"confidence,omitempty"`
	Options   []string `json:"options,omitempty"` // enum names when the field type is an enum
	// ManagedByConnect marks fields that Garmin Connect may overwrite during sync.
	ManagedByConnect bool `json:"managedByConnect,omitempty"`
	// Hidden marks an undocumented field without a name or a value. The watch
	// stores hundreds of them; the default views leave them out.
	Hidden bool    `json:"hidden,omitempty"`
	Scale  float64 `json:"scale,omitempty"`
	Offset float64 `json:"offset,omitempty"`
}

// annotate adds what the notes know about the field of a row.
func (k *Knowledge) annotate(r *Row) {
	n := k.field(r.MesgNum, r.FieldNum)
	r.Field = cmp.Or(r.Field, n.Name, "field"+strconv.Itoa(int(r.FieldNum)))
	r.Meaning, r.Note, r.Confident = n.meaning(r.Raw), n.Note, n.Confidence
	r.Hidden = !r.Known && (n.Confidence == "" || n.Confidence == "unknown" || unset(r.Raw))
	r.ManagedByConnect = k.ManagedByConnect(r.MesgNum, r.FieldNum)
}

// unusedEntry reports whether a message is an empty place in an undocumented
// list, such as an alarm nobody set: past the first entry, with nothing but its
// number and zeros.
func unusedEntry(m fit.NamedMessage) bool {
	return !m.Known && m.Index > 0 && !slices.ContainsFunc(m.Fields, func(f fit.NamedField) bool {
		return f.Num != fieldMessageIndex && slices.ContainsFunc(elements(f.Raw), func(e any) bool { return e != nil && e != uint64(0) })
	})
}

// unset reports whether the watch stores no value.
func unset(raw any) bool {
	return !slices.ContainsFunc(elements(raw), func(e any) bool { return e != nil })
}

// Rows returns the flattened settings with notes merged in.
func (v *View) Rows() []Row {
	return v.rows(fit.MustProfile())
}

func (v *View) rows(p *fit.Profile) []Row {
	var rows []Row

	for _, m := range v.Messages {
		mesgName := m.Name
		if mn, ok := v.Knowledge.Messages[strconv.Itoa(int(m.Num))]; ok && mesgName == "" {
			mesgName = mn.Name
		}

		if mesgName == "" {
			mesgName = "mesg" + strconv.Itoa(int(m.Num))
		}

		for _, f := range m.Fields {
			r := Row{Mesg: mesgName, MesgNum: m.Num, Index: m.Index, Field: f.Name, FieldNum: f.Num, Type: f.Type, Units: f.Units, Known: f.Known, Value: f.Value, Raw: f.Raw}

			v.Knowledge.annotate(&r)

			r.Hidden = r.Hidden || unusedEntry(m)

			if mp, ok := p.Messages[m.Num]; ok {
				if fp, ok := mp.Fields[f.Num]; ok {
					r.Options = enumOptions(p, fp.Type)
					if fp.Scale != 1 || fp.Offset != 0 {
						r.Scale, r.Offset = fp.Scale, fp.Offset
					}
				}
			}

			rows = append(rows, r)
		}
	}

	return rows
}

// SchemaField describes a field for editors and assistants. A field that only
// device_settings.json names has a confidence and no type.
type SchemaField struct {
	Num        uint8    `json:"num"`
	Name       string   `json:"name"`
	Type       string   `json:"type,omitempty"`
	Base       string   `json:"base,omitempty"`
	Array      bool     `json:"array,omitempty"`
	Units      string   `json:"units,omitempty"`
	Options    []string `json:"options,omitempty"`
	Note       string   `json:"note,omitempty"`
	Confidence string   `json:"confidence,omitempty"`
}
