package store

import (
	"context"

	"github.com/DevWolk/garminctl/internal/containers/apps"
	"github.com/DevWolk/garminctl/internal/ship/ciqstore"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// InstalledApps reads registry entries within the caller's existing watch
// lease. A failed read leaves catalog records undecorated.
type InstalledApps func(context.Context, *watchsession.Session) ([]apps.App, error)

// Actions are the operations of the store feature, ready to call.
type Actions struct {
	Browse BrowseAction
	Detail DetailAction
}

// New builds the actions over the watch and the registry of its apps.
func New(watch *watchsession.Manager, installed InstalledApps) Actions {
	owned := ownedTask{watch: watch, installed: installed}

	return Actions{Browse: BrowseAction{owned}, Detail: DetailAction{owned}}
}

// BrowseAction reads a catalog page and annotates installed versions.
type BrowseAction struct{ owned ownedTask }

// Run searches or lists the store: the apps for the watch, or for any watch when
// there is none. open is as in ownedTask.
func (a BrowseAction) Run(ctx context.Context, open bool, q ciqstore.StoreQuery) (*View, error) {
	mine := a.owned.read(ctx, open)
	q.PartNumber = mine.part
	q.DeviceTypeID = storeDeviceType(ctx, mine.part)

	page, err := ciqstore.Browse(ctx, q)
	if err != nil {
		return nil, err
	}

	return &View{Total: page.Total, More: page.More, WatchError: mine.failure, Apps: decorateStore(mine.apps, page.Apps), Types: ciqstore.StoreTypeList(), Sorts: ciqstore.StoreSortList()}, nil
}

// DetailAction reads one catalog record with optional reviews and install state.
type DetailAction struct{ owned ownedTask }

// Run retains an app's details when its separate review request fails. open is as in
// ownedTask.
func (a DetailAction) Run(ctx context.Context, open bool, id string) (*Detail, error) {
	mine := a.owned.read(ctx, open)

	d, err := ciqstore.Detail(ctx, id, mine.part, storeDeviceType(ctx, mine.part))
	if err != nil {
		return nil, err
	}

	rv, _ := ciqstore.Reviews(ctx, id, 8)
	v := decorateStore(mine.apps, []ciqstore.StoreApp{*d})[0]

	return &Detail{App: v, Reviews: rv, WatchError: mine.failure}, nil
}
