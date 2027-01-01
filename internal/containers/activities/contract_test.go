package activities

import (
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestActivityModelContracts(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name  string
		value any
		hash  string
	}{
		{name: "summary zero", value: ActivitySummary{}, hash: "41aa3da8d5ffc0943f73501becf4359d3056fb73749a4d5f5e1ac2fa18a7f540"},
		{name: "activity list nil", value: ActivityList{}, hash: "7509498699e4b3374da9ae4b819060f3417c3bce751eaf9ac56d75c010a10092"},
		{name: "activity list empty", value: ActivityList{Activities: []ActivitySummary{}}, hash: "3e810b7b2d9fc72234ee1be63fc61d09d3aca592b91334aa637a9806f1b0b3d7"},
		{name: "detail nil track laps", value: ActivityDetail{}, hash: "82af0731bf85b5a7332865cbf490fd5c42c66b9e38f0eabebc5e262b19672c34"},
	} {
		t.Run(test.name, func(t *testing.T) { t.Parallel(); testdump.CheckJSON(t, test.value, test.hash) })
	}
}
