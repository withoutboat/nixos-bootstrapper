package orchestrator

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunRespectsDependencies(t *testing.T) {
	var sequence atomic.Int32
	steps := []Step{
		{ID: "finish", DependsOn: []string{"prepare"}, Execute: func(context.Context) error {
			if sequence.Load() != 1 {
				t.Errorf("dependent step started before its dependency completed")
			}
			sequence.Add(1)
			return nil
		}},
		{ID: "prepare", Execute: func(context.Context) error {
			sequence.Add(1)
			return nil
		}},
	}

	result := Run(context.Background(), steps, Options{MaxParallelism: 2})
	if result.Status != WorkflowCompleted {
		t.Fatalf("expected completed workflow, got %s (%v)", result.Status, result.Err)
	}
	for _, step := range result.Steps {
		if step.Status != StatusCompleted {
			t.Errorf("step %q status = %s, want completed", step.ID, step.Status)
		}
	}
}

func TestRunExecutesIndependentStepsInParallel(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	steps := []Step{
		{ID: "one", Execute: func(context.Context) error {
			started <- struct{}{}
			<-release
			return nil
		}},
		{ID: "two", Execute: func(context.Context) error {
			started <- struct{}{}
			<-release
			return nil
		}},
	}

	done := make(chan Result, 1)
	go func() {
		done <- Run(context.Background(), steps, Options{MaxParallelism: 2})
	}()

	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			close(release)
			t.Fatal("independent steps were not started concurrently")
		}
	}
	close(release)

	select {
	case result := <-done:
		if result.Status != WorkflowCompleted {
			t.Fatalf("expected completed workflow, got %s (%v)", result.Status, result.Err)
		}
	case <-time.After(time.Second):
		t.Fatal("workflow did not finish")
	}
}

func TestRunStopsSchedulingButWaitsForRunningIndependentStep(t *testing.T) {
	failureObserved := make(chan struct{})
	independentStarted := make(chan struct{})
	releaseIndependent := make(chan struct{})

	steps := []Step{
		{ID: "fails", Execute: func(context.Context) error {
			<-independentStarted
			close(failureObserved)
			return errors.New("disk operation failed")
		}},
		{ID: "independent", Execute: func(context.Context) error {
			close(independentStarted)
			<-failureObserved
			<-releaseIndependent
			return nil
		}},
		{ID: "dependent", DependsOn: []string{"fails"}, Execute: func(context.Context) error {
			t.Error("dependent step must not run")
			return nil
		}},
		{ID: "not-started", Execute: func(context.Context) error {
			t.Error("scheduler must not start new work after failure")
			return nil
		}},
	}

	done := make(chan Result, 1)
	go func() {
		done <- Run(context.Background(), steps, Options{MaxParallelism: 2})
	}()

	select {
	case <-failureObserved:
	case <-time.After(time.Second):
		close(releaseIndependent)
		t.Fatal("failure was not triggered")
	}

	select {
	case result := <-done:
		close(releaseIndependent)
		t.Fatalf("workflow returned before independent work finished: %+v", result)
	default:
	}

	close(releaseIndependent)
	select {
	case result := <-done:
		if result.Status != WorkflowFailed {
			t.Fatalf("expected failed workflow, got %s", result.Status)
		}
		if result.Steps[0].Status != StatusFailed {
			t.Errorf("failing step status = %s, want failed", result.Steps[0].Status)
		}
		if result.Steps[1].Status != StatusCompleted {
			t.Errorf("independent step status = %s, want completed", result.Steps[1].Status)
		}
		if result.Steps[2].Status != StatusSkipped || result.Steps[3].Status != StatusSkipped {
			t.Errorf("unstarted steps should be skipped, got dependent=%s pending=%s", result.Steps[2].Status, result.Steps[3].Status)
		}
		if result.Err == nil || !strings.Contains(result.Err.Error(), "disk operation failed") {
			t.Errorf("primary failure was not preserved: %v", result.Err)
		}
	case <-time.After(time.Second):
		t.Fatal("workflow did not finish after independent work was released")
	}
}

func TestBuildGraphRejectsInvalidWorkflows(t *testing.T) {
	tests := []struct {
		name  string
		steps []Step
		want  string
	}{
		{name: "empty", want: "at least one"},
		{name: "empty ID", steps: []Step{{Execute: func(context.Context) error { return nil }}}, want: "empty ID"},
		{name: "duplicate ID", steps: []Step{
			{ID: "same", Execute: func(context.Context) error { return nil }},
			{ID: "same", Execute: func(context.Context) error { return nil }},
		}, want: "duplicate"},
		{name: "unknown dependency", steps: []Step{
			{ID: "a", DependsOn: []string{"missing"}, Execute: func(context.Context) error { return nil }},
		}, want: "unknown step"},
		{name: "duplicate dependency", steps: []Step{
			{ID: "a", Execute: func(context.Context) error { return nil }},
			{ID: "b", DependsOn: []string{"a", "a"}, Execute: func(context.Context) error { return nil }},
		}, want: "duplicate dependency"},
		{name: "self dependency", steps: []Step{
			{ID: "a", DependsOn: []string{"a"}, Execute: func(context.Context) error { return nil }},
		}, want: "cannot depend on itself"},
		{name: "cycle", steps: []Step{
			{ID: "a", DependsOn: []string{"b"}, Execute: func(context.Context) error { return nil }},
			{ID: "b", DependsOn: []string{"a"}, Execute: func(context.Context) error { return nil }},
		}, want: "cycle"},
		{name: "missing Execute", steps: []Step{{ID: "a"}}, want: "no Execute"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := buildGraph(test.steps)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("buildGraph error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestBuildGraphStoresBothDependencyDirections(t *testing.T) {
	steps := []Step{
		{ID: "prepare", Execute: func(context.Context) error { return nil }},
		{ID: "format", DependsOn: []string{"prepare"}, Execute: func(context.Context) error { return nil }},
		{ID: "mount", DependsOn: []string{"prepare", "format"}, Execute: func(context.Context) error { return nil }},
	}

	g, err := buildGraph(steps)
	if err != nil {
		t.Fatalf("buildGraph returned error: %v", err)
	}

	wantDependencies := [][]int{{}, {0}, {0, 1}}
	wantDependents := [][]int{{1, 2}, {2}, {}}
	if !equalIndexes(g.dependencies, wantDependencies) {
		t.Errorf("dependencies = %v, want %v", g.dependencies, wantDependencies)
	}
	if !equalIndexes(g.dependents, wantDependents) {
		t.Errorf("dependents = %v, want %v", g.dependents, wantDependents)
	}
}

func TestRunHonorsExternalCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	steps := []Step{{ID: "long-running", Execute: func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}}}

	done := make(chan Result, 1)
	go func() {
		done <- Run(ctx, steps, Options{MaxParallelism: 1})
	}()
	<-started
	cancel()

	select {
	case result := <-done:
		if result.Status != WorkflowInterrupted {
			t.Fatalf("expected interrupted workflow, got %s", result.Status)
		}
		if result.Steps[0].Status != StatusInterrupted {
			t.Fatalf("expected interrupted step, got %s", result.Steps[0].Status)
		}
	case <-time.After(time.Second):
		t.Fatal("workflow did not stop after context cancellation")
	}
}

func equalIndexes(got, want [][]int) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if len(got[i]) != len(want[i]) {
			return false
		}
		for j := range got[i] {
			if got[i][j] != want[i][j] {
				return false
			}
		}
	}
	return true
}
