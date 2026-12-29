package updatetransport

import "context"

// CheckStartupServer checks a server as the helper checks that of a restarted
// window.
func CheckStartupServer(ctx context.Context, address, version string, probe func(context.Context, string, string) error) error {
	return checkStartupServices(ctx, startupReceipt{BackendURL: address}, version, probe)
}
