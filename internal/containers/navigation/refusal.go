package navigation

import "github.com/DevWolk/garminctl/internal/ship/refusal"

// What a watch without the input for a file cannot take.
var (
	ErrNoGPXInput    = refusal.Unsupportedf("this watch declares no GPX input (GPSData); it cannot take GPX files over USB")
	ErrNoCourseInput = refusal.Unsupportedf("this watch takes no courses over USB: it declares no input for course files (FIT_TYPE_6); if it takes saved locations, send the waypoints of the GPX file as places instead")
	ErrNoPlacesInput = refusal.Unsupportedf("this watch takes no saved locations over USB: it declares no input for them (FIT_TYPE_8)")
)
