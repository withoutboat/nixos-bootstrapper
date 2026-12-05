package preparedeploymentkey

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "prepare-deployment-key"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Prepare deployment key",
		Description: "Derive the transient deployment age key from the master passphrase and security-token metadata, then store it in the temporary runtime.",
		DependsOn:   []string{"inspect-security-token"},
		Execute:     execute,
	}
}
