package inspectsecuritytoken

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "inspect-security-token"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Inspect security token",
		Description: "Verify that the hardware security token is available and read its serial metadata.",
		DependsOn:   []string{"prepare-storage"},
		Execute:     execute,
	}
}
