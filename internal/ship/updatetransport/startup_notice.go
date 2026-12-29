package updatetransport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/DevWolk/garminctl/internal/ship/hostfile"
)

// StartupEnvironment carries a one-use readiness ticket, never installer authority.
const StartupEnvironment = "GARMINCTL_APPLICATION_STARTUP"

// StartupExitAlreadyOpen is the exit code of a restarted window that found
// another copy of the application open and handed its start over to it.
const StartupExitAlreadyOpen = 3

const (
	startupReceiptName = "startup-ready.json"
	startupErrorName   = "startup-error.json"
)

type startupTicket struct {
	Protocol  int    `json:"protocol"`
	Directory string `json:"directory"`
	Operation string `json:"operation"`
	Token     string `json:"token"`
}

type startupReceipt struct {
	Protocol       int    `json:"protocol"`
	Operation      string `json:"operation"`
	Token          string `json:"token"`
	DesktopVersion string `json:"desktopVersion"`
	BackendURL     string `json:"backendURL"`
	BackendOwned   bool   `json:"backendOwned"`
}

// startupTrouble is an error the window met before it was ready. Shown means
// that the window stays open with that error instead of the application.
type startupTrouble struct {
	Token string `json:"token"`
	Error string `json:"error"`
	Shown bool   `json:"shown,omitempty"`
}

// StartupNotice tells the updater that restarted the window how its start went.
// A window the user opened has none: a nil notice reports nothing.
type StartupNotice struct {
	cache, version string
	ticket         startupTicket

	mu sync.Mutex
	// ended is set by the first report that decides the start.
	ended bool
	// troubles joins the host errors so far. The cause often comes first, before
	// the general error that ends the program.
	troubles string
}

// NewStartupNotice reads a ticket without IO; an empty ticket returns nil.
// The caller removes the ticket from its environment before starting other children.
func NewStartupNotice(cache, encoded, version string) (*StartupNotice, error) {
	if encoded == "" {
		return nil, nil
	}

	if !filepath.IsAbs(cache) {
		return nil, errors.New("startup report requires an absolute private cache")
	}

	var ticket startupTicket
	if len(encoded) > 2048 || decodeStageJSON([]byte(encoded), &ticket) != nil {
		return nil, errors.New("invalid application startup ticket")
	}

	if err := validateStartupTicket(ticket); err != nil {
		return nil, err
	}

	return &StartupNotice{cache: cache, version: version, ticket: ticket}, nil
}

// AlreadyOpenExit is the exit code for a window that finds another copy open. For
// the user that is a normal start; the updater has to tell it from a failed one.
func (n *StartupNotice) AlreadyOpenExit() int {
	if n == nil {
		return 0
	}

	return StartupExitAlreadyOpen
}

// Ready reports a loaded window and the backend it uses.
func (n *StartupNotice) Ready(ctx context.Context, address string, owned bool) error {
	if n == nil {
		return nil
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	report := startupReceipt{Protocol: 1, Operation: n.ticket.Operation, Token: n.ticket.Token, DesktopVersion: n.version, BackendURL: address, BackendOwned: owned}

	err := n.write(ctx, startupReceiptName, report)
	n.ended = n.ended || err == nil

	return err
}

// Failed reports the error the window shows instead of the application.
func (n *StartupNotice) Failed(reason error) { n.trouble(reason, true) }

// Trouble records an error of the native host, which ends the program after
// some errors and survives others. It explains the end of the program, if that
// comes before the window is ready.
func (n *StartupNotice) Trouble(reason error) { n.trouble(reason, false) }

func (n *StartupNotice) trouble(reason error, shown bool) {
	if n == nil {
		return
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	if n.ended {
		return
	}

	message := boundedInstallMessage(reason.Error())

	if !shown {
		switch {
		case n.troubles == "":
			n.troubles = message
		case !strings.Contains(n.troubles, message):
			n.troubles = boundedInstallMessage(n.troubles + "; " + message)
		}

		message = n.troubles
	}

	if err := n.write(context.Background(), startupErrorName, startupTrouble{Token: n.ticket.Token, Error: message, Shown: shown}); err != nil {
		slog.Error("application startup error was not reported", "error", err)
		return
	}

	n.ended = shown
}

func (n *StartupNotice) write(ctx context.Context, name string, report any) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	cacheRoot, err := os.OpenRoot(n.cache)
	if err != nil {
		return err
	}
	defer cacheRoot.Close()

	root, err := cacheRoot.OpenRoot(n.ticket.Directory)
	if err != nil {
		return err
	}
	defer root.Close()

	if err := checkOperationMarker(root, n.ticket.Operation); err != nil {
		return err
	}

	return writeStartupReport(ctx, root, filepath.Join(n.cache, n.ticket.Directory), name, report)
}

func validateStartupTicket(ticket startupTicket) error {
	if ticket.Protocol != 1 || !validPackageID(ticket.Operation) || !validPackageID(ticket.Token) {
		return errors.New("invalid application startup ticket identity")
	}

	name := ticket.Directory
	if len(name) > 256 || !strings.HasPrefix(name, "stage-") || name == "stage-" || filepath.Base(name) != name || strings.ContainsAny(name, "/\\\x00") {
		return errors.New("startup report requires its private operation directory")
	}

	return nil
}

func writeStartupReport(ctx context.Context, root *os.Root, directory, name string, report any) error {
	var data bytes.Buffer

	// An error of the server or the web view may hold markup; escaped, it would
	// outgrow the limit.
	encoder := json.NewEncoder(&data)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(report); err != nil || data.Len() > 4096 {
		return errors.New("startup report exceeds its byte limit")
	}

	const pending = ".startup-report.tmp"

	file, err := root.OpenFile(pending, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}

	defer func() { _ = file.Close(); _ = root.Remove(pending) }()

	if err := hostfile.Protect(filepath.Join(directory, pending), false); err != nil {
		return err
	}

	if _, err := file.Write(data.Bytes()); err != nil {
		return err
	}

	if err := file.Sync(); err != nil {
		return err
	}

	if err := file.Close(); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	return root.Rename(pending, name)
}

func readStartupReceipt(root *os.Root) (startupReceipt, error) {
	var result startupReceipt

	err := readStartupReport(root, startupReceiptName, &result)

	return result, err
}

func readStartupReport(root *os.Root, name string, result any) error {
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return errors.New("invalid application startup report file")
	}

	data, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil {
		return err
	}

	if len(data) > 4096 {
		return errors.New("startup report exceeds its byte limit")
	}

	return decodeStageJSON(data, result)
}
