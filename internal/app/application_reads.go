package app

import (
	"net/http"

	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/ship/updatetransport"
)

// ApplicationReadConfig contains only trusted local composition settings.
type ApplicationReadConfig struct {
	Inventory        ApplicationInventoryConfig
	ReleaseClient    *http.Client
	HistoryDirectory string
	RestartArgs      []string
}

// ApplicationReadPorts supplies what reading the versions and the releases needs.
// It performs no IO.
func ApplicationReadPorts(config ApplicationReadConfig) (application.Ports, error) {
	inventory, err := applicationInventory(config.Inventory)
	if err != nil {
		return application.Ports{}, err
	}

	store, err := applicationHistoryStoreFor(config.HistoryDirectory)
	if err != nil {
		return application.Ports{}, err
	}

	return application.Ports{
		Version:   config.Inventory.DesktopVersion,
		Inventory: inventory,
		Feed:      applicationReleaseFeed{source: updatetransport.NewGitHub(config.ReleaseClient)},
		History:   store,
	}, nil
}
