package updatetransport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DevWolk/garminctl/internal/ship/mcpx"
)

func TestRestartValidatesRealHeadlessChildAndMCP(t *testing.T) {
	const old, current = "v0.9.0", startupTestVersion

	for _, tc := range []struct {
		name                       string
		cli, desktop, backend, mcp string
		exit                       string
		late                       bool // the monitoring ends while the server is checked
		want                       string
	}{
		{name: "ready", cli: current, desktop: current, backend: current, mcp: current},
		{name: "mixed CLI", cli: old, desktop: current, backend: current, mcp: current, want: "installed CLI version does not match"},
		{name: "mixed desktop", cli: current, desktop: old, backend: current, mcp: current, want: "the restarted window runs v0.9.0"},
		{name: "mixed backend", cli: current, desktop: current, backend: old, mcp: current, want: "restarted backend version"},
		{name: "MCP failure", cli: current, desktop: current, backend: current, mcp: old, want: "restarted MCP server version"},
		{name: "another copy open", cli: current, desktop: current, backend: current, mcp: current, exit: strconv.Itoa(StartupExitAlreadyOpen), want: "another copy of garminctl was open"},
		{name: "crashed", cli: current, desktop: current, backend: current, mcp: current, exit: "2", want: "closed before it was ready (exit status 2)"},
		{name: "server checked late", cli: current, desktop: current, backend: current, mcp: current, late: true, want: "ran out before its server was checked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cache, _, ticket := startupFixture(t)

			ctx, expire := context.WithCancel(t.Context())
			t.Cleanup(expire)

			if !tc.late {
				expire = nil
			}

			t.Setenv("GARMINCTL_TEST_STARTUP_PROCESS", "1")
			t.Setenv("GARMINCTL_TEST_STARTUP_CACHE", cache)
			t.Setenv("GARMINCTL_TEST_STARTUP_BACKEND", restartedServer(t, tc.backend, tc.mcp, expire))
			t.Setenv("GARMINCTL_TEST_STARTUP_VERSION", tc.desktop)
			t.Setenv("GARMINCTL_TEST_STARTUP_CLI_VERSION", tc.cli)
			t.Setenv("GARMINCTL_TEST_STARTUP_EXIT", tc.exit)

			err := restartInstalledDesktop(ctx, installedTestPrograms(t), startupTestVersion, filepath.Join(cache, ticket.Directory), mcpx.ProbeServer)
			if (err == nil) != (tc.want == "") || (err != nil && !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("restart validation=%v, want %q", err, tc.want)
			}

			if errors.Is(err, errStartupUnconfirmed) != tc.late {
				t.Fatalf("unconfirmed restart=%v", err)
			}
		})
	}
}

// installedTestPrograms installs this test binary as the CLI and the window.
func installedTestPrograms(t *testing.T) InstallOptions {
	t.Helper()

	source, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	options := InstallOptions{CLI: filepath.Join(root, "garminctl"), Desktop: filepath.Join(root, "garmin-desktop")}

	if runtime.GOOS == platformWindows {
		suffix := filepath.Ext(source)
		options.CLI += suffix
		options.Desktop += suffix
	}

	for _, target := range []string{options.CLI, options.Desktop} {
		if err := copyStageCLI(t.Context(), source, target); err != nil {
			t.Fatal(err)
		}
	}

	return options
}

// restartedServer answers as the server of the restarted window does. With expire
// it ends the monitoring instead of answering.
func restartedServer(t *testing.T, version, mcpVersion string, expire func()) string {
	t.Helper()

	protocol := mcp.NewServer(&mcp.Implementation{Name: "garminctl", Version: mcpVersion}, nil)
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return protocol }, &mcp.StreamableHTTPOptions{JSONResponse: true}))
	mux.HandleFunc("/api/server", func(w http.ResponseWriter, r *http.Request) {
		if expire != nil {
			expire()
			<-r.Context().Done()

			return
		}

		_, _ = w.Write([]byte(`{"application":"garminctl","desktopAPI":"1","version":"` + version + `","source":"root:/dump"}`))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return server.URL
}

// Relative restart arguments such as -root DIR keep their meaning only in the
// directory the application was started from.
func TestRestartedDesktopKeepsTheOriginalWorkingDirectory(t *testing.T) {
	t.Parallel()

	installation, original := t.TempDir(), t.TempDir()
	options := InstallOptions{Desktop: filepath.Join(installation, "garmin-desktop"), Args: []string{"-root", "dump"}, Dir: original}

	command := desktopCommand(options, "ticket")
	if command.Dir != original || command.Path != options.Desktop || len(command.Args) != 3 || command.Args[2] != "dump" {
		t.Fatalf("restart command dir=%q path=%q args=%v", command.Dir, command.Path, command.Args)
	}

	for _, unusable := range []string{"", filepath.Join(original, "removed"), options.Desktop} {
		options.Dir = unusable
		if got := desktopCommand(options, "ticket").Dir; got != installation {
			t.Fatalf("working directory for %q=%q, want the installation directory", unusable, got)
		}
	}
}

func TestRestartedDesktopReceivesOnlyItsOwnStartupTicket(t *testing.T) {
	t.Setenv(StartupEnvironment, "ticket of an earlier restart")

	command := desktopCommand(InstallOptions{Desktop: filepath.Join(t.TempDir(), "garmin-desktop")}, "ticket")

	var tickets []string

	for _, entry := range command.Env {
		if value, ok := strings.CutPrefix(entry, StartupEnvironment+"="); ok {
			tickets = append(tickets, value)
		}
	}

	if len(tickets) != 1 || tickets[0] != "ticket" {
		t.Fatalf("startup tickets=%v", tickets)
	}
}
