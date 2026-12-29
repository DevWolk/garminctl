package connect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

// CloudStatus is what the UI shows at the top of the Garmin Connect tab.
type CloudStatus struct {
	LoggedIn   bool          `json:"loggedIn"`
	Email      string        `json:"email,omitempty"`
	Profile    *CloudProfile `json:"profile,omitempty"`
	DeviceName string        `json:"deviceName,omitempty"`
	Registered bool          `json:"deviceRegistered"`
	Error      string        `json:"error,omitempty"`
}

// StatusAction reports the sign-in and whether the watch is on the account.
type StatusAction struct{ cloudFor CloudFor }

// Run needs no watch: without one sess is nil and the registration is unknown.
func (a StatusAction) Run(ctx context.Context, sess *watchsession.Session) *CloudStatus {
	cloud := a.cloudFor(sess)

	st := cloud.identity(ctx)
	if st.Profile != nil && sess != nil {
		checkRegistration(ctx, cloud, st)
	}

	return st
}

// checkRegistration fills in whether the connected watch is on the account.
func checkRegistration(ctx context.Context, c *Cloud, st *CloudStatus) {
	dx, err := c.deviceXML(ctx)
	if err != nil {
		st.Error = err.Error()
		return
	}

	b, err := c.gc.Download(ctx, fmt.Sprintf("/device-service/deviceregistration/device/name/%d", dx.UnitID))
	if err == nil {
		st.DeviceName, st.Registered = strings.Trim(strings.TrimSpace(string(b)), `"`), true
		return
	}

	if he, ok := errors.AsType[*gc.HTTPError](err); ok && (he.Status == http.StatusNotFound || he.Status == http.StatusForbidden) {
		st.Registered = false
		return
	}

	st.Error = err.Error()
}
