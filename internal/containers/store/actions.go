package store

import (
	"context"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// InstalledApps reads registry entries within the caller's existing watch lease.
type InstalledApps func(context.Context, *watchsession.Session) ([]apps.App, error)

// Actions are the operations of the store feature, ready to call.
type Actions struct {
	Browse BrowseAction
	Detail DetailAction
}

// New builds the actions over the catalog, the watch and the registry of its apps.
func New(catalog *ciqstore.Client, watch *watchsession.Manager, installed InstalledApps) Actions {
	owned := ownedTask{watch: watch, installed: installed}

	return Actions{Browse: BrowseAction{catalog, owned}, Detail: DetailAction{catalog, owned}}
}

// deviceType names a watch as the store does, empty when it cannot: then the store
// lists the apps for any watch.
func deviceType(ctx context.Context, catalog *ciqstore.Client, part string) string {
	if part == "" {
		return ""
	}

	id, _ := catalog.DeviceTypeID(ctx, part)

	return id
}

// BrowseAction reads a catalog page and annotates installed versions.
type BrowseAction struct {
	catalog *ciqstore.Client
	owned   ownedTask
}

// Run searches or lists the store: the apps for the watch, or for any watch when
// there is none. open is as in ownedTask.
func (a BrowseAction) Run(ctx context.Context, open bool, q ciqstore.StoreQuery) (*View, error) {
	if err := q.Check(); err != nil {
		return nil, err
	}

	mine := a.owned.read(ctx, open)
	q.PartNumber = mine.part
	q.DeviceTypeID = deviceType(ctx, a.catalog, mine.part)

	page, err := a.catalog.Browse(ctx, q)
	if err != nil {
		return nil, err
	}

	return &View{Total: page.Total, More: page.More, WatchError: mine.failure, Apps: decorateStore(mine.apps, page.Apps), Types: ciqstore.StoreTypes, Sorts: ciqstore.StoreSorts}, nil
}

// DetailAction reads one catalog record with optional reviews and install state.
type DetailAction struct {
	catalog *ciqstore.Client
	owned   ownedTask
}

// Run retains an app's details when its separate review request fails. open is as in
// ownedTask.
func (a DetailAction) Run(ctx context.Context, open bool, id string) (*Detail, error) {
	mine := a.owned.read(ctx, open)

	d, err := a.catalog.Detail(ctx, id, mine.part, deviceType(ctx, a.catalog, mine.part))
	if err != nil {
		return nil, err
	}

	rv, _ := a.catalog.Reviews(ctx, id, 8)
	v := decorateStore(mine.apps, []ciqstore.StoreApp{*d})[0]

	return &Detail{App: v, Reviews: rv, WatchError: mine.failure}, nil
}
