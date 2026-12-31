// Package cli offers the installed apps on the command line.
package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/clix"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// Commands has a method for every command of the table.
type Commands struct {
	clix.Output

	Manager *watchsession.Manager
	Actions apps.Actions
}

// Table lists the commands.
func Table() []clix.Command[*Commands] {
	return []clix.Command[*Commands]{
		{Name: "apps", Help: "list apps, watch faces, glances and activities", Run: (*Commands).list},
		{Name: "app-settings", Args: "APP", Help: "show a Connect IQ app's settings (name or file id)", Run: (*Commands).settings},
		{Name: "app-settings set", Args: "APP K=V...", Help: "change Connect IQ app settings (V may be an option label)", Run: (*Commands).setSettings},
		{Name: "app-schema", Args: "APP [KEY]", Help: "show labels and dropdown options of an app's settings", Run: (*Commands).schema},
		{Name: "app-rm", Args: "APP", Help: "remove a Connect IQ app (finished when the watch is unplugged)", Run: (*Commands).remove},
		{Name: "app-hide", Args: "REF", Help: "hide an activity, glance or app on unplug (REF: name, file or id; kind:id for one entry)", Run: (*Commands).hide},
		{Name: "app-show", Args: "REF", Help: "show it again on unplug", Run: (*Commands).show},
		{Name: "app-pending", Help: "show pending app-list changes", Run: (*Commands).pending},
		{Name: "app-pending cancel", Help: "drop them; the watch keeps its lists as they are", Run: (*Commands).cancel},
		{Name: "app-order", Args: "[-layout registry|request] KIND REF...", Help: "put entries of one kind first, in this order, on unplug (experimental)", Run: (*Commands).order},
		{Name: "app-favourite", Args: "[-off] [-layout registry|request] KIND REF...", Help: "mark entries as favourites on unplug (experimental)", Run: (*Commands).favourite},
		{Name: "app-restore", Args: "FILE", Help: "restore a saved app list on unplug", Run: (*Commands).restore},
	}
}

func (c *Commands) list(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	installed, err := c.Manager.Use(ctx, c.Actions.Registry.Run)
	if err != nil {
		return err
	}

	return c.Print(installed, func() {
		tw := tabwriter.NewWriter(c.Out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "TYPE\tNAME\tFILE\tVERSION\tON WATCH\tID")

		for _, a := range installed {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\n", a.TypeName, a.Name, a.FileName, a.Version, onWatch(a), a.ID)
		}

		_ = tw.Flush() // Out keeps the error
	})
}

// onWatch says how the watch lists an entry.
func onWatch(a apps.App) string {
	state := onOff(a.Hidden, "hidden", "shown")
	if a.Favourite {
		state += ", favourite"
	}

	return state
}

func (c *Commands) hide(ctx context.Context, line *clix.Line) error {
	return c.setHidden(ctx, line, true)
}

func (c *Commands) show(ctx context.Context, line *clix.Line) error {
	return c.setHidden(ctx, line, false)
}

func (c *Commands) setHidden(ctx context.Context, line *clix.Line, hidden bool) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	backup, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (string, error) {
		return c.Actions.Visibility.Run(ctx, sess, words[0], hidden)
	})
	if err != nil {
		return err
	}

	c.Out.Printf("queued in GARMIN/Apps/IN.BIN (copy of the registry: %s); the watch applies it when you unplug it\n", backup)

	return nil
}

func (c *Commands) restore(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	saved, err := os.ReadFile(words[0])
	if err != nil {
		return err
	}

	backup, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (string, error) {
		return c.Actions.Restore.Run(ctx, sess, words[0], saved)
	})
	if err != nil {
		return err
	}

	c.Out.Printf("queued in GARMIN/Apps/IN.BIN (copy of the registry: %s); the watch restores that app list when you unplug it\n", backup)

	return nil
}

func (c *Commands) order(ctx context.Context, line *clix.Line) error {
	layout := layoutFlag(line)

	words, err := line.Read(2, clix.Any)
	if err != nil {
		return err
	}

	return c.arrange(ctx, apps.Arrangement{Layout: *layout, Kind: words[0], Order: words[1:]})
}

func (c *Commands) favourite(ctx context.Context, line *clix.Line) error {
	off := line.Bool("off", false, "remove the favourite mark")
	layout := layoutFlag(line)

	words, err := line.Read(2, clix.Any)
	if err != nil {
		return err
	}

	a := apps.Arrangement{Layout: *layout, Kind: words[0], Favourite: words[1:]}
	if *off {
		a.Favourite, a.Unfavourite = nil, words[1:]
	}

	return c.arrange(ctx, a)
}

func layoutFlag(line *clix.Line) *string {
	return line.String("layout", apps.LayoutRegistry, "`LAYOUT` of IN.BIN: registry or request")
}

func (c *Commands) arrange(ctx context.Context, a apps.Arrangement) error {
	res, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*apps.ArrangeResult, error) {
		return c.Actions.Arrange.Run(ctx, sess, a)
	})
	if err != nil {
		return err
	}

	return c.Print(res, func() {
		c.Out.Printf("queued in GARMIN/Apps/IN.BIN, %s layout (copy of the registry: %s); the watch applies it when you unplug it\n", res.Layout, res.Backup)
		c.Out.Printf("%s order: %s\n", res.Kind, strings.Join(res.Order, ", "))

		if len(res.Favourite) > 0 {
			c.Out.Printf("favourites: %s\n", strings.Join(res.Favourite, ", "))
		}
	})
}

func (c *Commands) pending(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	ch, err := c.Manager.Use(ctx, c.Actions.Pending.Run)
	if err != nil {
		return err
	}

	return c.Print(ch, func() { c.printPending(ch) })
}

func (c *Commands) cancel(ctx context.Context, line *clix.Line) error {
	if _, err := line.Read(0, 0); err != nil {
		return err
	}

	_, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (any, error) {
		return nil, c.Actions.Cancel.Run(ctx, sess)
	})
	if err != nil {
		return err
	}

	c.Out.Println("dropped; the watch keeps its app lists as they are")

	return nil
}

func (c *Commands) printPending(ch *apps.PendingChanges) {
	for _, x := range ch.Entries {
		var will []string
		if x.Hidden != nil {
			will = append(will, onOff(*x.Hidden, "hidden", "shown"))
		}

		if x.Favourite != nil {
			will = append(will, onOff(*x.Favourite, "favourite", "not a favourite"))
		}

		c.Out.Printf("%-10s %-28s -> %s\n", x.TypeName, x.Name, strings.Join(will, ", "))
	}

	for _, k := range ch.Order {
		names := make([]string, len(k.Apps))
		for i, a := range k.Apps {
			names[i] = a.Name
		}

		c.Out.Printf("%s order: %s\n", k.TypeName, strings.Join(names, ", "))
	}

	if len(ch.Entries)+len(ch.Order) == 0 {
		c.Out.Println("no app-list changes waiting")
	}
}

func (c *Commands) remove(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	removed, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) ([]string, error) {
		return c.Actions.Remove.Run(ctx, sess, words[0])
	})
	if err != nil {
		return err
	}

	for _, p := range removed {
		c.Out.Println("deleted", p)
	}

	c.Out.Println("the watch drops the app from its list when you unplug it")

	return nil
}

func (c *Commands) settings(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 1)
	if err != nil {
		return err
	}

	as, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*apps.AppSettings, error) {
		return c.Actions.ReadSettings.Run(ctx, sess, words[0])
	})
	if err != nil {
		return err
	}

	return c.Print(as, func() { c.printSettings(as) })
}

func (c *Commands) printSettings(as *apps.AppSettings) {
	c.Out.Printf("%s (%s, %s)\n", as.App.Name, as.App.TypeName, as.Path)

	if as.SchemaError != "" {
		c.Out.Printf("  (no settings definition: %s)\n", as.SchemaError)
	}

	tw := tabwriter.NewWriter(c.Out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "  KEY\tVALUE\tTYPE\tLABEL")

	for _, it := range as.Items {
		val := fmt.Sprint(it.Value)
		if it.ValueLabel != "" {
			val = fmt.Sprintf("%v = %s", it.Value, it.ValueLabel)
		}

		label := it.Label
		if it.ReadOnly {
			label += " (read-only)"
		}

		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", it.Key, val, it.Type, label)
	}

	_ = tw.Flush() // Out keeps the error
}

func (c *Commands) setSettings(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(2, clix.Any)
	if err != nil {
		return err
	}

	updates, err := clix.Pairs(words[1:], func(value string) any { return value })
	if err != nil {
		return err
	}

	as, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*apps.AppSettings, error) {
		return c.Actions.ApplySettings.Run(ctx, sess, words[0], updates)
	})
	if err != nil {
		return err
	}

	return c.Print(as, func() {
		c.Out.Printf("updated %s (%s)\n", as.App.Name, as.Path)

		for _, it := range as.Items {
			if it.ValueLabel != "" {
				c.Out.Printf("  %s = %v (%s)\n", it.Key, it.Value, it.ValueLabel)
			} else {
				c.Out.Printf("  %s = %v\n", it.Key, it.Value)
			}
		}
	})
}

func (c *Commands) schema(ctx context.Context, line *clix.Line) error {
	words, err := line.Read(1, 2)
	if err != nil {
		return err
	}

	key := strings.Join(words[1:], "")

	sc, err := c.Manager.Use(ctx, func(ctx context.Context, sess *watchsession.Session) (*ciqstore.Schema, error) {
		return c.Actions.Schema.Run(ctx, sess, words[0], key)
	})
	if err != nil {
		return err
	}

	return c.Print(sc, func() { c.printSchema(sc, words[0], key == "") })
}

// printSchema prints the settings of app; short leaves out long lists of options.
func (c *Commands) printSchema(sc *ciqstore.Schema, app string, short bool) {
	c.Out.Printf("source: %s\n", sc.Source)

	for _, st := range sc.Settings {
		c.Out.Printf("%s  [%s]  %s\n", st.Key, st.Type, st.Label)

		if short && len(st.Options) > 6 {
			c.Out.Printf("    %d options (app-schema %s %s to list)\n", len(st.Options), app, st.Key)
			continue
		}

		for _, o := range st.Options {
			c.Out.Printf("    %s = %s\n", o.Value, o.Label)
		}
	}
}

func onOff(b bool, yes, no string) string {
	if b {
		return yes
	}

	return no
}
