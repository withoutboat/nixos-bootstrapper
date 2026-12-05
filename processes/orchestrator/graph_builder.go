package orchestrator

import (
	"errors"
	"fmt"
)

func buildGraph(steps []Step) (*graph, error) {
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
		if step.Execute == nil && step.ExecuteWithState == nil {
			return nil, fmt.Errorf("orchestrator: step %q has no Execute function", step.ID)
		}
		if step.Execute != nil && step.ExecuteWithState != nil {
			return nil, fmt.Errorf("orchestrator: step %q must define only one execution function", step.ID)
		}
		indices[step.ID] = i
	}

	g := &graph{
		dependencies: make([][]int, len(steps)),
		dependents:   make([][]int, len(steps)),
	}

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

			g.dependencies[i] = append(g.dependencies[i], dependencyIndex)
			g.dependents[dependencyIndex] = append(g.dependents[dependencyIndex], i)
		}
	}

	if err := validateGraph(g); err != nil {
		return nil, err
	}

	return g, nil
}
