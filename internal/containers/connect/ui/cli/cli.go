// Package cli offers the Garmin Connect account and its sync on the command line.
package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/DevWolk/garminctl/internal/containers/connect"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Manager *watchsession.Manager
	Actions connect.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "cloud login", Args: "[-email EMAIL]", Help: "sign in and enter a verification code when prompted, or use GARMIN_EMAIL and GARMIN_PASSWORD for credentials", Run: (*Commands).login},
		{Name: "cloud mfa", Args: "CODE", Help: "finish a pending sign-in from cloud login", Run: (*Commands).mfa},
		{Name: "cloud status", Help: "show account status", Run: (*Commands).status},
		{Name: "cloud logout", Help: "sign out", Run: (*Commands).logout},
		{Name: "cloud sync", Args: "[-no-upload] [-no-download]", Help: "upload recorded files and download queued items", Run: (*Commands).sync},
		{Name: "cloud messages", Help: "what Garmin Connect has queued for the watch", Run: (*Commands).messages},
		{Name: "cloud settings", Help: "device settings kept by Garmin Connect", Run: (*Commands).settings},
		{Name: "cloud settings set", Args: "K=V...", Help: "save settings in Connect and fetch queued changes", Run: (*Commands).setSettings},
		{Name: "cloud get", Args: "PATH", Help: "call a Connect API", Run: get(false)},
		{Name: "cloud post", Args: "PATH [BODY]", Help: "send JSON to a Connect API", Run: post(false)},
		{Name: "cloud get1", Args: "URL", Help: "cloud get with OAuth1", Run: get(true)},
		{Name: "cloud post1", Args: "URL [BODY]", Help: "cloud post with OAuth1", Run: post(true)},
	}
}

func (c *Commands) logout(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	if err := c.Actions.Logout.Run(ctx); err != nil {
		return err
	}

	c.Out.Println("signed out")

	return nil
}

func (c *Commands) mfa(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	return c.finishLogin(ctx, words[0])
}

func (c *Commands) login(ctx context.Context, line *clix.Line) error {
	email := line.String("email", os.Getenv("GARMIN_EMAIL"), "`EMAIL` of the Garmin account")

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	if *email == "" {
		*email = c.prompt("Garmin account email: ")
	}

	password := os.Getenv("GARMIN_PASSWORD")
	if password == "" {
		var err error

		password, err = c.promptPassword()
		if err != nil {
			return err
		}
	}

	res, err := c.Actions.Login.Run(ctx, *email, password)
	if err != nil {
		return err
	}

	if res.NeedsMFA {
		return c.verify(ctx, res.MFAMethod)
	}

	c.Out.Println("signed in as", c.Actions.Account.Run().Email)

	return nil
}

func (c *Commands) finishLogin(ctx context.Context, code string) error {
	if err := c.Actions.VerifyCode.Run(ctx, code); err != nil {
		return err
	}

	c.Out.Println("signed in as", c.Actions.Account.Run().Email)

	return nil
}

func (c *Commands) verify(ctx context.Context, method string) error {
	code := ""

	if term.IsTerminal(int(os.Stdin.Fd())) {
		c.ErrOut.Printf("Garmin sent a verification code by %s. Enter it: ", method)

		var err error

		code, err = readVerificationCode(ctx, os.Stdin)
		if err != nil {
			return err
		}
	}

	if code == "" {
		c.Out.Printf("MFA code required (sent by %s); run: garminctl cloud mfa CODE\n", method)
		return nil
	}

	return c.finishLogin(ctx, code)
}

func readVerificationCode(ctx context.Context, input io.ReadCloser) (string, error) {
	type answer struct {
		line string
		err  error
	}

	answers := make(chan answer, 1)

	go func() {
		line, err := bufio.NewReader(input).ReadString('\n')
		answers <- answer{line: strings.TrimSpace(line), err: err}
	}()

	select {
	case result := <-answers:
		if result.err != nil && !errors.Is(result.err, io.EOF) {
			return "", result.err
		}

		return result.line, nil
	case <-ctx.Done():
		// Cancellation ends this CLI invocation, which owns its input handle.
		// Closing a terminal does not interrupt a pending read, so the reader
		// is left to end with the process.
		_ = input.Close()

		return "", ctx.Err()
	}
}

// prompt reads one trimmed line from stdin.
func (c *Commands) prompt(label string) string {
	c.ErrOut.Print(label)

	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')

	return strings.TrimSpace(line)
}

// promptPassword reads a password without echo on a terminal.
func (c *Commands) promptPassword() (string, error) {
	c.ErrOut.Print("Password: ")

	if !term.IsTerminal(int(os.Stdin.Fd())) {
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		return strings.TrimRight(line, "\r\n"), nil
	}

	b, err := term.ReadPassword(int(os.Stdin.Fd()))

	c.ErrOut.Println()

	if err != nil {
		return "", err
	}

	return string(b), nil
}

// get and post use bearer authentication, or OAuth1.
func get(oauth1 bool) func(*Commands, context.Context, *clix.Line) error {
	return func(c *Commands, ctx context.Context, line *clix.Line) error {
		words, err := line.Read(1, 1)
		if err != nil {
			return err
		}

		return c.request(ctx, connect.Request{Method: http.MethodGet, URL: words[0], OAuth1: oauth1})
	}
}

func post(oauth1 bool) func(*Commands, context.Context, *clix.Line) error {
	return func(c *Commands, ctx context.Context, line *clix.Line) error {
		words, err := line.Read(1, 2)
		if err != nil {
			return err
		}

		request := connect.Request{Method: http.MethodPost, URL: words[0], ContentType: "application/json", OAuth1: oauth1}
		if len(words) > 1 {
			request.Body = []byte(words[1])
		}

		return c.request(ctx, request)
	}
}

func (c *Commands) request(ctx context.Context, request connect.Request) error {
	st, b, err := c.Actions.Request.Run(ctx, request)
	if err != nil {
		return err
	}

	c.Out.Printf("HTTP %d\n", st)

	var pretty bytes.Buffer
	if json.Indent(&pretty, b, "", " ") == nil {
		b = pretty.Bytes()
	}

	if _, err := c.Out.Write(b); err != nil {
		return err
	}

	c.Out.Println()

	return nil
}

func (c *Commands) status(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	st, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*connect.CloudStatus, error) {
		return c.Actions.Status.Run(ctx, sess), nil
	})
	if err != nil {
		return err
	}

	if !c.JSON && !st.LoggedIn && st.Error != "" {
		return fmt.Errorf("garmin connect: %s", st.Error)
	}

	return c.Print(st, func() { c.printStatus(st) })
}

func (c *Commands) printStatus(st *connect.CloudStatus) {
	if !st.LoggedIn {
		c.Out.Println("not signed in (garminctl cloud login)")
		return
	}

	name := st.Email
	if st.Profile != nil && st.Profile.Name != "" {
		name = st.Profile.Name + " <" + st.Email + ">"
	}

	c.Out.Println("signed in as", name)

	if st.Registered {
		c.Out.Printf("watch registered on the account as %q\n", st.DeviceName)
	} else {
		c.Out.Println("watch is not registered on this account")
	}

	if st.Error != "" {
		c.Out.Println("warning:", st.Error)
	}
}

// sync waits for one sync, which borrows the watch itself, step by step.
func (c *Commands) sync(ctx context.Context, line *clix.Line) error {
	noUp := line.Bool("no-upload", false, "skip uploading recorded files")
	noDown := line.Bool("no-download", false, "skip pulling queued messages")

	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	epoch, err := c.Manager.Connect(ctx)
	if err != nil {
		return err
	}

	progress := func(text string) {
		if !c.JSON {
			c.Out.Println(" ", text)
		}
	}

	job, err := c.Actions.StartSync.Run(ctx, connect.SyncOptions{Upload: !*noUp, Download: !*noDown, Epoch: epoch}, progress)
	if err != nil {
		return err
	}

	res, err := job.Wait(ctx)
	if err != nil {
		return err
	}

	return c.reportSync(res)
}

// reportSync prints the counts and fails when something was not synced.
func (c *Commands) reportSync(res *connect.SyncResult) error {
	if c.JSON {
		return errors.Join(clix.PrintJSON(c.Out, res), syncFailure(res))
	}

	if res.Upload != nil {
		c.Out.Printf("uploaded %d, already in Connect %d, failed %d, unchanged %d\n", res.Upload.Uploaded, res.Upload.Duplicate, res.Upload.Failed, res.Upload.Skipped)
	}

	written, _ := connect.Written(res.Pulled)
	c.Out.Printf("pulled %d item(s) from Connect\n", written)

	return syncFailure(res)
}

// syncFailure joins what a sync could not do, so the command exits non-zero.
func syncFailure(res *connect.SyncResult) error {
	var errs []error

	if res.Upload != nil && res.Upload.Failed > 0 {
		errs = append(errs, fmt.Errorf("%d upload(s) failed", res.Upload.Failed))
	}

	for _, p := range res.Pulled {
		if p.Error != "" {
			errs = append(errs, fmt.Errorf("%s (%s) not written: %s", p.Name, p.Type, p.Error))
		}
	}

	for _, e := range res.Errors {
		errs = append(errs, errors.New(e))
	}

	return errors.Join(errs...)
}

func (c *Commands) messages(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	msgs, err := c.Manager.Use(ctx, c.Actions.Messages.Run)
	if err != nil {
		return err
	}

	return c.Print(msgs, func() {
		if len(msgs) == 0 {
			c.Out.Println("nothing queued")
		}

		for _, m := range msgs {
			c.Out.Printf("%-10d %-18s %-8s %s\n", m.MessageID, m.MessageType, m.MessageStatus, m.MetaData.MessageName)
		}
	})
}

func (c *Commands) settings(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	items, err := c.Manager.Use(ctx, c.Actions.Settings.Run)
	if err != nil {
		return err
	}

	return c.Print(items, func() {
		for _, it := range items {
			v, _ := json.Marshal(it.Value)
			c.Out.Printf("%-28s %s\n", it.Key, v)
		}
	})
}

func (c *Commands) setSettings(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, clix.Any)
	if err != nil {
		return err
	}

	changes, err := clix.Pairs(words, clix.ParseScalar)
	if err != nil {
		return err
	}

	res, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*connect.CloudApplyResult, error) {
		return c.Actions.ApplySettings.Run(ctx, sess, changes)
	})
	if err != nil {
		return err
	}

	return c.Print(res, func() { c.Out.Println(res.Note) })
}
