package orchestrator

import "time"

// StepResult contains the outcome of one step.
type StepResult struct {
	ID        string
	Status    Status
	StartedAt time.Time
	EndedAt   time.Time
	Err       error
}

// Result is the final state of a workflow execution.
type Result struct {
	Status    WorkflowStatus
	StartedAt time.Time
	EndedAt   time.Time
	Steps     []StepResult
	Err       error
}
