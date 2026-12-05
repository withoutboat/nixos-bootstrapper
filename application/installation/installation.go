// Package installation defines the application-level NixOS installation
// workflow. It coordinates domain operations without depending on the UI or
// on concrete operating-system commands.
package installation

import (
	"context"
	"fmt"
	"strings"

	"nixos-bootstrapper/processes/orchestrator"
)

// Config contains non-secret choices collected before the installation starts.
// Credentials and other sensitive values are deliberately excluded; they will
// be supplied through interactive requests when that capability is available.
type Config struct {
	Host                 string
	TargetDisk           string
	ExistingEFIPartition string
	Username             string
	WiFiSSID             string
}

// Operation performs one installation operation using the immutable choices
// supplied by the user. The composition root adapts concrete process APIs to
// this application-level function signature; processes must not import this package.
type Operation func(context.Context, Config) error

// Operations contains the concrete operations required by the installation
// scenario. Each field maps to one independently observable workflow step.
type Operations struct {
	Preflight                  Operation
	ConnectNetwork             Operation
	PrepareDeploymentSource    Operation
	PrepareStorage             Operation
	InspectSecurityToken      Operation
	PrepareDeploymentKey      Operation
	ProvisionSecurityToken    Operation
	GenerateConfiguration     Operation
	PrepareUserEnvironment    Operation
	PrepareDeployment         Operation
	EvaluateConfiguration     Operation
	InstallSystem             Operation
	EnrollDiskUnlockToken     Operation
	Finalize                  Operation
}

// Installation is one configured installation use case.
type Installation struct {
	config   Config
	workflow []orchestrator.Step
	options  orchestrator.Options
}

// New validates the user choices and builds the installation workflow.
// The operation implementations are supplied by the composition root.
func New(config Config, operations Operations, options orchestrator.Options) (*Installation, error) {
	if strings.TrimSpace(config.Host) == "" {
		return nil, fmt.Errorf("installation: host must not be empty")
	}
	if strings.TrimSpace(config.TargetDisk) == "" {
		return nil, fmt.Errorf("installation: target disk must not be empty")
	}
	if strings.TrimSpace(config.Username) == "" {
		return nil, fmt.Errorf("installation: username must not be empty")
	}

	workflow, err := buildWorkflow(config, operations)
	if err != nil {
		return nil, err
	}

	return &Installation{
		config:   config,
		workflow: workflow,
		options:  options,
	}, nil
}

// Run executes the configured installation scenario.
func (i *Installation) Run(ctx context.Context) orchestrator.Result {
	return orchestrator.Run(ctx, i.workflow, i.options)
}

// Config returns the non-secret choices used by this installation.
func (i *Installation) Config() Config {
	return i.config
}

// Workflow returns a defensive copy of the workflow definition.
func (i *Installation) Workflow() []orchestrator.Step {
	steps := make([]orchestrator.Step, len(i.workflow))
	copy(steps, i.workflow)
	for index := range steps {
		steps[index].DependsOn = append([]string(nil), i.workflow[index].DependsOn...)
	}
	return steps
}
