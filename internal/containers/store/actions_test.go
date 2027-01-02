package store

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const installedID = "app"

func TestInstalledDecoration(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name      string
		entries   []apps.App
		installed bool
		version   int
		update    bool
	}{
		{name: "native entry excluded", entries: []apps.App{{ID: installedID, Version: 1}}},
		{name: "case folded", entries: []apps.App{{ID: "APP", FileName: "FILE", Version: 2}}, installed: true, version: 2, update: true},
		{name: "newer installed", entries: []apps.App{{ID: installedID, FileName: "FILE", Version: 4}}, installed: true, version: 4},
		{name: "last duplicate wins", entries: []apps.App{{ID: installedID, FileName: "ONE", Version: 1}, {ID: "APP", FileName: "TWO", Version: 3}}, installed: true, version: 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			out := decorateStore(storeApps(test.entries), []ciqstore.App{{ID: installedID, InternalVersion: 3}})
			if len(out) != 1 || out[0].Installed != test.installed || out[0].InstalledVersion != test.version || out[0].UpdateAvailable != test.update {
				t.Fatalf("decoration=%+v", out)
			}
		})
	}
}

func TestBrowseSaysThatTheStoreHasAnotherPage(t *testing.T) {
	t.Parallel()

	catalog := ciqstore.New(&testdump.StoreRequests{}, t.TempDir())
	noWatch := watchsession.NewManager(nil)

	for size, more := range map[int]bool{2: true, 3: false} {
		view, err := New(catalog, noWatch, nil).Browse.Run(t.Context(), watchsession.ConnectedWatch, ciqstore.Query{PageSize: size})
		if err != nil || len(view.Apps) != 2 || view.More != more {
			t.Errorf("two apps on a page of %d: %+v, %v", size, view, err)
		}
	}
}

func TestNoWatchKeepsEmptyArray(t *testing.T) {
	t.Parallel()

	if out := decorateStore(nil, nil); out == nil || len(out) != 0 {
		t.Fatalf("empty catalog must encode as []: %#v", out)
	}
}

// The watch tells its model and its apps before the store is asked, and is free then.
func TestTheStoreIsAskedWithoutHoldingTheWatch(t *testing.T) {
	t.Parallel()

	missing := errors.New("no watch found")

	for _, tt := range []struct {
		name       string
		reach      watchsession.Reach
		opened     error // what opening the watch answers
		withoutXML bool
		installed  bool
		failure    string
	}{
		{name: "opened", reach: watchsession.AnyWatch, installed: true},
		{name: "none to open", reach: watchsession.AnyWatch, opened: missing, failure: missing.Error()},
		{name: "none open", reach: watchsession.ConnectedWatch, opened: missing},
		{name: "unknown model", reach: watchsession.AnyWatch, withoutXML: true, installed: true, failure: "GARMIN/GarminDevice.xml"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			opens := 0
			root := testdump.Root(t)
			watch := watchsession.NewManager(func(context.Context) (device.Device, error) {
				opens++

				if tt.opened != nil {
					return nil, tt.opened
				}

				return device.NewDirFS(root)
			})
			t.Cleanup(watch.Drop)

			if tt.withoutXML {
				if err := os.Remove(filepath.Join(root, "GARMIN", "GarminDevice.xml")); err != nil {
					t.Fatal(err)
				}
			}

			store := new(testdump.StoreRequests)
			catalog := ciqstore.New(roundTrip(func(req *http.Request) (*http.Response, error) {
				ctx, cancel := context.WithTimeout(t.Context(), testdump.Patience)
				defer cancel()

				if _, err := watch.UseCurrent(ctx, func(context.Context, *watchsession.Session) (any, error) { return nil, nil }); err != nil {
					t.Errorf("%s: the watch is not free: %v", req.URL.Path, err)
				}

				return store.RoundTrip(req)
			}), t.TempDir())

			installed := func(context.Context, *watchsession.Session) ([]apps.App, error) {
				return []apps.App{{ID: testdump.StoreAppID, FileName: "FACE", Version: 1}}, nil
			}
			actions := New(catalog, watch, installed)

			view, err := actions.Browse.Run(t.Context(), tt.reach, ciqstore.Query{})
			if err != nil || !strings.Contains(view.WatchError, tt.failure) || (view.WatchError == "") != (tt.failure == "") || view.Apps[0].Installed != tt.installed {
				t.Fatalf("view=%+v error=%v", view, err)
			}

			detail, err := actions.Detail.Run(t.Context(), tt.reach, testdump.StoreAppID)
			if err != nil || detail.WatchError != view.WatchError || detail.Installed != tt.installed {
				t.Fatalf("detail=%+v error=%v", detail, err)
			}

			if (opens > 0) != (tt.reach == watchsession.AnyWatch) {
				t.Fatalf("the watch was opened %d times", opens)
			}
		})
	}
}

func TestAWrongQueryIsRefusedBeforeTheWatchIsOpened(t *testing.T) {
	t.Parallel()

	watch := watchsession.NewManager(func(context.Context) (device.Device, error) {
		t.Error("the watch was opened")
		return nil, device.ErrNotFound
	})

	for _, q := range []ciqstore.Query{{Type: "watchfaces"}, {Sort: "rating"}, {Page: -1}} {
		if _, err := New(nil, watch, nil).Browse.Run(t.Context(), watchsession.AnyWatch, q); refusal.KindOf(err) != refusal.Invalid {
			t.Errorf("%+v: %v", q, err)
		}
	}
}

// The model of the watch is enough to tell what suits it, in the list and in the details.
func TestTheStoreTellsWhatSuitsAWatchWithoutItsApps(t *testing.T) {
	t.Parallel()

	root := testdump.Root(t)
	watch := watchsession.NewManager(func(context.Context) (device.Device, error) { return device.NewDirFS(root) })
	t.Cleanup(watch.Drop)

	unreadable := errors.New("registry unavailable")
	actions := New(ciqstore.New(new(testdump.StoreRequests), t.TempDir()), watch, func(context.Context, *watchsession.Session) ([]apps.App, error) { return nil, unreadable })

	view, err := actions.Browse.Run(t.Context(), watchsession.AnyWatch, ciqstore.Query{})
	if err != nil || view.WatchError != unreadable.Error() || !view.Apps[0].Compatible || view.Apps[1].Compatible {
		t.Fatalf("view=%+v error=%v", view, err)
	}

	for id, suits := range map[string]bool{testdump.StoreAppID: true, testdump.ForeignStoreAppID: false} {
		detail, err := actions.Detail.Run(t.Context(), watchsession.AnyWatch, id)
		if err != nil || detail.WatchError != unreadable.Error() || detail.Compatible != suits {
			t.Errorf("detail=%+v error=%v", detail, err)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
