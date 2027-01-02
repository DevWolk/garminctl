package watch

import "github.com/DevWolk/garminctl/internal/ship/device"

// Summary describes the connected watch.
type Summary struct {
	Device          device.Info     `json:"device"`
	Model           string          `json:"model"`
	PartNumber      string          `json:"partNumber"`
	UnitID          uint64          `json:"unitId"`
	Software        string          `json:"software"`
	AppCount        int             `json:"appCount"`
	PendingNewFiles int             `json:"pendingNewFiles"`
	FITProfile      string          `json:"fitProfile"`
	Storage         *device.Storage `json:"storage,omitempty"`
}

// Info is the summary with the files that wait for the unplug.
type Info struct {
	*Summary

	Pending []PendingFile `json:"pending,omitempty"`
}
