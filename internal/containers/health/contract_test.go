package health

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestHealthModelContracts(t *testing.T) {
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
		{name: "daily zero", value: DailyHealth{}, hash: "8fe307000134247b74aaae9bbe8c7cc8818e7bc898365b9f4f3e00cc81d22ddf"},
		{name: "day nil series", value: Day{}, hash: "8fe307000134247b74aaae9bbe8c7cc8818e7bc898365b9f4f3e00cc81d22ddf"},
		{name: "sleep zero", value: SleepSummary{}, hash: "a4c76f4d9db2aea1bb35042dabe98c45469530621e2579fbe6b7d28fcd8a0589"},
		{name: "extras nil lists", value: Extras{}, hash: "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"},
		{name: "extras empty lists", value: Extras{Records: []PersonalRecord{}, Badges: []Badge{}, Weight: []WeightEntry{}}, hash: "9c3a62c5ad0c1c1577fbd4052827c70dec34470035e811d99fd02794674479c0"},
	} {
		t.Run(test.name, func(t *testing.T) { t.Parallel(); testdump.CheckJSON(t, test.value, test.hash) })
	}
}

// weightTransport adapts a function to http.RoundTripper.
type weightTransport func(*http.Request) (*http.Response, error)

func (f weightTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestHealthWeightPayloadContract(t *testing.T) {
	t.Parallel()
	client := testdump.HealthClient(t, "")
	delegate := client.HTTP.Transport

	var sent []byte

	client.HTTP.Transport = weightTransport(func(req *http.Request) (*http.Response, error) {
		var err error

		sent, err = io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}

		return delegate.RoundTrip(req)
	})

	when := time.Date(2000, time.January, 2, 3, 4, 5, 0, time.FixedZone("fixture", 2*60*60))
	if err := accountActions(AccountAccess{Client: client}).LogWeight.Run(t.Context(), 70.5, when); err != nil {
		t.Fatal(err)
	}

	testdump.CheckDigest(t, sent, "ff82aa6925e1adac56696980578508d74a6b903a83939a095205aee4b7774c64")
}
