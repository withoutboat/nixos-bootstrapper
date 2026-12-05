package prepareuserenvironment

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "prepare-user-environment"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Prepare user environment",
		Description: "Create the target user's home directory and clone the nix-home repository into the installed system.",
		DependsOn:   []string{"generate-configuration"},
		Execute:     execute,
	}
}
