package workouts

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestWorkoutRejectsInvalidNumbersBeforeNarrowing(t *testing.T) {
	t.Parallel()

	cases := []StepSpec{
		{Duration: "5000000s"},
		{Duration: "-1:00"},
		{Duration: "NaN:00"},
		{Duration: "Inf:00"},
		{Duration: "-90s"},
		{Duration: "1e309s"},
		{Duration: "invalid10s"},
		{Distance: "50000000m"},
		{Target: "speed invalid-12"},
		{Target: "hr 120-invalid"},
		{Target: "speed 1e309-2e309"},
		{Target: "hr NaN-120"},
		{Target: "hr -1-120"},
		{Target: "pace Inf-4:00"},
		{Target: "pace NaN-4:00"},
		{Target: "cadence 5000000000-5000000001"},
		{Target: "power 4294966296-4294966297"},
		{Repeat: -1, Lap: true},
	}
	for i, step := range cases {
		w := &WorkoutSpec{Name: "invalid numeric input", Steps: []StepSpec{step}}
		if data, err := w.FIT(1, time.Unix(1700000000, 0)); err == nil || data != nil {
			t.Fatalf("case %d produced a FIT: bytes=%d error=%v", i, len(data), err)
		}

		if doc, _, err := w.ConnectJSON(); err == nil || doc != nil {
			t.Fatalf("case %d produced Connect JSON: %+v, %v", i, doc, err)
		}
	}
}

func TestWorkoutRetainsProtocolUnitTruncation(t *testing.T) {
	t.Parallel()

	for _, step := range []StepSpec{
		{Duration: "10min"},
		{Duration: "90sec"},
		{Duration: "1h 5min"},
		{Duration: "4294967.295s"},
		{Distance: "42949672.95m"},
		{Duration: "0.0009s"},
		{Target: "cadence 4294967295-4294967295"},
		{Target: "power 4294966295-4294966295"},
		{Target: "hr 4294967195-4294967195"},
	} {
		w := &WorkoutSpec{Name: "boundary", Steps: []StepSpec{step}}
		if _, err := w.FIT(1, time.Unix(1700000000, 0)); err != nil {
			t.Fatalf("valid protocol boundary %+v: %v", step, err)
		}
	}
}

func TestWorkoutRejectsRepeatAndEstimateOverflow(t *testing.T) {
	t.Parallel()

	if strconv.IntSize < 64 {
		t.Skip("repeat count above uint32 cannot be represented by the host int")
	}

	largeRepeat := int64(math.MaxUint32) + 1

	w := &WorkoutSpec{Name: "repeat overflow", Steps: []StepSpec{{Repeat: int(largeRepeat), Steps: []StepSpec{{Lap: true}}}}}
	if _, err := w.parse(); err == nil {
		t.Fatal("repeat count overflow accepted")
	}

	largeRepeat--

	steps := make([]StepSpec, 512)
	for i := range steps {
		steps[i].Duration = "4294967s"
	}

	w = &WorkoutSpec{Name: "estimate overflow", Steps: []StepSpec{{Repeat: int(largeRepeat), Steps: steps}}}
	if doc, _, err := w.ConnectJSON(); err == nil || doc != nil {
		t.Fatalf("overflowing estimate produced Connect JSON: %+v, %v", doc, err)
	}
}

func TestWorkoutCodecContracts(t *testing.T) {
	t.Parallel()

	var spec WorkoutSpec
	if err := json.Unmarshal([]byte(testdump.WorkoutSpecJSON), &spec); err != nil {
		t.Fatal(err)
	}

	doc, _, err := spec.ConnectJSON()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("connect", func(t *testing.T) {
		t.Parallel()
		testdump.CheckJSON(t, doc, "7a1a23ca90b69cd4c74f023b9ce63157b761be1619509608ab9e6c753f1f3bdd")
	})
	t.Run("normalized spec", func(t *testing.T) {
		t.Parallel()
		testdump.CheckJSON(t, spec, "18ee58ad3652a59b9b79335af057ff92d409643ae059acd4fd8afc70fa83ba84")
	})

	data, err := spec.FIT(0xfedcba9876543210, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("FIT", func(t *testing.T) {
		t.Parallel()
		testdump.CheckDigest(t, data, "0568124df9f1c0a9d2a467393c17b541df4b9819d9d946d2abffdcff284f9881")
	})
}

func TestGeneratedWorkoutFITPreservesExistingBytes(t *testing.T) {
	t.Parallel()

	// Captured from the parent implementation before changing error handling;
	// pace targets now round to the nearest mm/s.
	data, err := sampleSpec().FIT(1234567890, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}

	testdump.CheckDigest(t, data, "1e050a8966fbb1584a66cf5ac79531c08a6a9642a29a389f9288379261f77911")

	if _, err := fit.Decode(data); err != nil {
		t.Fatal(err)
	}
}

func TestWorkoutFITRejectsUnencodableStepCount(t *testing.T) {
	t.Parallel()

	w := &WorkoutSpec{Name: "too many steps", Sport: "running", Steps: make([]StepSpec, math.MaxUint16+1)}

	data, err := w.FIT(1, time.Unix(1700000000, 0))
	if refusal.KindOf(err) != refusal.Invalid || data != nil {
		t.Fatalf("invalid workout produced a partial FIT: bytes=%d error=%v", len(data), err)
	}
}

func TestGeneratedWorkoutFITUsesLow32SerialBits(t *testing.T) {
	t.Parallel()

	now := time.Unix(1700000000, 0)

	data, err := sampleSpec().FIT(0xfedcba9876543210, now)
	if err != nil {
		t.Fatal(err)
	}

	low, err := sampleSpec().FIT(0x76543210, now)
	if err != nil || !bytes.Equal(data, low) {
		t.Fatalf("workout serial boundary changed: %v", err)
	}
}
