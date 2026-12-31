package clix

import (
	"errors"
	"flag"
	"io"
	"slices"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// Any is the count of words of a command that takes as many as there are.
const Any = -1

// Line is what a person wrote after the name of a command. The command declares
// its flags on it and then calls Read.
type Line struct {
	flag.FlagSet

	usage, help string
	near        []string // the usage of this command and of those whose name goes on from the same words
	written     []string
	errOut      *Printer
}

func newLine(usage, help string, written []string, errOut *Printer) *Line {
	l := &Line{usage: usage, help: help, written: written, errOut: errOut}
	l.Init(usage, flag.ContinueOnError)
	l.SetOutput(io.Discard) // a mistake comes back as an error, and Read prints the help itself
	l.Usage = func() {}

	return l
}

// Read sets the flags and returns the words. Flags may stand before, between and
// after the words; "--" ends them, and a negative number is a word. A flag that is
// unknown or wrong, fewer than least words and more than most are refused as invalid.
// -h prints the help of the command and returns flag.ErrHelp.
func (l *Line) Read(least, most int) ([]string, error) {
	err := l.Parse(l.flagsFirst())

	switch {
	case errors.Is(err, flag.ErrHelp):
		l.printHelp()
		return nil, err
	case err != nil:
		return nil, refusal.Invalidf("%v\n%s", err, usageText(l.usage))
	}

	words := l.Args()

	switch {
	case len(words) < least:
		return nil, refusal.Invalidf("%s", usageText(l.usage))
	case most != Any && len(words) > most:
		// After "settings" it is most often a misspelled "settings set".
		return nil, refusal.Invalidf("unexpected %q\n%s", words[most], usageText(append([]string{l.usage}, l.others()...)...))
	}

	return words, nil
}

func (l *Line) others() []string {
	return slices.DeleteFunc(slices.Clone(l.near), func(usage string) bool { return usage == l.usage })
}

func (l *Line) printHelp() {
	l.errOut.Printf("%s\n\n%s\n", usageText(l.usage), l.help)

	flags := false

	l.VisitAll(func(*flag.Flag) { flags = true })

	if flags {
		l.errOut.Println()
		l.SetOutput(l.errOut)
		l.PrintDefaults()
	}

	if others := l.others(); len(others) > 0 {
		l.errOut.Printf("\n%s\n", usageText(others...))
	}
}

// flagsFirst brings the flags to the front, which is where Parse looks for them,
// and marks the words behind them as words.
func (l *Line) flagsFirst() []string {
	var flags, words []string

	for i := 0; i < len(l.written); i++ {
		arg := l.written[i]
		if arg == "--" {
			words = append(words, l.written[i+1:]...)
			break
		}

		if !isFlag(arg) {
			words = append(words, arg)
			continue
		}

		flags = append(flags, arg)

		if l.takesValue(arg) {
			if i+1 == len(l.written) {
				return flags // Parse names the flag whose value is missing
			}

			i++
			flags = append(flags, l.written[i])
		}
	}

	return slices.Concat(flags, []string{"--"}, words)
}

// isFlag tells a flag from a word: from "-", which often stands for standard
// input, and from a negative number such as "-5" or "-.5".
func isFlag(arg string) bool {
	name, dashed := strings.CutPrefix(arg, "-")
	if !dashed || name == "" {
		return false
	}

	first := strings.TrimPrefix(name, ".")

	return first == "" || first[0] < '0' || first[0] > '9'
}

// takesValue reports a known flag whose value is the next argument.
func (l *Line) takesValue(arg string) bool {
	known := l.Lookup(strings.TrimLeft(arg, "-"))
	if known == nil {
		return false
	}

	toggle, ok := known.Value.(interface{ IsBoolFlag() bool })

	return !ok || !toggle.IsBoolFlag()
}
