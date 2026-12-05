package deploysystem

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "deploy-system"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Deploy NixOS",
		Description: "Prepare the deployment checkout, persist host configuration, evaluate the selected flake, and run nixos-install.",
		DependsOn:   []string{"generate-configuration"},
		Execute:     execute,
	}
}
