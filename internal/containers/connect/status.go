package connect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/deviceinfo"
	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// CloudStatus is what the UI shows at the top of the Garmin Connect tab.
type CloudStatus struct {
	LoggedIn   bool          `json:"loggedIn"`
	Email      string        `json:"email,omitempty"`
	Profile    *CloudProfile `json:"profile,omitempty"`
	DeviceName string        `json:"deviceName,omitempty"`
	Registered *bool         `json:"deviceRegistered,omitempty" jsonschema:"whether the connected watch is on the account; left out when that is unknown"`
	Error      string        `json:"error,omitempty" jsonschema:"why the account or the registration of the watch is unknown"`
}

// StatusAction reports the sign-in and whether the watch is on the account.
type StatusAction struct {
	cloudFor CloudFor
	watch    *watchsession.Manager
}

// Run borrows the watch only to read its number, not while Garmin Connect answers.
// open lets it open a watch; else it asks about the one that is open, if any.
func (a StatusAction) Run(ctx context.Context, open bool) *CloudStatus {
	cloud := a.cloudFor(nil)

	st := cloud.identity(ctx)
	if st.Profile == nil {
		return st
	}

	read := func(ctx context.Context, sess *watchsession.Session) (*deviceinfo.DeviceXML, error) {
		if sess == nil {
			return nil, nil
		}

		return sess.DeviceXML(ctx)
	}

	borrow := a.watch.UseCurrent[*deviceinfo.DeviceXML]
	if open {
		borrow = a.watch.Use[*deviceinfo.DeviceXML]
	}

	dx, err := borrow(ctx, read)
	if err != nil {
		st.Error = err.Error()
	} else if dx != nil {
		checkRegistration(ctx, cloud, dx, st)
	}

	return st
}

// checkRegistration fills in whether the watch is on the account.
func checkRegistration(ctx context.Context, c *Cloud, dx *deviceinfo.DeviceXML, st *CloudStatus) {
	b, err := c.gc.Download(ctx, fmt.Sprintf("/device-service/deviceregistration/device/name/%d", dx.UnitID))
	if err == nil {
		st.DeviceName, st.Registered = strings.Trim(strings.TrimSpace(string(b)), `"`), new(true)
		return
	}

	if he, ok := errors.AsType[*gc.HTTPError](err); ok && (he.Status == http.StatusNotFound || he.Status == http.StatusForbidden) {
		st.Registered = new(false)
		return
	}

	st.Error = err.Error()
}
