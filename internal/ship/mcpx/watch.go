package mcpx

import "github.com/modelcontextprotocol/go-sdk/mcp"

// ReadOnly marks tools that leave watch/account data unchanged.
func ReadOnly(title string, network bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, OpenWorldHint: new(network)}
}

// Writes marks tools that change watch/account data.
func Writes(title string, destructive, network bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, DestructiveHint: new(destructive), OpenWorldHint: new(network)}
}
