package clix

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"slices"
	"strings"
	"testing"
)

const (
	order    = "order"
	orderSet = "order set"
	musicLs  = "music ls"
)

// shop is a program with one command of each form.
type shop struct {
	ran   string
	words []string
	send  bool
	name  string
	n     int
}

func (s *shop) run(name string, least, most int) func(*shop, context.Context, *Line) error {
	return func(on *shop, _ context.Context, line *Line) error {
		send := line.Bool("send", false, "send it")
		text := line.String("name", "", "its `NAME`")
		n := line.Int("n", 0, "how many")

		words, err := line.Read(least, most)
		if err != nil {
			return err
		}

		on.ran, on.words, on.send, on.name, on.n = name, words, *send, *text, *n

		return nil
	}
}

func (s *shop) commands() []Command[*shop] {
	return []Command[*shop]{
		{Name: "info", Help: "show the shop", Run: s.run("info", 0, 0)},
		{Name: "inform", Help: "tell the customer", Run: s.run("inform", 0, 0)},
		{Name: orderSet, Args: "[-send] [-name NAME] [-n N] ITEM...", Help: "change the order", Run: s.run(orderSet, 1, Any)},
		{Name: order, Args: "[-send]", Help: "show the order", Run: s.run(order, 0, 0)},
		{Name: "order copy", Args: "FROM [TO]", Help: "copy the order", Run: s.run("order copy", 1, 2)},
		{Name: musicLs, Help: "list the music", Run: s.run(musicLs, 0, 0)},
		{Name: "music add", Args: "FILE...", Help: "add music", Run: s.run("music add", 1, Any)},
		{Name: "account login", Args: "[-name USER_NAME]", Help: "sign in", Run: s.run("account login", 0, 0)},
		{Name: "account backup check", Args: "[-n ITEM]", Help: "check the backups", Run: s.run("account backup check", 0, 0)},
	}
}

// dispatch runs one line and returns what the command got.
func dispatch(t *testing.T, args ...string) (got shop, help string, err error) {
	t.Helper()

	var errOut bytes.Buffer

	on := new(shop)
	err = Dispatch(t.Context(), "shop", on.commands(), on, args, NewPrinter(&errOut))

	return *on, errOut.String(), err
}

func TestDispatchFindsTheCommandAndReadsItsLine(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		line string
		want shop
	}{
		{line: "info", want: shop{ran: "info"}},
		{line: order, want: shop{ran: order}},
		{line: "order -send", want: shop{ran: order, send: true}},
		{line: "order set tea", want: shop{ran: orderSet, words: []string{"tea"}}},
		{line: "order set tea -send milk -name Ann", want: shop{ran: orderSet, words: []string{"tea", "milk"}, send: true, name: "Ann"}},
		{line: "order set -n -3 -200 -.5", want: shop{ran: orderSet, words: []string{"-200", "-.5"}, n: -3}},
		{line: "order set --name=-send -", want: shop{ran: orderSet, words: []string{"-"}, name: "-send"}},
		{line: "order set -send=false -- -send -- -h", want: shop{ran: orderSet, words: []string{"-send", "--", "-h"}}},
		{line: "order set -name -- tea", want: shop{ran: orderSet, words: []string{"tea"}, name: "--"}},
		{line: "order copy a", want: shop{ran: "order copy", words: []string{"a"}}},
		{line: "music", want: shop{ran: musicLs}},
		{line: musicLs, want: shop{ran: musicLs}},
	} {
		t.Run(tt.line, func(t *testing.T) {
			t.Parallel()

			got, help, err := dispatch(t, strings.Fields(tt.line)...)
			if err != nil || help != "" {
				t.Fatalf("error=%v help=%q", err, help)
			}

			if got.ran != tt.want.ran || !slices.Equal(got.words, tt.want.words) || got.send != tt.want.send || got.name != tt.want.name || got.n != tt.want.n {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

const (
	orderGroup   = "usage: shop order [-send]\n       shop order set [-send] [-name NAME] [-n N] ITEM...\n       shop order copy FROM [TO]"
	accountGroup = "usage: shop account login [-name USER_NAME]\n       shop account backup check [-n ITEM]"
)

func TestDispatchNamesTheMistake(t *testing.T) {
	t.Parallel()

	const set = "usage: shop order set [-send] [-name NAME] [-n N] ITEM..."

	for _, tt := range []struct{ line, want string }{
		{line: "bogus", want: `no command "bogus"; shop -h lists them`},
		{line: "bogus -h", want: `no command "bogus"; shop -h lists them`},
		{line: "info st", want: "unexpected \"st\"\nusage: shop info"},
		{line: "order st", want: "unexpected \"st\"\n" + orderGroup},
		{line: "order -send st", want: "unexpected \"st\"\n" + orderGroup},
		{line: "order -all", want: "flag provided but not defined: -all\nusage: shop order [-send]"},
		{line: orderSet, want: set},
		{line: "order set -send", want: set},
		{line: "order set -inf", want: "flag provided but not defined: -inf\n" + set},
		{line: "order set -.", want: "flag provided but not defined: -.\n" + set},
		{line: "order set tea -name", want: "flag needs an argument: -name\n" + set},
		{line: "order set tea -n many", want: "invalid value \"many\" for flag -n: parse error\n" + set},
		{line: "order copy a b c", want: "unexpected \"c\"\nusage: shop order copy FROM [TO]"},
		{line: "music play", want: "unexpected \"play\"\nusage: shop music ls\n       shop music add FILE..."},
		{line: "music ls play", want: "unexpected \"play\"\nusage: shop music ls"},
		{line: "account", want: "no command \"account\"\n" + accountGroup},
		{line: "account logn", want: "no command \"account logn\"\n" + accountGroup},
		{line: "account logn -- -h", want: "no command \"account logn -- -h\"\n" + accountGroup},
		{line: "account backup", want: "no command \"account backup\"\n" + accountGroup},
	} {
		t.Run(tt.line, func(t *testing.T) {
			t.Parallel()

			got, help, err := dispatch(t, strings.Fields(tt.line)...)
			if ExitCode(err) != 2 || err.Error() != tt.want || help != "" || got.ran != "" {
				t.Fatalf("exit=%d error=%q help=%q ran=%q", ExitCode(err), err, help, got.ran)
			}
		})
	}
}

func TestDispatchExplainsACommand(t *testing.T) {
	t.Parallel()

	const flags = "  -n int\n    \thow many\n  -name NAME\n    \tits NAME\n  -send\n    \tsend it\n"

	for _, tt := range []struct{ line, want string }{
		{line: "info -h", want: "usage: shop info\n\nshow the shop\n\n" + flags},
		{line: "order set tea --help", want: "usage: shop order set [-send] [-name NAME] [-n N] ITEM...\n\nchange the order\n\n" + flags},
		{line: "order -h", want: "usage: shop order [-send]\n\nshow the order\n\n" + flags + "\nusage: shop order set [-send] [-name NAME] [-n N] ITEM...\n       shop order copy FROM [TO]\n"},
		{line: "account -h", want: accountGroup + "\n"},
		{line: "account backup --help", want: accountGroup + "\n"},
	} {
		t.Run(tt.line, func(t *testing.T) {
			t.Parallel()

			got, help, err := dispatch(t, strings.Fields(tt.line)...)
			if !errors.Is(err, flag.ErrHelp) || ExitCode(err) != 0 || help != tt.want || got.ran != "" {
				t.Fatalf("error=%v ran=%q help=%q", err, got.ran, help)
			}
		})
	}
}

func TestHelpHasEveryCommand(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	PrintHelp(NewPrinter(&out), new(shop).commands())

	want := strings.Join([]string{
		"  info                            show the shop",
		"  inform                          tell the customer",
		"  order set [-send] [-name NAME] [-n N] ITEM...",
		"                                  change the order",
		"  order [-send]                   show the order",
		"  order copy FROM [TO]            copy the order",
		"  music ls                        list the music",
		"  music add FILE...               add music",
		"  account login [-name USER_NAME]",
		"                                  sign in",
		"  account backup check [-n ITEM]  check the backups",
		"",
	}, "\n")
	if out.String() != want {
		t.Fatalf("help:\n%s", &out)
	}
}
