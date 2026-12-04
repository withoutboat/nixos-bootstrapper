package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"
)

// Step is one node in a workflow DAG. Execute must return only after its work
// has reached a known outcome and should honor ctx at safe cancellation points.
type Step struct {
	ID          string
	Name        string
	Description string
	DependsOn   []string
	Execute     func(context.Context) error
}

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

// Options configures the executor.
type Options struct {
	// MaxParallelism limits the number of concurrently executing steps.
	// Values less than one use GOMAXPROCS.
	MaxParallelism int
}

// StepResult is an immutable result for one step.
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

type stepCompletion struct {
	index int
	err   error
	ended time.Time
}

// Run validates and executes a workflow. Independent ready steps run in
// parallel, while dependencies are always respected.
//
// On the first observed step failure, scheduling stops immediately. Pending
// work is skipped, but already-running independent steps are allowed to
// finish. Their errors are recorded without replacing the primary failure.
func Run(ctx context.Context, steps []Step, options Options) Result {
	started := time.Now()
	result := Result{
		Status:    WorkflowCompleted,
		StartedAt: started,
		Steps:     make([]StepResult, len(steps)),
	}

	if ctx == nil {
		result.Status = WorkflowFailed
		result.Err = errors.New("orchestrator: context must not be nil")
		result.EndedAt = time.Now()
		return result
	}

	dependencies, validationErr := validate(steps)
	if validationErr != nil {
		result.Status = WorkflowFailed
		result.Err = validationErr
		result.EndedAt = time.Now()
		return result
	}

	parallelism := options.MaxParallelism
	if parallelism < 1 {
		parallelism = runtime.GOMAXPROCS(0)
		if parallelism < 1 {
			parallelism = 1
		}
	}

	for i := range steps {
		result.Steps[i] = StepResult{ID: steps[i].ID, Status: StatusPending}
	}

	completions := make(chan stepCompletion, len(steps))
	running := 0
	stopped := false
	primaryErr := error(nil)
	interrupted := false

	markUnstartedSkipped := func() {
		for i := range result.Steps {
			if result.Steps[i].Status == StatusPending || result.Steps[i].Status == StatusReady {
				result.Steps[i].Status = StatusSkipped
			}
		}
	}

	for {
		if !stopped && ctx.Err() != nil {
			stopped = true
			interrupted = true
			markUnstartedSkipped()
		}

		// Scan in declaration order so simultaneously-ready steps are started
		// deterministically, regardless of map iteration order.
		if !stopped {
			for i := range steps {
				if running >= parallelism {
					break
				}
				if result.Steps[i].Status != StatusPending {
					continue
				}
				if !dependenciesCompleted(dependencies[i], result.Steps) {
					continue
				}

				result.Steps[i].Status = StatusReady
				result.Steps[i].Status = StatusRunning
				result.Steps[i].StartedAt = time.Now()
				running++

				go func(index int, execute func(context.Context) error) {
					err := execute(ctx)
					completions <- stepCompletion{index: index, err: err, ended: time.Now()}
				}(i, steps[i].Execute)
			}
		}

		if running == 0 {
			break
		}

		completion := <-completions
		running--

		stepResult := &result.Steps[completion.index]
		stepResult.EndedAt = completion.ended
		if completion.err == nil {
			if ctx.Err() != nil {
				stepResult.Status = StatusInterrupted
				stepResult.Err = ctx.Err()
				interrupted = true
				if !stopped {
					stopped = true
					markUnstartedSkipped()
				}
			} else {
				stepResult.Status = StatusCompleted
			}
			continue
		}

		stepResult.Err = completion.err
		if ctx.Err() != nil && errors.Is(completion.err, context.Canceled) {
			stepResult.Status = StatusInterrupted
			interrupted = true
			if !stopped {
				stopped = true
				markUnstartedSkipped()
			}
			continue
		}

		stepResult.Status = StatusFailed
		if primaryErr == nil {
			primaryErr = fmt.Errorf("step %q failed: %w", stepResult.ID, completion.err)
		}
		if !stopped {
			stopped = true
			markUnstartedSkipped()
		}
	}

	result.EndedAt = time.Now()
	result.Err = primaryErr
	switch {
	case primaryErr != nil:
		result.Status = WorkflowFailed
	case interrupted || ctx.Err() != nil:
		result.Status = WorkflowInterrupted
		result.Err = ctx.Err()
	default:
		result.Status = WorkflowCompleted
	}
	return result
}

func dependenciesCompleted(dependencies []int, results []StepResult) bool {
	for _, dependency := range dependencies {
		if results[dependency].Status != StatusCompleted {
			return false
		}
	}
	return true
}

func validate(steps []Step) ([][]int, error) {
	if len(steps) == 0 {
		return nil, errors.New("orchestrator: workflow must contain at least one step")
	}

	indices := make(map[string]int, len(steps))
	for i, step := range steps {
		if step.ID == "" {
			return nil, fmt.Errorf("orchestrator: step at index %d has an empty ID", i)
		}
		if _, exists := indices[step.ID]; exists {
			return nil, fmt.Errorf("orchestrator: duplicate step ID %q", step.ID)
		}
		if step.Execute == nil {
			return nil, fmt.Errorf("orchestrator: step %q has no Execute function", step.ID)
		}
		indices[step.ID] = i
	}

	dependencies := make([][]int, len(steps))
	dependents := make([][]int, len(steps))
	indegree := make([]int, len(steps))

	for i, step := range steps {
		seen := make(map[string]struct{}, len(step.DependsOn))
		for _, dependencyID := range step.DependsOn {
			if _, duplicate := seen[dependencyID]; duplicate {
				return nil, fmt.Errorf("orchestrator: step %q has duplicate dependency %q", step.ID, dependencyID)
			}
			seen[dependencyID] = struct{}{}

			dependencyIndex, exists := indices[dependencyID]
			if !exists {
				return nil, fmt.Errorf("orchestrator: step %q depends on unknown step %q", step.ID, dependencyID)
			}
			if dependencyIndex == i {
				return nil, fmt.Errorf("orchestrator: step %q cannot depend on itself", step.ID)
			}
			dependencies[i] = append(dependencies[i], dependencyIndex)
			dependents[dependencyIndex] = append(dependents[dependencyIndex], i)
			indegree[i]++
		}
	}

	queue := make([]int, 0, len(steps))
	for i, degree := range indegree {
		if degree == 0 {
			queue = append(queue, i)
		}
	}
	visited := 0
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		visited++
		for _, dependent := range dependents[current] {
			indegree[dependent]--
			if indegree[dependent] == 0 {
				queue = append(queue, dependent)
			}
		}
	}
	if visited != len(steps) {
		return nil, errors.New("orchestrator: workflow contains a dependency cycle")
	}

	return dependencies, nil
}
