package connectnetwork

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "connect-network"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Connect to network",
		Description: "Connect to the selected Wi-Fi network so deployment sources and Nix inputs can be retrieved.",
		DependsOn:   []string{"preflight"},
		Execute:     execute,
	}
}
