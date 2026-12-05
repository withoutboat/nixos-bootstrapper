package enrolldiskunlocktoken

import (
	"context"

	"nixos-bootstrapper/processes/orchestrator"
)

const ID = "enroll-disk-unlock-token"

func New(execute func(context.Context) error) orchestrator.Step {
	return orchestrator.Step{
		ID:          ID,
		Name:        "Enroll disk-unlock token",
		Description: "Enroll the hardware security token as a LUKS unlock method after the NixOS deployment has completed.",
		DependsOn:   []string{"deploy-system"},
		Execute:     execute,
	}
}
