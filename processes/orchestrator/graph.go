package orchestrator

// graph stores workflow dependencies as indexes into the original step slice.
// Keeping both directions makes readiness checks and dependent-branch
// traversal efficient without exposing graph internals to applications.
type graph struct {
	dependencies [][]int
	dependents   [][]int
}
