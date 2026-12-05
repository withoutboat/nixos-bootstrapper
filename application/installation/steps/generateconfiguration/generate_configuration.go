package generateconfiguration

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "generate-configuration"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Generate system configuration",
		Description: "Generate hardware configuration and host-specific runtime NixOS configuration.",
		DependsOn:   []string{"provision-security-token"},
		Execute:     execute,
	}
}
