// Package wpd reaches MTP devices through a PowerShell process that hosts a
// small C# helper on top of the Windows Portable Devices COM API. It works
// from Windows and from WSL (through powershell.exe interop).
package wpd

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/device/ptp"
	"github.com/DevWolk/garminctl/internal/ship/hostexec"
	"github.com/DevWolk/garminctl/internal/ship/paths"
)

//go:embed wpd.ps1
var script string

// Bridge is a running PowerShell bridge process.
type Bridge struct {
	stdin       io.WriteCloser
	stdout      io.ReadCloser
	stderr      *bridgeDiagnostics
	kill        func() error
	mu          sync.Mutex
	nextID      int
	closed      atomic.Bool
	stopOnce    sync.Once
	closeOnce   sync.Once
	stop        chan struct{}
	responses   chan response
	readerDone  chan struct{}
	processDone chan struct{}
	readErr     error // published by closing responses
	waitErr     error // published by closing processDone
	closeErr    error // published by closeOnce
}

type response struct {
	ID    int    `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error"`
	// NotFound marks the bridge's own finding that the path does not exist.
	NotFound bool           `json:"notFound"`
	Ready    bool           `json:"ready"`
	Devices  []device.Info  `json:"devices"`
	Entries  []device.Entry `json:"entries"`
	Entry    *device.Entry  `json:"entry"`
	B64      string         `json:"b64"`
	Code     uint32         `json:"code"`
	Params   []uint32       `json:"params"`
	Object   string         `json:"objectId"`
	Storage  string         `json:"storage"`
}

// Available reports whether the bridge can run on this host.
func Available() bool { return hostexec.PowerShellPath() != "" }

// scriptPath writes the bridge script where PowerShell can read it and
// returns that path in Windows form. It lives in the user's own cache
// directory, created 0700: a shared temp directory would let another local
// account plant a symlink or swap the script between our write and
// PowerShell reading it. os.Root refuses a symlink pointing out of the
// directory, so the script is only ever written where we expect it.
func scriptPath(ctx context.Context) (string, error) {
	dir := paths.Cache()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()

	const name = "wpd.ps1"

	cur, err := root.ReadFile(name)
	if err != nil || string(cur) != script {
		if err := root.WriteFile(name, []byte(script), 0o600); err != nil {
			return "", err
		}
	}

	p := filepath.Join(dir, name)

	if runtime.GOOS == "windows" {
		return p, nil
	}

	out, err := exec.CommandContext(ctx, "wslpath", "-w", p).Output() //nolint:gosec // argv is fixed; p is our script path
	if err != nil {
		return "", fmt.Errorf("wslpath: %w", err)
	}

	return strings.TrimSpace(string(out)), nil
}

// startLimit bounds the start of a bridge, a second attempt included.
const startLimit = time.Minute

// Start launches the bridge process and waits for it to be ready.
func Start(ctx context.Context) (*Bridge, error) {
	ps := hostexec.PowerShellPath()
	if ps == "" {
		return nil, errors.New("powershell.exe not found; the MTP bridge needs Windows or WSL")
	}

	sp, err := scriptPath(ctx)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()

	return startTwice(ctx, func() *exec.Cmd { return scriptCommand(ctx, ps, sp) })
}

// scriptCommand runs the script at sp. The bridge outlives ctx, which only bounds its
// start; Close stops it.
func scriptCommand(ctx context.Context, ps, sp string) *exec.Cmd {
	//nolint:gosec // argv is fixed: ps is powershell.exe as found by PowerShellPath, sp our script file
	cmd := exec.CommandContext(context.WithoutCancel(ctx), ps, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-ExecutionPolicy", "Bypass", "-File", sp)
	hostexec.HideConsole(cmd)

	return cmd
}

// startTwice gives a bridge that did not start a second chance: short of memory, WSL
// gives up on a Windows program after ten seconds, and the next one starts.
func startTwice(ctx context.Context, command func() *exec.Cmd) (*Bridge, error) {
	b, err := startReady(ctx, command())
	if err != nil && ctx.Err() == nil {
		b, err = startReady(ctx, command())
	}

	if err != nil {
		return nil, fmt.Errorf("the Windows bridge did not start: %w", err)
	}

	return b, nil
}

// startReady starts a bridge and waits until it says that it is ready.
func startReady(ctx context.Context, cmd *exec.Cmd) (*Bridge, error) {
	b, err := startBridge(cmd)
	if err != nil {
		return nil, err
	}

	resp, err := b.readResponse(ctx)
	if err == nil && (!resp.Ready || !resp.OK || resp.ID != 0) {
		err = errors.New("bridge did not report ready")
	}

	if err != nil {
		return nil, b.end(cmp.Or(ctx.Err(), err))
	}

	return b, nil
}

func asciiJSON(v any) ([]byte, error) {
	data, err := json.Marshal(v)

	for i := 0; i < len(data); {
		if data[i] < utf8.RuneSelf {
			i++
			continue
		}

		r, size := utf8.DecodeRune(data[i:])

		var escaped []byte
		for _, unit := range utf16.Encode([]rune{r}) {
			escaped = fmt.Appendf(escaped, `\u%04x`, unit)
		}

		data = slices.Replace(data, i, i+size, escaped...)
		i += len(escaped)
	}

	return data, err
}

// While another program moves a file to or from the watch, Windows refuses every other
// request: for 2.5 seconds with a file of 20 MB. busyLimit lets one of 150 MB pass and ends
// before the 30 seconds after which the page takes a watch that does not answer for lost.
const (
	busyPause = 100 * time.Millisecond
	busyLimit = 20 * time.Second
)

// call sends one request and waits for its response. Windows refuses a request to a busy
// watch at its first step, before the watch sees it, so call asks again until it is free.
func (b *Bridge) call(ctx context.Context, req map[string]any) (*response, error) {
	for limit := time.Now().Add(busyLimit); ; {
		resp, err := b.ask(ctx, req)
		if !errors.Is(err, device.ErrBusy) || !time.Now().Before(limit) {
			return resp, err
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("%w: %w", ctx.Err(), err)
		case <-time.After(busyPause):
		}
	}
}

// ask sends one request once.
func (b *Bridge) ask(ctx context.Context, req map[string]any) (*response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := validateRequestPath(req); err != nil {
		return nil, err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if b.closed.Load() {
		return nil, fmt.Errorf("%w: bridge closed", device.ErrDisconnected)
	}

	b.nextID++
	req["id"] = b.nextID

	data, err := asciiJSON(req)
	if err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if b.closed.Load() {
		return nil, fmt.Errorf("%w: bridge closed", device.ErrDisconnected)
	}

	ctx, cancel := device.Lingering(ctx)
	defer cancel()

	// Admission arms cancellation for blocked pipe writes as well as reads.
	// abort does not take mu, which is held throughout this exchange. Once the
	// reply has arrived the operation is complete and cancellation no longer
	// aborts the bridge.
	const (
		running = iota
		replied
		aborted
	)

	var state atomic.Int32

	stop := context.AfterFunc(ctx, func() {
		if state.CompareAndSwap(running, aborted) {
			b.abort()
		}
	})
	defer func() {
		if !stop() && state.Load() != replied {
			// Finish an already scheduled abort before releasing the call lock.
			b.abort()
		}
	}()

	resp, err := b.exchange(ctx, append(data, '\n'), func() { state.CompareAndSwap(running, replied) })
	if err != nil || resp.OK {
		return resp, err
	}

	err = remoteError(req, resp)
	if errors.Is(err, device.ErrDisconnected) {
		return nil, b.fail(err)
	}

	return nil, err
}

// exchange runs with mu held and the caller's cancellation hook armed. It calls
// settle once the bridge has answered this request.
func (b *Bridge) exchange(ctx context.Context, data []byte, settle func()) (*response, error) {
	n, err := b.stdin.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}

	if err != nil {
		return nil, b.fail(cmp.Or(ctx.Err(), fmt.Errorf("bridge write: %w", err)))
	}

	resp, err := b.readResponse(ctx)
	if err != nil {
		return nil, b.fail(cmp.Or(ctx.Err(), err))
	}

	if resp.ID != b.nextID || resp.Ready {
		return nil, b.fail(cmp.Or(ctx.Err(), errors.New("bridge response ID does not match request")))
	}

	// The reply settles the outcome even if ctx ends now: reporting a completed
	// write as failed would make a retry duplicate it.
	settle()

	return resp, nil
}

// remoteError classifies a failed bridge reply and names the request, because Windows
// does not. Absence comes only from the bridge's flag: other failures can mention "not
// found" in their text. The text is then what is absent, the file or a folder before it.
func remoteError(req map[string]any, resp *response) error {
	message, operation := resp.Error, fmt.Sprint(req["op"])

	err := errors.New(message)
	if strings.Contains(message, "0x800700AA") || strings.Contains(message, "0x80070964") {
		return fmt.Errorf("%w: %w", device.ErrBusy, err)
	}

	if staleHRESULT(message) {
		return fmt.Errorf("%w: %w", device.ErrDisconnected, err)
	}

	if resp.NotFound {
		return device.Named(operation, message, device.ErrNotFound)
	}

	if isStale(err) {
		return fmt.Errorf("%w: %w", device.ErrDisconnected, err)
	}

	if path, _ := req["path"].(string); path != "" {
		return device.Named(operation, path, err)
	}

	return err
}

func validateRequestPath(req map[string]any) error {
	path, _ := req["path"].(string)
	if slices.Contains(strings.Split(strings.ReplaceAll(path, "\\", "/"), "/"), "..") {
		return fmt.Errorf("%w: invalid watch path", device.ErrInvalidArgument)
	}

	return nil
}

// Devices lists the portable devices Windows currently sees.
func Devices(ctx context.Context) ([]device.Info, error) {
	b, err := Start(ctx)
	if err != nil {
		return nil, err
	}

	list, err := b.devices(ctx)
	if err != nil {
		return nil, errors.Join(err, b.Close())
	}

	return list, b.Close()
}

// devices asks the bridge which portable devices Windows sees.
func (b *Bridge) devices(ctx context.Context) ([]device.Info, error) {
	resp, err := b.call(ctx, map[string]any{"op": "devices"})
	if err != nil {
		return nil, err
	}

	return trimInfo(resp.Devices), nil
}

// trimInfo removes padding from device names and manufacturers. IDs retain
// their original bytes for exact -device matching.
func trimInfo(list []device.Info) []device.Info {
	for i := range list {
		d := &list[i]
		d.Name, d.Manufacturer, d.Description = strings.TrimSpace(d.Name), strings.TrimSpace(d.Manufacturer), strings.TrimSpace(d.Description)
	}

	return list
}

// Device is an opened MTP device. It ends with its bridge: a lost watch needs a
// new one from the Host.
type Device struct {
	bridge *Bridge
	info   device.Info
}

var (
	_ device.Device  = (*Device)(nil)
	_ device.Aborter = (*Device)(nil)
)

// pick chooses the device to open from what Windows lists. An explicit id
// must match exactly. An empty id takes the first Garmin device, recognised
// by its manufacturer or by USB vendor 091E in the device path. No other
// device qualifies: Windows lists phones and USB drives through the same
// API, and a USB drive must not be taken for the watch.
func pick(devices []device.Info, id string) (device.Info, error) {
	if len(devices) == 0 {
		return device.Info{}, errors.New("no portable device connected; plug the watch in over USB")
	}

	for _, d := range devices {
		if matches(d, id) {
			return d, nil
		}
	}

	if id != "" {
		return device.Info{}, fmt.Errorf("device %q not found among %d portable devices", id, len(devices))
	}

	names := make([]string, 0, len(devices))
	for _, d := range devices {
		names = append(names, describe(d))
	}

	return device.Info{}, fmt.Errorf("no Garmin device among %d portable device(s): %s", len(devices), strings.Join(names, ", "))
}

func matches(d device.Info, id string) bool {
	if id != "" {
		return d.ID == id
	}

	return strings.EqualFold(d.Manufacturer, "Garmin") || strings.Contains(strings.ToLower(d.ID), "vid_091e")
}

func describe(d device.Info) string {
	if d.Manufacturer == "" {
		return d.Name
	}

	return d.Name + " (" + d.Manufacturer + ")"
}

// Info implements device.Device.
func (d *Device) Info() device.Info { return d.info }

// isStale reports errors that mean the device object is gone: the watch was
// unplugged (Windows shuts the object down) or the bridge process died.
func isStale(err error) bool {
	if err == nil || errors.Is(err, device.ErrNotFound) || errors.Is(err, device.ErrBusy) {
		return false
	}

	if errors.Is(err, device.ErrDisconnected) {
		return true
	}

	m := err.Error()

	return staleHRESULT(m) || strings.Contains(m, "Shutdown was already called") || strings.Contains(m, "is not connected")
}

// staleHRESULT knows what Windows answers once the watch is gone. In the middle of a
// write that is also "no such device" (0x800701B1) or "aborted" (0x800703E3).
func staleHRESULT(message string) bool {
	message = strings.ToUpper(message)
	for _, code := range []string{"0X802A0002", "0X8007048F", "0X800706BA", "0X8007001F", "0X800701B1", "0X800703E3"} {
		if strings.Contains(message, code) {
			return true
		}
	}

	return false
}

// Abort interrupts a request without waiting for it.
func (d *Device) Abort() { d.bridge.abort() }

// pathReq is a bridge request that names a path on the watch.
func pathReq(op, path string) map[string]any {
	return map[string]any{"op": op, "path": path}
}

// List implements device.Device.
func (d *Device) List(ctx context.Context, path string) ([]device.Entry, error) {
	resp, err := d.bridge.call(ctx, pathReq("list", path))
	if err != nil {
		return nil, err
	}

	// The device names its own objects. A name with a separator or a dot
	// entry would steer a caller (backup, the web UI) outside the folder it
	// asked for, so such entries are dropped.
	entries := make([]device.Entry, 0, len(resp.Entries))
	for _, e := range resp.Entries {
		if ptp.ValidName(e.Name) {
			entries = append(entries, e)
		}
	}

	return entries, nil
}

// Stat implements device.Device.
func (d *Device) Stat(ctx context.Context, path string) (device.Entry, error) {
	resp, err := d.bridge.call(ctx, pathReq("stat", path))
	if err != nil {
		return device.Entry{}, err
	}

	if resp.Entry == nil {
		return device.Entry{}, device.ErrNotFound
	}

	return *resp.Entry, nil
}

// Read implements device.Device.
func (d *Device) Read(ctx context.Context, path string) ([]byte, error) {
	resp, err := d.bridge.call(ctx, pathReq("read", path))
	if err != nil {
		return nil, err
	}

	return base64.StdEncoding.DecodeString(resp.B64)
}

// Write implements device.Device. The bridge deletes an existing file before
// it creates the new one inside this single request, so once admitted the
// request runs without the caller's cancellation, bounded by its own timeout.
// Abort still interrupts it. That holds for the wait for a busy watch, too: Windows may
// have refused the second half of the request, with the old file gone.
func (d *Device) Write(ctx context.Context, path string, data []byte) error {
	ctx, cancel, err := device.Detached(ctx, len(data))
	if err != nil {
		return err
	}
	defer cancel()

	req := pathReq("write", path)
	req["b64"] = base64.StdEncoding.EncodeToString(data)

	_, err = d.bridge.call(ctx, req)

	return err
}

// Delete implements device.Device.
func (d *Device) Delete(ctx context.Context, path string) error {
	_, err := d.bridge.call(ctx, pathReq("delete", path))
	return err
}

// Mkdir implements device.Device.
func (d *Device) Mkdir(ctx context.Context, path string) error {
	_, err := d.bridge.call(ctx, pathReq("mkdir", path))
	return err
}

// Close implements device.Device.
func (d *Device) Close() error { return d.bridge.Close() }
