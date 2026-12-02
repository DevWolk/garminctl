package mcpx

// ToolRegistrar mounts one feature's tools. ToolProfile names the feature for
// the -tools option, e.g. "settings" or "workouts".
type ToolRegistrar interface {
	ToolProfile() string
	RegisterTools(*Server)
}

// PromptRegistrar is implemented by a feature that also offers prompts.
type PromptRegistrar interface {
	RegisterPrompts(*Server)
}

// ResourceRegistrar is implemented by a feature that also offers resources.
type ResourceRegistrar interface {
	RegisterResources(*Server)
}
