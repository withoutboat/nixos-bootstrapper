package orchestrator

// Status describes the lifecycle of a step.
type Status string

const (
	StatusPending     Status = "pending"
	StatusReady       Status = "ready"
	StatusRunning     Status = "running"
	StatusWaiting     Status = "waiting"
	StatusCompleted   Status = "completed"
	StatusFailed      Status = "failed"
	StatusSkipped     Status = "skipped"
	StatusInterrupted Status = "interrupted"
)

// WorkflowStatus describes the lifecycle of a workflow execution.
type WorkflowStatus string

const (
	WorkflowCompleted   WorkflowStatus = "completed"
	WorkflowFailed      WorkflowStatus = "failed"
	WorkflowInterrupted WorkflowStatus = "interrupted"
)
