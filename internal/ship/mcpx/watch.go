package mcpx

import (
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Trait is what an assistant should know about a tool before it calls it.
type Trait int

// A tool without them works on the watch and this computer and loses nothing.
const (
	Online      Trait = iota + 1 // asks Garmin, not only the watch and this computer
	Destructive                  // what it changes or deletes does not come back by itself
)

// ReadOnly marks tools that leave watch/account data unchanged.
func ReadOnly(title string, traits ...Trait) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, OpenWorldHint: new(slices.Contains(traits, Online))}
}

// Writes marks tools that change watch/account data.
func Writes(title string, traits ...Trait) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, DestructiveHint: new(slices.Contains(traits, Destructive)), OpenWorldHint: new(slices.Contains(traits, Online))}
}
