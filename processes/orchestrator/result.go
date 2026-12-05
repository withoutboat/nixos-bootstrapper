package orchestrator

import "time"

// StepResult contains the outcome and optional published state of one step.
// State is available only when the step completed successfully.
type StepResult struct {
	ID        string
	Status    Status
	StartedAt time.Time
	EndedAt   time.Time
	State     any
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
