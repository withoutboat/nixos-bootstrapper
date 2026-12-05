package installation

import (
	"context"
	"fmt"

	"nixos-bootstrapper/application/installation/steps/connectnetwork"
	"nixos-bootstrapper/application/installation/steps/deploysystem"
	"nixos-bootstrapper/application/installation/steps/enrolldiskunlocktoken"
	"nixos-bootstrapper/application/installation/steps/evaluateconfiguration"
	"nixos-bootstrapper/application/installation/steps/finalize"
	"nixos-bootstrapper/application/installation/steps/generateconfiguration"
	"nixos-bootstrapper/application/installation/steps/inspectsecuritytoken"
	"nixos-bootstrapper/application/installation/steps/preflight"
	"nixos-bootstrapper/application/installation/steps/preparedeployment"
	"nixos-bootstrapper/application/installation/steps/preparedeploymentkey"
	"nixos-bootstrapper/application/installation/steps/preparedeploymentsource"
	"nixos-bootstrapper/application/installation/steps/preparestorage"
	"nixos-bootstrapper/application/installation/steps/prepareuserenvironment"
	"nixos-bootstrapper/application/installation/steps/provisionsecuritytoken"
	"nixos-bootstrapper/processes/orchestrator"
)

const (
	StepPreflight                  = preflight.ID
	StepConnectNetwork             = connectnetwork.ID
	StepPrepareDeploymentSource    = preparedeploymentsource.ID
	StepPrepareStorage             = preparestorage.ID
	StepInspectSecurityToken       = inspectsecuritytoken.ID
	StepPrepareDeploymentKey       = preparedeploymentkey.ID
	StepProvisionSecurityToken     = provisionsecuritytoken.ID
	StepGenerateConfiguration      = generateconfiguration.ID
	StepPrepareUserEnvironment     = prepareuserenvironment.ID
	StepPrepareDeployment          = preparedeployment.ID
	StepEvaluateConfiguration      = evaluateconfiguration.ID
	StepInstallSystem              = deploysystem.ID
	StepEnrollDiskUnlockToken      = enrolldiskunlocktoken.ID
	StepFinalize                   = finalize.ID
)

func bind(operation Operation, config Config) func(context.Context) error {
	if operation == nil {
		return nil
	}
	return func(ctx context.Context) error {
		return operation(ctx, config)
	}
}

func buildWorkflow(config Config, operations Operations) ([]orchestrator.Step, error) {
	workflow := []orchestrator.Step{
		preflight.New(bind(operations.Preflight, config)),
		connectnetwork.New(bind(operations.ConnectNetwork, config)),
		preparedeploymentsource.New(bind(operations.PrepareDeploymentSource, config)),
		preparestorage.New(bind(operations.PrepareStorage, config)),
		inspectsecuritytoken.New(bind(operations.InspectSecurityToken, config)),
		preparedeploymentkey.New(bind(operations.PrepareDeploymentKey, config)),
		provisionsecuritytoken.New(bind(operations.ProvisionSecurityToken, config)),
		generateconfiguration.New(bind(operations.GenerateConfiguration, config)),
		prepareuserenvironment.New(bind(operations.PrepareUserEnvironment, config)),
		preparedeployment.New(bind(operations.PrepareDeployment, config)),
		evaluateconfiguration.New(bind(operations.EvaluateConfiguration, config)),
		deploysystem.New(bind(operations.InstallSystem, config)),
		enrolldiskunlocktoken.New(bind(operations.EnrollDiskUnlockToken, config)),
		finalize.New(bind(operations.Finalize, config)),
	}

	for _, step := range workflow {
		if step.Execute == nil {
			return nil, fmt.Errorf("installation: operation %q is required", step.ID)
		}
	}

	return workflow, nil
}
