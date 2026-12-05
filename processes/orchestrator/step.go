package orchestrator

import "context"

// Step is one node in a workflow DAG. ExecuteWithState is preferred for steps
// that consume dependency outputs or publish a result. Execute remains
// available for side-effect-only steps that do not need dependency state.
type Step struct {
	ID          string
	Name        string
	Description string
	DependsOn   []string

	// Execute runs a step that does not consume or publish step state.
	// Use ExecuteWithState when data must flow across dependency edges.
	Execute func(context.Context) error

	// ExecuteWithState runs a step with read-only access to its direct
	// dependencies and returns the state published after successful completion.
	ExecuteWithState func(context.Context, StepContext) (any, error)
}

// StepContext exposes only the completed direct dependencies declared by
// Step.DependsOn. Dependency values must be treated as immutable.
type StepContext interface {
	Dependency(id string) (any, error)
}

