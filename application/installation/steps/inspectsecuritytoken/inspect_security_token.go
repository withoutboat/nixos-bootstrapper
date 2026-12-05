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
		Description: "Verify that the hardware security token is available and read its serial metadata before destructive disk operations.",
		DependsOn:   []string{"prepare-deployment-source"},
		Execute:     execute,
	}
}
