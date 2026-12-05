package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type stepCompletion struct {
	index int
	err   error
	ended time.Time
}

type execution struct {
	ctx         context.Context
	steps       []Step
	scheduler   scheduler
	parallelism int

	result     Result
	completions chan stepCompletion
	running    int
	stopped    bool
	interrupted bool
	primaryErr error
}

func newExecution(ctx context.Context, steps []Step, g *graph, options Options, started time.Time) *execution {
	results := make([]StepResult, len(steps))
	for i := range steps {
		results[i] = StepResult{
			ID:     steps[i].ID,
			Status: StatusPending,
		}
	}

	return &execution{
		ctx:         ctx,
		steps:       steps,
		scheduler:   newScheduler(g),
		parallelism: options.parallelism(),
		result: Result{
			Status:    WorkflowCompleted,
			StartedAt: started,
			Steps:     results,
		},
		completions: make(chan stepCompletion, len(steps)),
	}
}

func (e *execution) run() Result {
	for {
		e.stopIfContextCanceled()

		if !e.stopped {
			e.scheduler.markReady(e.result.Steps)
			ready := e.scheduler.readySteps(e.result.Steps, e.parallelism-e.running)
			for _, index := range ready {
				e.startStep(index)
			}
		}

		if e.running == 0 {
			break
		}

		e.handleCompletion(<-e.completions)
	}

	return e.finish()
}

func (e *execution) startStep(index int) {
	step := &e.result.Steps[index]
	step.Status = StatusRunning
	step.StartedAt = time.Now()
	e.running++

	execute := e.steps[index].Execute
	go func() {
		err := execute(e.ctx)
		e.completions <- stepCompletion{
			index: index,
			err:   err,
			ended: time.Now(),
		}
	}()
}

func (e *execution) handleCompletion(completion stepCompletion) {
	e.running--

	step := &e.result.Steps[completion.index]
	step.EndedAt = completion.ended

	ctxErr := e.ctx.Err()
	if completion.err == nil {
		if ctxErr != nil {
			step.Status = StatusInterrupted
			step.Err = ctxErr
			e.stopForInterruption()
		} else {
			step.Status = StatusCompleted
		}
		return
	}

	step.Err = completion.err
	if ctxErr != nil && errors.Is(completion.err, ctxErr) {
		step.Status = StatusInterrupted
		step.Err = ctxErr
		e.stopForInterruption()
		return
	}

	step.Status = StatusFailed
	if e.primaryErr == nil {
		e.primaryErr = fmt.Errorf("step %q failed: %w", step.ID, completion.err)
	}
	if !e.stopped {
		e.stopped = true
		e.skipUnstartedSteps()
	}
}

func (e *execution) stopIfContextCanceled() {
	if !e.stopped && e.ctx.Err() != nil {
		e.stopForInterruption()
	}
}

func (e *execution) stopForInterruption() {
	e.stopped = true
	e.interrupted = true
	e.skipUnstartedSteps()
}

func (e *execution) skipUnstartedSteps() {
	for i := range e.result.Steps {
		status := e.result.Steps[i].Status
		if status == StatusPending || status == StatusReady {
			e.result.Steps[i].Status = StatusSkipped
		}
	}
}

func (e *execution) finish() Result {
	e.result.EndedAt = time.Now()
	e.result.Err = e.primaryErr

	switch {
	case e.primaryErr != nil:
		e.result.Status = WorkflowFailed
	case e.interrupted || e.ctx.Err() != nil:
		e.result.Status = WorkflowInterrupted
		e.result.Err = e.ctx.Err()
	default:
		e.result.Status = WorkflowCompleted
	}

	return e.result
}
