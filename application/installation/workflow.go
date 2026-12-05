package installation

import (
	"context"
	"fmt"

	"nixos-bootstrapper/processes/orchestrator"
)

const (
	StepPreflight              = "preflight"
	StepPrepareStorage         = "prepare-storage"
	StepInspectSecurityToken   = "inspect-security-token"
	StepPrepareDeploymentKey   = "prepare-deployment-key"
	StepProvisionSecurityToken = "provision-security-token"
	StepGenerateConfiguration  = "generate-configuration"
	StepDeploySystem           = "deploy-system"
	StepFinalize               = "finalize"
)

func buildWorkflow(config Config, operations Operations) ([]orchestrator.Step, error) {
	steps := []struct {
		id          string
		name        string
		description string
		operation   Operation
		dependsOn   []string
	}{
		{
			id:          StepPreflight,
			name:        "Preflight",
			description: "Validate prerequisites, network access, and deployment source.",
			operation:   operations.Preflight,
		},
		{
			id:          StepPrepareStorage,
			name:        "Prepare storage",
			description: "Partition, encrypt, format, and mount the target storage.",
			operation:   operations.PrepareStorage,
			dependsOn:   []string{StepPreflight},
		},
		{
			id:          StepInspectSecurityToken,
			name:        "Inspect security token",
			description: "Inspect the connected hardware security token.",
			operation:   operations.InspectSecurityToken,
			dependsOn:   []string{StepPrepareStorage},
		},
		{
			id:          StepPrepareDeploymentKey,
			name:        "Prepare deployment key",
			description: "Derive and prepare the transient deployment key.",
			operation:   operations.PrepareDeploymentKey,
			dependsOn:   []string{StepInspectSecurityToken},
		},
		{
			id:          StepProvisionSecurityToken,
			name:        "Provision security token",
			description: "Provision the required hardware-token functionality.",
			operation:   operations.ProvisionSecurityToken,
			dependsOn:   []string{StepPrepareDeploymentKey},
		},
		{
			id:          StepGenerateConfiguration,
			name:        "Generate system configuration",
			description: "Generate hardware and host-specific NixOS configuration.",
			operation:   operations.GenerateConfiguration,
			dependsOn:   []string{StepProvisionSecurityToken},
		},
		{
			id:          StepDeploySystem,
			name:        "Deploy NixOS",
			description: "Validate and install the selected NixOS host configuration.",
			operation:   operations.DeploySystem,
			dependsOn:   []string{StepGenerateConfiguration},
		},
		{
			id:          StepFinalize,
			name:        "Finalize installation",
			description: "Complete post-installation configuration and cleanup.",
			operation:   operations.Finalize,
			dependsOn:   []string{StepDeploySystem},
		},
	}

	workflow := make([]orchestrator.Step, 0, len(steps))
	for _, definition := range steps {
		if definition.operation == nil {
			return nil, fmt.Errorf("installation: operation %q is required", definition.id)
		}

		operation := definition.operation
		workflow = append(workflow, orchestrator.Step{
			ID:          definition.id,
			Name:        definition.name,
			Description: definition.description,
			DependsOn:   append([]string(nil), definition.dependsOn...),
			Execute: func(ctx context.Context) error {
				return operation(ctx, config)
			},
		})
	}

	return workflow, nil
}
