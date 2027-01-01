package fit

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob("testdata/*")
	if err != nil || len(files) == 0 {
		t.Fatalf("no testdata: %v", err)
	}

	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		if !HasHeader(data) {
			continue
		}

		f, err := Decode(data)
		if err != nil {
			t.Fatalf("%s: decode: %v", path, err)
		}

		out := f.Encode()
		if !bytes.Equal(out, data) {
			t.Errorf("%s: re-encoded bytes differ (len %d vs %d)", path, len(out), len(data))
		}
	}
}

func TestDescribeSettings(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("testdata/Settings.fit")
	if err != nil {
		t.Fatal(err)
	}

	f, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	p := MustProfile()
	msgs := p.Describe(f)

	var ds *NamedMessage

	for i := range msgs {
		if msgs[i].Name == "deviceSettings" {
			ds = &msgs[i]
		}
	}

	if ds == nil {
		t.Fatal("deviceSettings not found")
	}

	bl, ok := ds.FieldByName("backlightMode")
	if !ok || bl.Value != "autoBrightness" {
		t.Fatalf("backlightMode = %v (ok=%v)", bl, ok)
	}

	steps, _ := ds.FieldByName("autosyncMinSteps")
	if steps.Value != uint64(2000) {
		t.Fatalf("autosyncMinSteps = %v", steps.Value)
	}

	var up *NamedMessage

	for i := range msgs {
		if msgs[i].Name == "userProfile" {
			up = &msgs[i]
		}
	}

	h, _ := up.FieldByName("height")
	if h.Value != 1.7 {
		t.Fatalf("height = %v", h.Value)
	}

	w, _ := up.FieldByName("weight")
	if w.Value != 70.0 {
		t.Fatalf("weight = %v", w.Value)
	}
}

// JSON has no form for an infinite number or for what is no number, so one of them
// must not take the rest of the file with it.
func TestDescribeLeavesOutNumbersWithoutAJSONForm(t *testing.T) {
	t.Parallel()

	b := NewBuilder(21217, true)

	fields := []FieldDef{
		{Num: 114, Size: 4, BaseType: BaseFloat32},
		{Num: 115, Size: 4, BaseType: BaseFloat32},
		{Num: 69, Size: 8, BaseType: BaseFloat64}, // its scale makes the largest number infinite
		{Num: 200, Size: 16, BaseType: BaseFloat64},
		{Num: 3, Size: 1, BaseType: BaseUint8},
	}
	if err := b.Write(20, fields, map[uint8]any{114: math.NaN(), 115: math.Inf(1), 69: math.MaxFloat64, 200: []any{math.Inf(-1), 1.5}, 3: 90}); err != nil {
		t.Fatal(err)
	}

	data := b.Bytes()

	file, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	got, err := json.Marshal(MustProfile().Describe(file))

	const want = `[{"num":20,"name":"record","known":true,"index":0,"fields":[` +
		`{"num":114,"name":"grit","type":"float32","base":"float32","known":true,"raw":null,"value":null},` +
		`{"num":115,"name":"flow","type":"float32","base":"float32","known":true,"raw":null,"value":null},` +
		`{"num":69,"name":"leftPowerPhase","type":"uint8","base":"float64","units":"degrees","known":true,"raw":1.7976931348623157e+308,"value":null},` +
		`{"num":200,"base":"float64","known":false,"raw":[null,1.5],"value":[null,1.5]},` +
		`{"num":3,"name":"heartRate","type":"uint8","base":"uint8","units":"bpm","known":true,"raw":90,"value":90}]}]`
	if err != nil || string(got) != want {
		t.Errorf("described as %s, %v\nwant %s", got, err, want)
	}

	if out := file.Encode(); !bytes.Equal(out, data) {
		t.Errorf("the file is written back as % x, want % x", out, data)
	}
}

func TestSetValueInPlace(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("testdata/Settings.fit")
	if err != nil {
		t.Fatal(err)
	}

	f, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	ds := f.MessagesByNum(2)[0]

	fld, _ := ds.Field(58) // autosync_min_steps
	if err := fld.SetValue(int64(1500), ds.Def.BigEndian); err != nil {
		t.Fatal(err)
	}

	out := f.Encode()

	g, err := Decode(out)
	if err != nil {
		t.Fatal(err)
	}

	if v := g.MessagesByNum(2)[0].Value(58); v != uint64(1500) {
		t.Fatalf("got %v", v)
	}
}

func TestBuilderMatchesGarminLayout(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("testdata/c2fc782d-084e-4110-b7e3-eebf9fb072f5.FIT")
	if err != nil {
		t.Fatal(err)
	}

	orig, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}

	b := NewBuilder(orig.ProfileVersion, true)
	for _, m := range orig.Messages() {
		vals := map[uint8]any{}
		for _, fld := range m.Fields {
			vals[fld.Def.Num] = fld.Value(true)
		}

		if err := b.Write(m.Def.GlobalNum, m.Def.Fields, vals); err != nil {
			t.Fatal(err)
		}
	}

	out := b.Bytes()
	if !bytes.Equal(out, data) {
		t.Fatalf("builder output differs from Garmin file: %d vs %d bytes", len(out), len(data))
	}
}

func TestBuilderWritesAbsentFieldsAsInvalid(t *testing.T) {
	t.Parallel()

	b := NewBuilder(1, true)
	if err := b.Write(145, []FieldDef{{Num: 1, Size: 3, BaseType: BaseUint8}, {Num: 2, Size: 4, BaseType: BaseSint16}, {Num: 3, Size: 2, BaseType: BaseString}}, nil); err != nil {
		t.Fatal(err)
	}

	file, err := Decode(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}

	var raw [][]byte
	for _, field := range file.Messages()[0].Fields {
		raw = append(raw, field.Raw)
	}

	if want := [][]byte{{0xFF, 0xFF, 0xFF}, {0x7F, 0xFF, 0x7F, 0xFF}, {0, 0}}; !reflect.DeepEqual(raw, want) {
		t.Fatalf("absent fields are written as % x, want % x", raw, want)
	}
}

func TestEncodeScalar_KeepsLargeUnsigned(t *testing.T) {
	t.Parallel()

	const v = uint64(0x8000000000000001)

	dst := make([]byte, 8)
	if err := encodeScalar(BaseUint64z, dst, v, false); err != nil {
		t.Fatal(err)
	}

	if got := decodeScalar(BaseUint64z, dst, false); got != v {
		t.Fatalf("round trip of %#x through encodeScalar = %#v", v, got)
	}
}

func TestProfileNamesTheHealthSnapshotSport(t *testing.T) {
	t.Parallel()

	if name, ok := MustProfile().EnumName("sport", 60); !ok || name != "healthSnapshot" {
		t.Fatalf("sport 60 = %q, %t", name, ok)
	}
}
