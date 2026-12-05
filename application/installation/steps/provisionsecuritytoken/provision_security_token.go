package provisionsecuritytoken

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "provision-security-token"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Provision security token",
		Description: "Provision the required hardware-token challenge-response functionality before destructive disk operations.",
		DependsOn:   []string{"prepare-deployment-key"},
		Execute:     execute,
	}
}
