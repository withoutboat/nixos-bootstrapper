package deploysystem

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "install-system"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Install NixOS",
		Description: "Run nixos-install for the previously evaluated host configuration.",
		DependsOn:   []string{"evaluate-configuration"},
		Execute:     execute,
	}
}
