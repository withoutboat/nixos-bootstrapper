package preparedeployment

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "prepare-deployment"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Prepare deployment",
		Description: "Copy generated hardware and runtime configuration into the selected nix-core host, commit and verify the deployment tree, and persist the source checkout.",
		DependsOn:   []string{"prepare-user-environment"},
		Execute:     execute,
	}
}
