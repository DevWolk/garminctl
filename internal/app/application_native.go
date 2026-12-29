//go:build desktop

package app

import (
	"net/url"

	feature "github.com/DevWolk/garminctl/internal/containers/application"
	applicationnative "github.com/DevWolk/garminctl/internal/containers/application/ui/native"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// NewApplicationNativeService supplies metadata and package preparation to the window.
// The actual compiled desktop version is independent of a reused backend.
func NewApplicationNativeService(version, compiledKey string, scope applicationnative.Scope, backend *ApplicationBackend, restartArgs ...string) application.Service {
	return applicationnative.Binding(scope, func(address string, owned bool) (feature.Actions, error) {
		endpoint, err := url.Parse(address)
		if err != nil {
			return feature.Actions{}, err
		}

		ports, err := backend.nativePorts(ApplicationReadConfig{Inventory: ApplicationInventoryConfig{DesktopVersion: version, BackendURL: endpoint, BackendOwned: owned}, RestartArgs: restartArgs}, compiledKey)

		return feature.New(ports), err
	})
}
