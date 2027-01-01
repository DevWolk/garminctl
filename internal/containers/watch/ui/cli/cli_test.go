package cli

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/watch"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/device"
)

// dispatch runs one command line.
func dispatch(t *testing.T, c *Commands, args ...string) error {
	t.Helper()

	return clix.Dispatch(t.Context(), "garminctl", Table(), c, args, c.ErrOut)
}

func TestDevicesUsesInjectedDiscoveryWithoutSession(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		devices []device.Info
		json    bool
		want    string
	}{
		{name: "empty", want: "no devices found\n"},
		{name: "text", devices: []device.Info{{ID: "id", Name: "name", Manufacturer: "Garmin"}}, want: "name\tGarmin\tid\n"},
		{name: "JSON", devices: []device.Info{}, json: true, want: "[]\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			calls := 0

			var out bytes.Buffer

			command := &Commands{Out: clix.NewPrinter(&out), JSON: test.json, Actions: watch.New(nil, nil, nil, nil, "", func(ctx context.Context) ([]device.Info, error) {
				calls++

				if ctx != t.Context() {
					t.Error("discovery context changed")
				}

				return test.devices, nil
			})}
			if err := dispatch(t, command, "devices"); err != nil || calls != 1 || out.String() != test.want {
				t.Fatalf("discovery error=%v calls=%d output=%q", err, calls, &out)
			}
		})
	}
}

func TestDevicesRetainsDiscoveryError(t *testing.T) {
	t.Parallel()

	failure := errors.New("synthetic discovery failure")

	var out bytes.Buffer

	command := &Commands{Out: clix.NewPrinter(&out), Actions: watch.New(nil, nil, nil, nil, "", func(context.Context) ([]device.Info, error) { return nil, failure })}
	if err := dispatch(t, command, "devices"); !errors.Is(err, failure) || out.Len() != 0 {
		t.Fatalf("discovery error=%v output=%q", err, &out)
	}
}
