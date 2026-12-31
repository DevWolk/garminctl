package clix

import (
	"context"
	"flag"
	"slices"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// Command is one command of a program: what a person writes and what it does. The
// dispatch, the help and the errors all come from the table of commands.
type Command[T any] struct {
	Name string // the words that choose it, such as "settings set"
	Args string // its flags and words as the help shows them, such as "[-dry-run] M.F=V..."
	Help string // what it does, in one line
	Run  func(on T, ctx context.Context, line *Line) error
}

// Dispatch runs the command that args begin with; there is at least one. The
// longest name wins, so "settings set" is not "settings" with a word, and a group
// without a command of that name lists: "music" is "music ls". A command reads its
// line before anything else, so a mistake or -h costs nothing.
func Dispatch[T any](ctx context.Context, program string, commands []Command[T], on T, args []string, errOut *Printer) error {
	command, words := find(commands, args)
	if words == 0 {
		if list, found := find(commands, []string{args[0], "ls"}); found > 0 {
			command, words = list, 1
		}
	}

	if words == 0 {
		return noCommand(program, usages(program, commands, args[0]), args, errOut)
	}

	line := newLine(usage(program, command), command.Help, args[words:], errOut)
	line.near = usages(program, commands, strings.Join(args[:words], " "))

	return command.Run(on, ctx, line)
}

// noCommand answers args that begin with no command; group are the commands that
// begin with the first of them.
func noCommand(program string, group, args []string, errOut *Printer) error {
	help := func(arg string) bool { return slices.Contains([]string{"-h", "--h", "-help", "--help"}, arg) }

	switch {
	case len(group) == 0:
		return refusal.Invalidf("no command %q; %s -h lists them", args[0], program)
	case slices.ContainsFunc(beforeWords(args), help):
		errOut.Println(usageText(group...))
		return flag.ErrHelp
	default:
		return refusal.Invalidf("no command %q\n%s", strings.Join(args, " "), usageText(group...))
	}
}

// beforeWords returns the args before "--", behind which nothing is a flag.
func beforeWords(args []string) []string {
	if end := slices.Index(args, "--"); end >= 0 {
		return args[:end]
	}

	return args
}

// find returns the command whose name is the longest beginning of args, and how
// many words that is.
func find[T any](commands []Command[T], args []string) (found Command[T], words int) {
	for _, command := range commands {
		name := strings.Fields(command.Name)
		if len(name) > words && len(name) <= len(args) && slices.Equal(name, args[:len(name)]) {
			found, words = command, len(name)
		}
	}

	return found, words
}

// usages are the commands whose name begins with words.
func usages[T any](program string, commands []Command[T], words string) []string {
	var found []string

	for _, command := range commands {
		if strings.HasPrefix(command.Name+" ", words+" ") {
			found = append(found, usage(program, command))
		}
	}

	return found
}

func usage[T any](program string, command Command[T]) string {
	return strings.TrimSpace(program + " " + command.Name + " " + command.Args)
}

func usageText(usages ...string) string {
	return "usage: " + strings.Join(usages, "\n       ")
}

// helpColumn is where the explanation of a command begins.
const helpColumn = 34

// PrintHelp lists the commands with what they do, in the order of the table.
func PrintHelp[T any](out *Printer, commands []Command[T]) {
	for _, command := range commands {
		written := usage("", command)
		if len(written) > helpColumn-4 { // two spaces before it and two behind
			out.Printf("  %s\n", written)

			written = ""
		}

		out.Printf("  %-*s%s\n", helpColumn-2, written, command.Help)
	}
}
