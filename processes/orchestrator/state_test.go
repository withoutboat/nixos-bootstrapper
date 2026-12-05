package orchestrator

import (
	"context"
	"errors"
	"testing"
)

type sourceState struct {
	Value string
}

func TestRunPassesDirectDependencyState(t *testing.T) {
	result := Run(context.Background(), []Step{
		{
			ID: "source",
			ExecuteWithState: func(context.Context, StepContext) (any, error) {
				return sourceState{Value: "ready"}, nil
			},
		},
		{
			ID:        "consumer",
			DependsOn: []string{"source"},
			ExecuteWithState: func(_ context.Context, stepContext StepContext) (any, error) {
				value, err := stepContext.Dependency("source")
				if err != nil {
					return nil, err
				}
				state, ok := value.(sourceState)
				if !ok {
					return nil, errors.New("unexpected dependency state type")
				}
				return state.Value + "-consumed", nil
			},
		},
	}, Options{MaxParallelism: 2})

	if result.Status != WorkflowCompleted {
		t.Fatalf("workflow status = %s, want completed: %v", result.Status, result.Err)
	}
	if got, ok := result.Steps[1].State.(string); !ok || got != "ready-consumed" {
		t.Fatalf("consumer state = %#v, want %q", result.Steps[1].State, "ready-consumed")
	}
}

func TestStepContextRejectsUndeclaredDependency(t *testing.T) {
	result := Run(context.Background(), []Step{
		{ID: "source", Execute: func(context.Context) error { return nil }},
		{
			ID: "consumer",
			ExecuteWithState: func(_ context.Context, stepContext StepContext) (any, error) {
				return stepContext.Dependency("source")
			},
		},
	}, Options{MaxParallelism: 1})

	if result.Status != WorkflowFailed {
		t.Fatalf("workflow status = %s, want failed", result.Status)
	}
	if !errors.Is(result.Steps[1].Err, ErrUndeclaredDependency) {
		t.Fatalf("step error = %v, want ErrUndeclaredDependency", result.Steps[1].Err)
	}
}

func TestFailedStepDoesNotPublishState(t *testing.T) {
	failure := errors.New("step failed")
	result := Run(context.Background(), []Step{
		{
			ID: "source",
			ExecuteWithState: func(context.Context, StepContext) (any, error) {
				return sourceState{Value: "partial"}, failure
			},
		},
	}, Options{})

	if result.Steps[0].Status != StatusFailed {
		t.Fatalf("step status = %s, want failed", result.Steps[0].Status)
	}
	if result.Steps[0].State != nil {
		t.Fatalf("failed step published state: %#v", result.Steps[0].State)
	}
}

func TestBuildGraphAcceptsStatefulStep(t *testing.T) {
	_, err := buildGraph([]Step{{
		ID: "stateful",
		ExecuteWithState: func(context.Context, StepContext) (any, error) {
			return nil, nil
		},
	}})
	if err != nil {
		t.Fatalf("buildGraph rejected stateful step: %v", err)
	}
}
