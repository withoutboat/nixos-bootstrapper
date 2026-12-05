package installation

import (
	"context"
	"reflect"
	"testing"

	"nixos-bootstrapper/processes/orchestrator"
)

func testOperations(operation Operation) Operations {
	return Operations{
		Preflight:               operation,
		ConnectNetwork:          operation,
		PrepareDeploymentSource: operation,
		PrepareStorage:          operation,
		InspectSecurityToken:    operation,
		PrepareDeploymentKey:    operation,
		ProvisionSecurityToken:  operation,
		GenerateConfiguration:   operation,
		PrepareUserEnvironment:  operation,
		PrepareDeployment:       operation,
		EvaluateConfiguration:   operation,
		InstallSystem:           operation,
		EnrollDiskUnlockToken:   operation,
		Finalize:                operation,
	}
}

func TestNewRequiresInstallationChoices(t *testing.T) {
	config := Config{Host: "host", TargetDisk: "/dev/sda", Username: "user"}
	operations := testOperations(func(context.Context, Config) error { return nil })

	tests := []struct {
		name   string
		config Config
	}{
		{name: "host", config: Config{TargetDisk: config.TargetDisk, Username: config.Username}},
		{name: "target disk", config: Config{Host: config.Host, Username: config.Username}},
		{name: "username", config: Config{Host: config.Host, TargetDisk: config.TargetDisk}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := New(test.config, operations, orchestrator.Options{}); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestNewRequiresEveryOperation(t *testing.T) {
	config := Config{Host: "host", TargetDisk: "/dev/sda", Username: "user"}
	operations := testOperations(func(context.Context, Config) error { return nil })
	operations.InstallSystem = nil

	if _, err := New(config, operations, orchestrator.Options{}); err == nil {
		t.Fatal("expected missing operation error")
	}
}

func TestRunExecutesInstallationWorkflowInDependencyOrder(t *testing.T) {
	config := Config{
		Host:                 "host",
		TargetDisk:           "/dev/sda",
		ExistingEFIPartition: "/dev/sdb1",
		Username:             "user",
		WiFiSSID:             "network",
	}
	var executed []string
	record := func(id string) Operation {
		return func(_ context.Context, got Config) error {
			if !reflect.DeepEqual(got, config) {
				t.Errorf("operation %q received config %#v, want %#v", id, got, config)
			}
			executed = append(executed, id)
			return nil
		}
	}

	installation, err := New(config, Operations{
		Preflight:               record(StepPreflight),
		ConnectNetwork:          record(StepConnectNetwork),
		PrepareDeploymentSource: record(StepPrepareDeploymentSource),
		PrepareStorage:          record(StepPrepareStorage),
		InspectSecurityToken:    record(StepInspectSecurityToken),
		PrepareDeploymentKey:    record(StepPrepareDeploymentKey),
		ProvisionSecurityToken:  record(StepProvisionSecurityToken),
		GenerateConfiguration:   record(StepGenerateConfiguration),
		PrepareUserEnvironment:  record(StepPrepareUserEnvironment),
		PrepareDeployment:       record(StepPrepareDeployment),
		EvaluateConfiguration:   record(StepEvaluateConfiguration),
		InstallSystem:           record(StepInstallSystem),
		EnrollDiskUnlockToken:   record(StepEnrollDiskUnlockToken),
		Finalize:                record(StepFinalize),
	}, orchestrator.Options{MaxParallelism: 4})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	result := installation.Run(context.Background())
	if result.Status != orchestrator.WorkflowCompleted {
		t.Fatalf("Run() status = %q, want %q (error: %v)", result.Status, orchestrator.WorkflowCompleted, result.Err)
	}

	want := []string{
		StepPreflight,
		StepConnectNetwork,
		StepPrepareDeploymentSource,
		StepInspectSecurityToken,
		StepPrepareDeploymentKey,
		StepProvisionSecurityToken,
		StepPrepareStorage,
		StepGenerateConfiguration,
		StepPrepareUserEnvironment,
		StepPrepareDeployment,
		StepEvaluateConfiguration,
		StepInstallSystem,
		StepEnrollDiskUnlockToken,
		StepFinalize,
	}
	if !reflect.DeepEqual(executed, want) {
		t.Fatalf("executed steps = %#v, want %#v", executed, want)
	}
}

func TestWorkflowReturnsDefensiveCopy(t *testing.T) {
	config := Config{Host: "host", TargetDisk: "/dev/sda", Username: "user"}
	operation := func(context.Context, Config) error { return nil }
	installation, err := New(config, testOperations(operation), orchestrator.Options{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	first := installation.Workflow()
	first[1].DependsOn[0] = "mutated"
	second := installation.Workflow()
	if second[1].DependsOn[0] != StepPreflight {
		t.Fatalf("workflow dependency was mutated: %q", second[1].DependsOn[0])
	}
}
