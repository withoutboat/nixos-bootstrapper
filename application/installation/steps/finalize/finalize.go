package finalize

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "finalize"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Finalize installation",
		Description: "Generate and verify the U2F mapping, finalize ownership, and clean up temporary deployment resources.",
		DependsOn:   []string{"enroll-disk-unlock-token"},
		Execute:     execute,
	}
}
