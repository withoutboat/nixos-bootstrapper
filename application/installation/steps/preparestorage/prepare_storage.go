package preparestorage

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "prepare-storage"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Prepare storage",
		Description: "Partition the target disk, configure LUKS, create filesystems, and mount the installation target after all pre-destructive security checks have passed.",
		DependsOn:   []string{"provision-security-token"},
		Execute:     execute,
	}
}
