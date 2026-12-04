package orchestrator

import "context"

// Step is one node in a workflow DAG. Execute must return only after its work
// has reached a known outcome and should honor ctx at safe cancellation points.
type Step struct {
	ID          string
	Name        string
	Description string
	DependsOn   []string
	Execute     func(context.Context) error
}
