package preparedeploymentsource

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "prepare-deployment-source"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Prepare deployment source",
		Description: "Clone nix-core, verify its origin revision, refresh first-party flake inputs, and discover available host configurations.",
		DependsOn:   []string{"connect-network"},
		Execute:     execute,
	}
}
