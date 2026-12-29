package updatetransport

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const startupTestVersion = "v1.2.3"

func startupFixture(t *testing.T) (string, *os.Root, startupTicket) {
	t.Helper()
	cache := t.TempDir()

	directory := filepath.Join(cache, "stage-fixture")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := writeOperationMarker(directory, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}

	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = root.Close() })

	ticket, err := newStartupTicket(root, directory)
	if err != nil {
		t.Fatal(err)
	}

	return cache, root, ticket
}

func startupEncoded(t *testing.T, ticket startupTicket) string {
	t.Helper()

	data, err := json.Marshal(ticket)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestStartupNoticeBindsOperationAndCompiledVersion(t *testing.T) {
	t.Parallel()
	cache, root, ticket := startupFixture(t)

	notice, err := NewStartupNotice(cache, startupEncoded(t, ticket), startupTestVersion)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := root.Stat(startupReceiptName); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("registration wrote readiness before the frontend loaded")
	}

	if err := notice.Ready(t.Context(), "http://127.0.0.1:8787", true); err != nil {
		t.Fatal(err)
	}

	report, err := awaitStartup(t.Context(), root, ticket, startupTestVersion, nil)
	if err != nil || report.DesktopVersion != startupTestVersion || !report.BackendOwned {
		t.Fatalf("report=%+v error=%v", report, err)
	}

	if _, err := newStartupTicket(root, filepath.Join(cache, ticket.Directory)); err == nil {
		t.Fatal("a completed restart accepted another startup ticket")
	}
}

func TestStartupTicketAndReceiptRejectForeignOrUnboundedState(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"directory escape", "foreign marker", "unknown protocol", "bad token", "ticket exceeds limit", "second JSON", "symlink escape", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cache, _, ticket := startupFixture(t)
			encoded := ""

			switch name {
			case "directory escape":
				ticket.Directory = "../stage-outside"
			case "foreign marker":
				ticket.Operation = strings.Repeat("b", 64)
			case "unknown protocol":
				ticket.Protocol++
			case "bad token":
				ticket.Token = "invalid"
			case "ticket exceeds limit":
				encoded = strings.Repeat("x", 2049)
			case "symlink escape":
				ticket.Directory = "stage-link"

				outside := t.TempDir()
				if err := writeOperationMarker(outside, ticket.Operation); err != nil {
					t.Fatal(err)
				}

				if err := os.Symlink(outside, filepath.Join(cache, ticket.Directory)); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}

			if encoded == "" {
				encoded = startupEncoded(t, ticket)
			}

			if name == "second JSON" {
				encoded += " {}"
			}

			notice, err := NewStartupNotice(cache, encoded, startupTestVersion)
			if err == nil {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				if name == "cancelled" {
					cancel()
				}

				err = notice.Ready(ctx, "http://127.0.0.1:8787", true)
			}

			if err == nil {
				t.Fatal("invalid startup notice accepted")
			}
		})
	}
}

func TestStartupReportRejectsMalformedFiles(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"directory", "large report", "second value", "unknown field"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, root, _ := startupFixture(t)

			var err error

			switch name {
			case "directory":
				err = root.Mkdir(startupReceiptName, 0o700)
			case "large report":
				err = root.WriteFile(startupReceiptName, []byte(strings.Repeat("x", 4097)), 0o600)
			case "unknown field":
				err = root.WriteFile(startupReceiptName, []byte(`{"unexpected":true}`), 0o600)
			default:
				err = root.WriteFile(startupReceiptName, []byte(`{} {}`), 0o600)
			}

			if err != nil {
				t.Fatal(err)
			}

			if _, err := readStartupReceipt(root); err == nil {
				t.Fatal("malformed startup report accepted")
			}
		})
	}
}

// A window that takes minutes to open is not a failed update.
func TestStartupWaitOutlastsASlowWindow(t *testing.T) {
	t.Parallel()

	cache, root, ticket := startupFixture(t)

	synctest.Test(t, func(t *testing.T) {
		notice, err := NewStartupNotice(cache, startupEncoded(t, ticket), startupTestVersion)
		if err != nil {
			t.Fatal(err)
		}

		go func() {
			// The native host met an error it survives.
			notice.Trouble(errors.New("menu icon is missing"))
			time.Sleep(5 * time.Minute)

			if err := notice.Ready(t.Context(), "http://127.0.0.1:8787", true); err != nil {
				t.Error(err)
			}
		}()

		if _, err := awaitStartup(t.Context(), root, ticket, startupTestVersion, nil); err != nil {
			t.Fatalf("slow window=%v", err)
		}
	})
}

func TestStartupWaitEndsUnreportedWithTheMonitoring(t *testing.T) {
	t.Parallel()

	cache, root, ticket := startupFixture(t)

	notice, err := NewStartupNotice(cache, startupEncoded(t, ticket), startupTestVersion)
	if err != nil {
		t.Fatal(err)
	}

	unreported := func(t *testing.T) string {
		t.Helper()

		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Minute)
		defer cancel()

		_, err := awaitStartup(ctx, root, ticket, startupTestVersion, nil)
		if !errors.Is(err, errStartupUnreported) || startupFailure(err).Error() != err.Error() {
			t.Fatalf("unreported window=%v", err)
		}

		return err.Error()
	}

	synctest.Test(t, func(t *testing.T) {
		if got := unreported(t); got != errStartupUnreported.Error() {
			t.Fatalf("silent window=%s", got)
		}

		stopped, stop := context.WithCancel(t.Context())
		stop()

		if _, err := awaitStartup(stopped, root, ticket, startupTestVersion, nil); !errors.Is(err, errStartupUnreported) || err.Error() != errStartupUnreported.Error()+"; the wait was stopped" {
			t.Fatalf("stopped wait=%v", err)
		}

		notice.Trouble(errors.New("the web view process keeps failing"))

		if got := unreported(t); got != errStartupUnreported.Error()+"; it recorded: the web view process keeps failing" {
			t.Fatalf("window without its web view=%s", got)
		}
	})
}

// A report that could not be written leaves the start undecided.
func TestStartupNoticeReportsAfterALostReport(t *testing.T) {
	t.Parallel()

	cache, root, ticket := startupFixture(t)

	notice, err := NewStartupNotice(cache, startupEncoded(t, ticket), startupTestVersion)
	if err != nil {
		t.Fatal(err)
	}

	notice.Failed(errors.New(strings.Repeat("\x01", 1000)))
	notice.Trouble(errors.New("WebView2 runtime is missing"))

	if got := readStartupTrouble(root, ticket); got.Error != "WebView2 runtime is missing" {
		t.Fatalf("recorded trouble=%+v", got)
	}

	markup := strings.Repeat("<", 1000)
	notice.Failed(errors.New(markup))

	if got := readStartupTrouble(root, ticket); got.Error != markup || !got.Shown {
		t.Fatalf("recorded markup=%+v", got)
	}
}

func TestStartupWaitNamesWhyTheWindowDidNotStart(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		report func(*StartupNotice)
		exited error
		closed bool
		want   string
	}{
		{name: "it shows the error of its server", report: func(n *StartupNotice) { n.Failed(errors.New("port 8787 is taken")) }, want: "shows an error instead of the application: port 8787 is taken"},
		{name: "a host error does not hide the shown one", report: func(n *StartupNotice) {
			n.Failed(errors.New("port 8787 is taken"))
			n.Trouble(errors.New("menu icon is missing"))
		}, want: "port 8787 is taken"},
		{name: "the native host ended it", report: func(n *StartupNotice) { n.Trouble(errors.New("WebView2 runtime is missing")) }, exited: errors.New("exit status 1"), closed: true, want: "closed before it was ready (exit status 1): WebView2 runtime is missing"},
		{name: "the cause comes before the fatal error", report: func(n *StartupNotice) {
			n.Trouble(errors.New("WebView2 version: access denied"))
			n.Trouble(errors.New("unable to initialise WebView2"))
			n.Trouble(errors.New("unable to initialise WebView2"))
		}, closed: true, want: "(exit status 0): WebView2 version: access denied; unable to initialise WebView2"},
		{name: "it closed without a word", report: func(*StartupNotice) {}, closed: true, want: "closed before it was ready (exit status 0)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cache, root, ticket := startupFixture(t)

			notice, err := NewStartupNotice(cache, startupEncoded(t, ticket), startupTestVersion)
			if err != nil {
				t.Fatal(err)
			}

			tc.report(notice)

			exited := make(chan error, 1)
			if tc.closed {
				exited <- tc.exited
			}

			_, err = awaitStartup(t.Context(), root, ticket, startupTestVersion, exited)
			if err == nil || errors.Is(err, errStartupUnreported) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("startup=%v, want %q", err, tc.want)
			}
		})
	}
}

// A window that was ready reports nothing later: its operation has ended.
func TestStartupNoticeStaysSilentAfterReadyAndWithoutATicket(t *testing.T) {
	t.Parallel()

	cache, root, ticket := startupFixture(t)

	notice, err := NewStartupNotice(cache, startupEncoded(t, ticket), startupTestVersion)
	if err != nil {
		t.Fatal(err)
	}

	if err := notice.Ready(t.Context(), "http://127.0.0.1:8787", true); err != nil {
		t.Fatal(err)
	}

	notice.Failed(errors.New("the page failed an hour later"))

	if _, err := root.Stat(startupErrorName); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a ready window reported an error: %v", err)
	}

	byHand, err := NewStartupNotice(cache, "", startupTestVersion)
	if err != nil {
		t.Fatal(err)
	}

	if notice.AlreadyOpenExit() != StartupExitAlreadyOpen || byHand.AlreadyOpenExit() != 0 {
		t.Fatalf("already open: updater=%d user=%d", notice.AlreadyOpenExit(), byHand.AlreadyOpenExit())
	}

	byHand.Failed(errors.New("ignored"))
	byHand.Trouble(errors.New("ignored"))

	if err := byHand.Ready(t.Context(), "http://127.0.0.1:8787", true); err != nil {
		t.Fatalf("a window the user opened=%v", err)
	}
}

func TestStartupReceiptRejectsStaleVersionsOwnershipAndURLs(t *testing.T) {
	t.Parallel()
	_, _, ticket := startupFixture(t)
	valid := startupReceipt{Protocol: 1, Operation: ticket.Operation, Token: ticket.Token, DesktopVersion: startupTestVersion, BackendURL: "http://127.0.0.1:8787", BackendOwned: true}

	for _, tc := range []struct {
		name string
		edit func(*startupReceipt)
	}{
		{"foreign operation", func(r *startupReceipt) { r.Operation = strings.Repeat("b", 64) }},
		{"stale token", func(r *startupReceipt) { r.Token = strings.Repeat("b", 64) }},
		{"old protocol", func(r *startupReceipt) { r.Protocol++ }},
		{"another desktop version", func(r *startupReceipt) { r.DesktopVersion = "v0.9.0" }},
		{"reused backend", func(r *startupReceipt) { r.BackendOwned = false }},
		{"remote backend", func(r *startupReceipt) { r.BackendURL = "http://192.0.2.1:8787" }},
		{"credentials", func(r *startupReceipt) { r.BackendURL = "http://user:secret@127.0.0.1:8787" }},
		{"query", func(r *startupReceipt) { r.BackendURL += "?x=1" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := valid
			tc.edit(&r)

			if err := validateStartupReceipt(r, ticket, startupTestVersion); err == nil {
				t.Fatal("invalid startup receipt accepted")
			}
		})
	}
}
