package preflight

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "preflight"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Preflight",
		Description: "Check required installer tools and runtime prerequisites before changing the target system.",
		Execute:     execute,
	}
}
