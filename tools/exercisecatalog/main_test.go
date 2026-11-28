package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

func TestEncodable(t *testing.T) {
	t.Parallel()

	data := []byte(`{"categories":{
		"POSE":{"exercises":{"TREE":{},"CAT":{"primaryMuscles":["ABS","ADDDUCTORS","ADDUCTORS"],"secondaryMuscles":[]},"FLYING_DOG":{}}},
		"BENCH_PRESS":{"exercises":{"BENCH_PRESS":{"primaryMuscles":["CHEST"]}}}}}`)

	kept, dropped, worked, err := encodable(data, fit.MustProfile())
	if err != nil {
		t.Fatal(err)
	}

	if want := map[string]muscles{"POSE/CAT": {Primary: []string{"ABS", "ADDUCTORS"}, Secondary: []string{}}}; !reflect.DeepEqual(worked, want) {
		t.Errorf("worked = %v, want %v", worked, want)
	}

	if want := map[string][]string{"POSE": {"CAT", "TREE"}}; !reflect.DeepEqual(kept, want) {
		t.Errorf("kept = %v, want %v", kept, want)
	}

	if want := []string{"BENCH_PRESS/BENCH_PRESS", "POSE/FLYING_DOG"}; !reflect.DeepEqual(dropped, want) {
		t.Errorf("dropped = %v, want %v", dropped, want)
	}
}

func TestEncodableRejectsAnEmptyFile(t *testing.T) {
	t.Parallel()

	for _, data := range []string{`{}`, `{"categories":{}}`, `not json`} {
		if _, _, _, err := encodable([]byte(data), fit.MustProfile()); err == nil {
			t.Errorf("encodable(%s) accepted", data)
		}
	}
}

func TestParseTitles(t *testing.T) {
	t.Parallel()

	got := parseTitles([]byte("POSE_DOWNWARD_FACING_DOG=Downward Facing Dog Pose\r\nPLANK__45_DEGREE_PLANK=45-degree Plank\nbroken line\n=no key\nEMPTY=\n"))
	want := map[string]string{"POSE_DOWNWARD_FACING_DOG": "Downward Facing Dog Pose", "PLANK__45_DEGREE_PLANK": "45-degree Plank"}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseTitles = %v, want %v", got, want)
	}
}

func TestGetRefusesAnOversizedAnswer(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		size int
		ok   bool
	}{
		{name: "at the limit", size: maxCatalog, ok: true},
		{name: "over the limit", size: maxCatalog + 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(bytes.Repeat([]byte("a"), tt.size))
			}))
			defer srv.Close()

			body, err := get(t.Context(), srv.Client(), srv.URL)
			if tt.ok != (err == nil) || tt.ok && len(body) != tt.size {
				t.Fatalf("get() = %d bytes, %v", len(body), err)
			}
		})
	}
}
