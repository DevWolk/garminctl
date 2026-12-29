package updatetransport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"time"
)

var (
	// errStartupUnconfirmed marks an update that is neither proven nor failed when
	// its monitoring ends.
	errStartupUnconfirmed = errors.New("the new version is installed and its window is open")
	errStartupUnreported  = fmt.Errorf("%w, but the window has not reported that it is ready", errStartupUnconfirmed)
	errServerUnchecked    = fmt.Errorf("%w and ready, but the time ran out before its server was checked", errStartupUnconfirmed)
)

// awaitStartup waits for the report of a restarted window for as long as ctx
// lasts: a slow start is not a failed one. exited delivers the end of a window
// that closed early.
func awaitStartup(ctx context.Context, root *os.Root, ticket startupTicket, version string, exited <-chan error) (startupReceipt, error) {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()

	for {
		if report, err := reportedStartup(root, ticket, version); !errors.Is(err, os.ErrNotExist) {
			return report, err
		}

		select {
		case <-ctx.Done():
			return startupReceipt{}, startupUnreported(ctx.Err(), readStartupTrouble(root, ticket).Error)
		case exit := <-exited:
			// The window may have reported just before it closed.
			if report, err := reportedStartup(root, ticket, version); !errors.Is(err, os.ErrNotExist) {
				return report, err
			}

			return startupReceipt{}, startupExit(exit, readStartupTrouble(root, ticket).Error)
		case <-tick.C:
		}
	}
}

// reportedStartup returns what the window has reported, or os.ErrNotExist while
// it neither is ready nor shows an error instead of the application.
func reportedStartup(root *os.Root, ticket startupTicket, version string) (startupReceipt, error) {
	report, err := readStartupReceipt(root)
	if err == nil {
		return report, validateStartupReceipt(report, ticket, version)
	}

	if trouble := readStartupTrouble(root, ticket); errors.Is(err, os.ErrNotExist) && trouble.Shown {
		return report, fmt.Errorf("the new window shows an error instead of the application: %s", trouble.Error)
	}

	return report, err
}

// startupUnreported adds what the native host recorded: it survives some errors
// and leaves the window open without the application. It also tells a wait that
// was stopped from one that ran out.
func startupUnreported(end error, trouble string) error {
	err := errStartupUnreported
	if errors.Is(end, context.Canceled) {
		err = fmt.Errorf("%w; the wait was stopped", err)
	}

	if trouble != "" {
		err = fmt.Errorf("%w; it recorded: %s", err, trouble)
	}

	return err
}

// startupExit says why a window that closed before it was ready did so.
func startupExit(exit error, trouble string) error {
	if code, ok := errors.AsType[*exec.ExitError](exit); ok && code.ExitCode() == StartupExitAlreadyOpen {
		return errors.New("another copy of garminctl was open, so the new window closed")
	}

	status := "exit status 0"
	if exit != nil {
		status = exit.Error()
	}

	if trouble == "" {
		return fmt.Errorf("the new window closed before it was ready (%s)", status)
	}

	return fmt.Errorf("the new window closed before it was ready (%s): %s", status, trouble)
}

// readStartupTrouble returns the last error the window recorded; an empty one
// when there is none.
func readStartupTrouble(root *os.Root, ticket startupTicket) startupTrouble {
	var trouble startupTrouble

	err := readStartupReport(root, startupErrorName, &trouble)
	if errors.Is(err, os.ErrNotExist) {
		return startupTrouble{}
	}

	if err != nil || trouble.Token != ticket.Token {
		return startupTrouble{Error: "its error report cannot be read"}
	}

	return trouble
}

func validateStartupReceipt(report startupReceipt, ticket startupTicket, version string) error {
	if report.Protocol != 1 || report.Operation != ticket.Operation || report.Token != ticket.Token {
		return errors.New("startup report does not match this restart")
	}

	if report.DesktopVersion != version {
		return fmt.Errorf("the restarted window runs %s instead of the selected release", report.DesktopVersion)
	}

	if !report.BackendOwned {
		return errors.New("the restarted window uses a garminctl server that was already running")
	}

	_, err := startupBackendURL(report.BackendURL)

	return err
}

func startupBackendURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}

	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "http" || ip == nil || !ip.IsLoopback() || u.Port() == "" || u.User != nil || u.Opaque != "" || u.Path != "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("startup probe requires a plain loopback backend address")
	}

	return u, nil
}

func probeStartupBackend(ctx context.Context, address, version string) error {
	u, err := startupBackendURL(address)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	transport := &http.Transport{ResponseHeaderTimeout: 3 * time.Second}
	defer transport.CloseIdleConnections()

	client := &http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	u.Path = "/api/server"

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}

	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("restarted backend metadata HTTP %d", response.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, (64<<10)+1))
	if err != nil {
		return err
	}

	if len(data) > 64<<10 {
		return errors.New("startup metadata exceeds 64 KiB")
	}

	var info struct {
		Application string `json:"application"`
		DesktopAPI  string `json:"desktopAPI"`
		Version     string `json:"version"`
	}
	// A later release may answer more than this one knows.
	if err := json.Unmarshal(data, &info); err != nil {
		return err
	}

	if info.Application != "garminctl" || info.DesktopAPI != "1" || info.Version != version {
		return errors.New("restarted backend version does not match the selected release")
	}

	return nil
}

func checkStartupServices(ctx context.Context, report startupReceipt, version string, probe func(context.Context, string, string) error) error {
	if probe == nil {
		return errors.New("startup MCP probe is not configured")
	}

	if err := probeStartupBackend(ctx, report.BackendURL, version); err != nil {
		return err
	}

	return probe(ctx, report.BackendURL+"/mcp", version)
}
