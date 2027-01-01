package activities

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/DevWolk/garminctl/internal/ship/gc"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// Gear is one item of gear, such as shoes, with its totals.
type Gear struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Type         string  `json:"type,omitempty"`
	Status       string  `json:"status,omitempty"`
	Make         string  `json:"make,omitempty"`
	Model        string  `json:"model,omitempty"`
	Since        string  `json:"since,omitempty"`
	MaxKm        float64 `json:"maxKm,omitempty"`
	DistanceKm   float64 `json:"distanceKm"`
	Activities   int     `json:"activities"`
	StatsMissing bool    `json:"statsMissing,omitempty"`
}

// UsedGear is the gear that a Connect activity was recorded with.
type UsedGear struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const gearPath = "/gear-service/gear/filterGear?"

type rawGear struct {
	UUID          string  `json:"uuid"`
	Name          string  `json:"displayName"`
	CustomModel   string  `json:"customMakeModel"`
	Make          string  `json:"gearMakeName"`
	Model         string  `json:"gearModelName"`
	Type          string  `json:"gearTypeName"`
	Status        string  `json:"gearStatusName"`
	DateBegin     string  `json:"dateBegin"`
	MaximumMeters float64 `json:"maximumMeters"`
}

func (g rawGear) name() string { return cmp.Or(g.Name, g.CustomModel) }

func connectGear(ctx context.Context, account Account, id int64, d *ConnectActivityDetail) error {
	var raw []rawGear
	if err := account.GetJSON(ctx, gearPath+"activityId="+strconv.FormatInt(id, 10), &raw); err != nil {
		return err
	}

	for _, g := range raw {
		d.Gear = append(d.Gear, UsedGear{ID: g.UUID, Name: g.name()})
	}

	return nil
}

// GearAction lists the account's gear with distance and activity totals.
type GearAction struct{ account OpenAccount }

// Run reads the gear list and each item's totals.
func (a GearAction) Run(ctx context.Context) ([]Gear, error) {
	account := a.account()

	pid, err := account.ProfileID(ctx)
	if err != nil {
		return nil, err
	}

	var raw []rawGear

	if err := account.GetJSON(ctx, gearPath+"userProfilePk="+strconv.FormatInt(pid, 10), &raw); err != nil {
		return nil, err
	}

	out := make([]Gear, 0, len(raw))

	for _, g := range raw {
		item := Gear{ID: g.UUID, Name: g.name(), Type: g.Type, Status: g.Status, Make: g.Make, Model: g.Model, Since: gc.Day(g.DateBegin), MaxKm: g.MaximumMeters / 1000}

		var st struct {
			TotalDistance   float64 `json:"totalDistance"`
			TotalActivities int     `json:"totalActivities"`
		}

		if err := account.GetJSON(ctx, "/gear-service/gear/stats/"+url.PathEscape(g.UUID), &st); err != nil {
			item.StatsMissing = true
		} else {
			item.DistanceKm, item.Activities = st.TotalDistance/1000, st.TotalActivities
		}

		out = append(out, item)
	}

	return out, nil
}

// LinkGearAction adds gear to a Connect activity, or removes it.
type LinkGearAction struct{ account OpenAccount }

// Run links gear id to the activity, or unlinks it.
func (a LinkGearAction) Run(ctx context.Context, gearID string, activity int64, unlink bool) error {
	if gearID == "" || activity <= 0 {
		return refusal.Invalidf("give a gear id from gear_list and an activity id")
	}

	verb := "link"
	if unlink {
		verb = "unlink"
	}

	p := fmt.Sprintf("/gear-service/gear/%s/%s/activity/%d", verb, url.PathEscape(gearID), activity)

	return a.account().SendJSON(ctx, http.MethodPut, p, nil, nil)
}
