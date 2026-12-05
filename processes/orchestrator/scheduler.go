package orchestrator

// scheduler determines which steps are eligible to start. It does not execute
// steps or own their lifecycle; execution remains the responsibility of
// execution.
type scheduler struct {
	graph *graph
}

func newScheduler(g *graph) scheduler {
	return scheduler{graph: g}
}

// markReady moves pending steps whose dependencies have all completed to Ready.
func (s scheduler) markReady(results []StepResult) {
	for i := range results {
		if results[i].Status != StatusPending {
			continue
		}
		if s.dependenciesCompleted(i, results) {
			results[i].Status = StatusReady
		}
	}
}

// readySteps returns ready steps in declaration order, bounded by available
// execution capacity.
func (s scheduler) readySteps(results []StepResult, capacity int) []int {
	if capacity <= 0 {
		return nil
	}

	ready := make([]int, 0, capacity)
	for i := range results {
		if results[i].Status != StatusReady {
			continue
		}

		ready = append(ready, i)
		if len(ready) == capacity {
			break
		}
	}

	return ready
}

func (s scheduler) dependenciesCompleted(stepIndex int, results []StepResult) bool {
	for _, dependency := range s.graph.dependencies[stepIndex] {
		if results[dependency].Status != StatusCompleted {
			return false
		}
	}
	return true
}
