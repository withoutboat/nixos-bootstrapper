package orchestrator

import (
	"context"
	"errors"
	"time"
)

// Run executes a workflow. Independent ready steps run in parallel, while
// dependencies are always respected.
//
// On the first observed step failure, scheduling stops immediately. Pending
// work is skipped, but already-running independent steps are allowed to
// finish. Their errors are recorded without replacing the primary failure.
func Run(ctx context.Context, steps []Step, options Options) Result {
	started := time.Now()

	if ctx == nil {
		return failedResult(started, len(steps), errors.New("orchestrator: context must not be nil"))
	}

	graph, err := buildGraph(steps)
	if err != nil {
		return failedResult(started, len(steps), err)
	}

	return newExecution(ctx, steps, graph, options, started).run()
}

func failedResult(started time.Time, stepCount int, err error) Result {
	return Result{
		Status:    WorkflowFailed,
		StartedAt: started,
		EndedAt:   time.Now(),
		Steps:     make([]StepResult, stepCount),
		Err:       err,
	}
}
