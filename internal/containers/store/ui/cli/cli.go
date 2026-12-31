// Package cli offers the Connect IQ store on the command line.
package cli

import (
	"cmp"
	"context"
	"strings"

	"github.com/DevWolk/garminctl/internal/containers/store"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Manager *watchsession.Manager
	Actions store.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "store search", Args: "[-type TYPE] [-sort ORDER] [-page N] WORDS...", Help: "search the Connect IQ store for this watch", Run: (*Commands).search},
		{Name: "store list", Args: "[-type TYPE] [-sort ORDER] [-page N]", Help: "browse the store by type", Run: (*Commands).list},
		{Name: "store info", Args: "APP_ID", Help: "details and reviews of one store app", Run: (*Commands).info},
	}
}

func (c *Commands) info(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	d, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*store.Detail, error) {
		dx, err := sess.DeviceXML(ctx)
		if err != nil {
			return nil, err
		}

		return c.Actions.Detail.Run(ctx, sess, dx.PartNumber, words[0])
	})
	if err != nil {
		return err
	}

	return c.Print(d, func() { c.printDetail(d) })
}

func (c *Commands) printDetail(d *store.Detail) {
	c.Out.Printf("%s by %s (%s)\n", d.Name, d.Developer, d.Type)
	c.Out.Printf("version %s (internal %d), %.1f★ from %d reviews, %d downloads, %s\n", d.Version, d.InternalVersion, d.Rating, d.ReviewCount, d.Downloads, cmp.Or(d.Price, "free"))

	if d.Installed {
		c.Out.Printf("installed on the watch: v%d%s\n", d.InstalledVersion, onOff(d.UpdateAvailable, " (update available)", ""))
	}

	c.Out.Println(d.StoreURL)
	c.Out.Println()
	c.Out.Println(d.Description)

	if d.WhatsNew != "" {
		c.Out.Println("\nWhat's new:\n" + d.WhatsNew)
	}

	for _, r := range d.Reviews {
		c.Out.Printf("  %d★ %s: %s\n", r.Rating, r.Reviewer, r.Text)
	}
}

func (c *Commands) search(ctx context.Context, line *clix.Line) error {
	return c.browse(ctx, line, 1, clix.Any)
}

func (c *Commands) list(ctx context.Context, line *clix.Line) error { return c.browse(ctx, line, 0, 0) }

// browse shows one page of the store, of the apps that match the words of the line.
func (c *Commands) browse(ctx context.Context, line *clix.Line, least, most int) error {
	typ := line.String("type", "", "`TYPE`: watchface, watch-app, widget, datafield or audio-content-provider-app")
	order := line.String("sort", "", "`ORDER`: mostPopular, highestRated, mostRecent or trending")
	page := line.Int("page", 0, "page number, from 0")

	words, err := line.Read(least, most)
	if err != nil {
		return err
	}

	query := ciqstore.StoreQuery{Keywords: strings.Join(words, " "), Type: *typ, Sort: *order, Page: *page}

	view, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*store.View, error) {
		dx, err := sess.DeviceXML(ctx)
		if err != nil {
			return nil, err
		}

		return c.Actions.Browse.Run(ctx, sess, dx.PartNumber, query)
	})
	if err != nil {
		return err
	}

	return c.Print(view, func() { c.printView(view, *page) })
}

func (c *Commands) printView(view *store.View, page int) {
	for _, a := range view.Apps {
		state := ""

		switch {
		case a.UpdateAvailable:
			state = "  [update available]"
		case a.Installed:
			state = "  [installed]"
		}

		c.Out.Printf("%-36s %-24s %-10s %3.1f★(%d) %7d dl  %-10s %s%s\n", a.ID, trunc(a.Name, 24), a.Type, a.Rating, a.ReviewCount, a.Downloads, cmp.Or(a.Price, "free"), a.Developer, state)
	}

	if view.Total >= 0 {
		c.Out.Printf("%d results in total\n", view.Total)
	}

	if view.More {
		c.Out.Printf("-page %d shows more\n", page+1)
	}
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}

	return string(r[:n-1]) + "…"
}

func onOff(b bool, yes, no string) string {
	if b {
		return yes
	}

	return no
}
