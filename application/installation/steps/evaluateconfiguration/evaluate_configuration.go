package evaluateconfiguration

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "evaluate-configuration"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Evaluate NixOS configuration",
		Description: "Evaluate the selected nixosConfiguration and its toplevel derivation before starting installation.",
		DependsOn:   []string{"prepare-deployment"},
		Execute:     execute,
	}
}
