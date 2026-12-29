package settings

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

func TestSettingsDTOJSONContract(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name  string
		value any
		want  string
	}{
		{name: "row zero", value: Row{}, want: `{"mesg":"","mesgNum":0,"index":0,"field":"","fieldNum":0,"known":false,"value":null,"raw":null}`},
		{name: "row empty options", value: Row{Options: []string{}}, want: `{"mesg":"","mesgNum":0,"index":0,"field":"","fieldNum":0,"known":false,"value":null,"raw":null}`},
		{name: "change zero", value: Change{}, want: `{"mesg":"","field":"","value":null}`},
		{name: "resolved zero", value: ResolvedChange{}, want: `{"mesg":"","field":"","value":null,"mesgNum":0,"fieldNum":0,"raw":0}`},
		{name: "resolved previous zero", value: ResolvedChange{Raw: -1, Previous: 0}, want: `{"mesg":"","field":"","value":null,"mesgNum":0,"fieldNum":0,"raw":-1,"previous":0}`},
		{name: "result nil", value: ApplyResult{}, want: `{"path":"","bytes":0,"changes":null,"note":""}`},
		{name: "result empty", value: ApplyResult{Changes: []ResolvedChange{}}, want: `{"path":"","bytes":0,"changes":[],"note":""}`},
		{name: "schema zero", value: SchemaField{}, want: `{"num":0,"name":"","type":"","base":"","array":false}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			data, err := json.Marshal(test.value)
			if err != nil || string(data) != test.want {
				t.Fatalf("JSON=%s error=%v; want %s", data, err, test.want)
			}
		})
	}
}

func TestRowsNameTheValuesOfUndocumentedFields(t *testing.T) {
	t.Parallel()

	const inferred = "inferred"

	view := &View{
		Messages: []fit.NamedMessage{{Num: 900, Fields: []fit.NamedField{
			{Num: 1, Raw: uint8(2), Value: uint8(2)},
			{Num: 2, Raw: []any{uint8(1), uint8(9), nil}, Value: []any{uint8(1), uint8(9), nil}},
			{Num: 3, Raw: uint8(7), Value: uint8(7)},
			{Num: 4, Raw: uint8(1), Value: uint8(1)},
			{Num: 5},
			{Num: 6, Raw: []any{nil, nil}, Value: []any{nil, nil}},
			{Num: 7, Raw: uint8(1), Value: uint8(1)},
			{Num: 8, Name: "documented", Known: true},
		}}},
		Knowledge: &Knowledge{Messages: map[string]Note{"900": {Name: "fixture"}}, Fields: map[string]Note{
			"900.1": {Name: "mode", Confidence: inferred, Values: map[string]string{"2": "automatic"}},
			"900.2": {Name: "menu", Confidence: "guess", Values: map[string]string{"1": "lock"}},
			"900.3": {Name: "level", Confidence: inferred, Values: map[string]string{"1": "low"}},
			"900.4": {Name: "maybe", Confidence: "unknown"},
			"900.5": {Name: "never set", Confidence: inferred, Values: map[string]string{"1": "on"}},
			"900.6": {Name: "empty list", Confidence: inferred, Values: map[string]string{"1": "on"}},
		}},
	}

	type shown struct {
		field, meaning string
		hidden         bool
	}

	rows := view.Rows()
	got := make([]shown, len(rows))

	for i, r := range rows {
		got[i] = shown{r.Field, r.Meaning, r.Hidden}
	}

	want := []shown{
		{"mode", "automatic", false},
		{"menu", "lock, 9", false},
		{"level", "", false},
		{"maybe", "", true},
		{"never set", "", true},
		{"empty list", "", true},
		{"field7", "", true},
		{"documented", "", false},
	}

	if !slices.Equal(got, want) {
		t.Fatalf("rows = %+v\nwant   %+v", got, want)
	}
}
