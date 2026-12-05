package orchestrator

import (
	"errors"
	"fmt"
)

var ErrUndeclaredDependency = errors.New("dependency is not declared")

type dependencyStates struct {
	allowed map[string]any
}

func (s dependencyStates) Dependency(id string) (any, error) {
	state, ok := s.allowed[id]
	if !ok {
		return nil, fmt.Errorf("orchestrator: %w: %q", ErrUndeclaredDependency, id)
	}
	return state, nil
}
