package mcpserver

import "github.com/DevWolk/garminctl/internal/ship/mcpx"

// NewHTTPServer supplies the registered Garmin tools and process lifetime to mcpx.
func NewHTTPServer(runtime Runtime, version string, policy mcpx.Policy, registrars ...mcpx.ToolRegistrar) *mcpx.HTTPServer {
	return mcpx.NewHTTPServer(runtime.Context(), newServer(runtime, version, policy, registrars...))
}
