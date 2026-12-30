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

// New builds the actions over the registry of the watch.
func New(installed InstalledApps) Actions {
	return Actions{Browse: BrowseAction{installed}, Detail: DetailAction{installed}}
}

// BrowseAction reads a catalog page and annotates installed versions.
type BrowseAction struct{ installed InstalledApps }

// Run searches or lists the store. Without a watch sess is nil, part is empty
// and nothing is marked as installed.
func (a BrowseAction) Run(ctx context.Context, sess *watchsession.Session, part string, q ciqstore.StoreQuery) (*View, error) {
	q.PartNumber = part
	q.DeviceTypeID = storeDeviceType(ctx, part)

	page, err := ciqstore.Browse(ctx, q)
	if err != nil {
		return nil, err
	}

	return &View{Total: page.Total, More: page.More, Apps: decorateStore(installedMap(ctx, sess, a.installed), page.Apps), Types: ciqstore.StoreTypeList(), Sorts: ciqstore.StoreSortList()}, nil
}

// DetailAction reads one catalog record with optional reviews and install state.
type DetailAction struct{ installed InstalledApps }

// Run retains an app's details when its separate review request fails. sess and
// part are as in BrowseAction.
func (a DetailAction) Run(ctx context.Context, sess *watchsession.Session, part, id string) (*Detail, error) {
	d, err := ciqstore.Detail(ctx, id, part, storeDeviceType(ctx, part))
	if err != nil {
		return nil, err
	}

	rv, _ := ciqstore.Reviews(ctx, id, 8)
	v := decorateStore(installedMap(ctx, sess, a.installed), []ciqstore.StoreApp{*d})[0]

	return &Detail{App: v, Reviews: rv}, nil
}
