package orchestrator

import "errors"

// validateGraph rejects dependency cycles using Kahn's topological algorithm.
func validateGraph(g *graph) error {
	indegree := make([]int, len(g.dependencies))
	queue := make([]int, 0, len(g.dependencies))

	for i, dependencies := range g.dependencies {
		indegree[i] = len(dependencies)
		if indegree[i] == 0 {
			queue = append(queue, i)
		}
	}

	visited := 0
	for head := 0; head < len(queue); head++ {
		current := queue[head]
		visited++

		for _, dependent := range g.dependents[current] {
			indegree[dependent]--
			if indegree[dependent] == 0 {
				queue = append(queue, dependent)
			}
		}
	}

	if visited != len(g.dependencies) {
		return errors.New("orchestrator: workflow contains a dependency cycle")
	}

	return nil
}
