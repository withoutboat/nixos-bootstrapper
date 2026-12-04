# Orchestrator architecture

Status: proposed contract, ready for implementation in a follow-up change.

This document records the agreed architecture and runtime semantics for the workflow orchestrator. It deliberately does not migrate the existing installer or change the current executable entrypoint.

## Repository structure

Keep `main.go` at the repository root. Do not introduce `cmd/` or `internal/`.

```text
.
├── main.go
├── application/
│   ├── installation/
│   ├── recovery/
│   └── diagnostics/
├── processes/
│   ├── orchestrator/
│   ├── disk/
│   ├── security/
│   ├── hardware/
│   └── nixos/
└── foundation/
    ├── process/
    ├── filesystem/
    ├── concurrency/
    ├── logging/
    └── events/
```

Directories inside a layer are Go packages. A package may contain multiple files grouped by responsibility; avoid unnecessary nested packages.

### Dependency direction

```text
main -> application -> processes -> foundation
                  \--------------> foundation
```

- `application` defines concrete scenarios and owns their typed state.
- `processes` contains reusable operations and the generic orchestrator.
- `foundation` contains technical mechanisms such as process execution, filesystem access, concurrency primitives, logging and event delivery.
- `processes/orchestrator` must not import application packages, Bubble Tea, or installer-specific commands.
- The UI displays application state and forwards user actions; it does not own workflow logic.

Prefer concrete structs and functions. Add interfaces only where a real substitution or boundary requires one, and define an interface at its point of use.

## Orchestrator responsibilities

The orchestrator is a generic, bounded-concurrency executor of a directed acyclic graph (DAG). It is not an installation-specific step list.

A workflow definition belongs to its application package. Each step has a stable ID, display metadata, dependencies, an execution function and, where required, a reconciliation function.

Conceptual step definition:

```go
type Step struct {
    ID          string
    Name        string
    Description string
    DependsOn   []string

    Execute  func(context.Context, *StepRuntime) error
    Reconcile func(context.Context, *StepRuntime) (ReconcileResult, error)
}
```

The exact public API should remain small. Do not add a plugin system, reflection-based dependency injection, a general-purpose event bus, or a generic mutable `map[string]any` workflow context.

### Graph validation

Validate the complete graph before starting any work:

- step IDs must be non-empty and unique;
- every dependency must reference an existing step;
- duplicate dependencies are rejected;
- cycles are rejected;
- an empty workflow is rejected.

Execution order is determined by dependencies, not by the order of steps in the input slice. Among simultaneously ready steps, use a deterministic order (for example, declaration order) to make runs and tests reproducible.

Limit concurrent execution with a configured `MaxParallelism`.

### Dependency and state rules

A step becomes runnable only after every dependency is `Completed`.

Recommended statuses:

- `Pending`: not started;
- `Ready`: dependencies are complete and the scheduler may start it;
- `Running`: execution function is active;
- `Waiting`: execution is waiting for a user response;
- `Completed`: execution succeeded;
- `Failed`: execution returned an error;
- `Skipped`: execution was not started because the workflow stopped or a dependency failed;
- `Interrupted`: execution was in progress when the process stopped, so its external side effects are unknown.

A failed dependency prevents its descendants from running. Independent branches are handled according to the workflow's failure policy.

## Fixed execution semantics

The following choices are agreed and are not configuration switches for the initial implementation.

### Parallel execution

- Start independent ready steps concurrently.
- Never exceed `MaxParallelism`.
- Do not start a dependent step until all its dependencies have completed successfully.
- A `Waiting` step does not block independent ready steps.

### Failure: fail-fast with independent-branch completion

A step failure is a critical workflow failure: it immediately closes the scheduler to any new work. However, it must not indiscriminately cancel already-running independent work.

When a step fails:

1. Record the failing step as `Failed` and preserve its error as the primary workflow error.
2. Immediately stop scheduling **all** new steps. No pending step is started after the failure is observed.
3. Identify the failed step's transitive dependents (all descendants in the DAG). Signal cancellation to work belonging to that dependent branch. A dependent step that has not started is marked `Skipped`; if dependent work is already active through a composite operation, it receives cancellation through its scoped context and is marked `Interrupted` if its external outcome is uncertain.
4. Do **not** cancel already-running steps that are independent of the failed branch. Let them finish normally and record their actual result.
5. Mark every other step that was still pending/ready and will not be started as `Skipped`.
6. Wait for all running independent work and any cancellation-aware dependent work to return. Do not abandon goroutines.
7. Finish the workflow as failed, retaining the original triggering error. Secondary cancellation errors must not replace it.

The cancellation signal is scoped to the failed step's dependent branch; it is not a global cancellation of the workflow context. The scheduler's stop-scheduling state is separate from step execution contexts.

With strict DAG scheduling, a normal dependent step cannot start before all its dependencies have completed successfully. The branch-scoped cancellation rule still applies to nested/composite operations and any already-running work explicitly registered as part of that dependent branch. It also defines the behavior if the execution model later supports finer-grained sub-steps.

Steps must observe cancellation at safe boundaries. Destructive operations should be designed with explicit safe boundaries and reconciliation; cancellation does not roll back external side effects. Independent running operations are allowed to complete even though the overall workflow will ultimately be failed.

### Waiting: continue

A step may issue a request for user input and enter `Waiting`. While it waits:

- independent ready steps may continue;
- descendants of the waiting step remain blocked;
- the application presents the request through the UI and forwards the response to the orchestrator;
- a response is correlated by a stable request ID.

The orchestrator must not depend on Bubble Tea or any other UI framework.

Request and response payloads should use an explicit serialized representation (for example, `json.RawMessage`) rather than a shared mutable generic map. Mark sensitive requests explicitly. Passwords, PINs, passphrases, recovery material and temporary keys must never be logged or written to checkpoints. Sensitive request payloads are not persisted; after restart the application must request them again.

### Pause: global, cooperative

Pause is global: no new step may start, and every running step must observe the pause at its next safe checkpoint.

A Go function cannot be safely suspended or preempted by the orchestrator. Therefore:

- the orchestrator exposes a cooperative wait point through `StepRuntime` (for example, `WaitIfPaused(ctx)`);
- step implementations call it only at safe boundaries;
- a step that is blocked in an external command or does not reach a checkpoint may not pause immediately;
- resume releases all steps waiting at those checkpoints and allows scheduling to continue.

Do not implement pause by treating context cancellation as suspension. Cancellation and pause are different operations.

### Interrupted recovery: reconcile

Never automatically retry an `Interrupted` step.

On restore, the application supplies scenario-specific reconciliation logic that inspects the actual machine/system state and returns one of these outcomes:

- `Completed`: the intended effect is already present; mark the step completed;
- `Retry`: reconciliation proves the effect did not happen and rerunning is safe; return the step to pending;
- `Abort`: the state is ambiguous or unsafe; stop and require explicit recovery.

Reconciliation is application/process logic. The generic orchestrator coordinates the outcome but does not know about disks, partitions, LUKS, NixOS, or other domain-specific state.

## Checkpoint and restore

The orchestrator owns the in-memory execution state and exposes an immutable snapshot. The application owns when and where snapshots are persisted. The foundation layer may provide generic atomic file writing, but the orchestrator must not choose filesystem paths or perform file I/O.

A checkpoint should contain:

- execution ID;
- workflow ID and workflow-definition version;
- checkpoint schema version;
- overall execution status and timestamps;
- each stable step ID, status and timestamps;
- serializable non-sensitive request metadata needed to restore waiting work.

A checkpoint must not contain secrets or arbitrary process memory. Business outputs remain in typed application-owned state and are persisted by the application when needed.

Persist after meaningful transitions: execution start, step start, waiting/request creation, step completion/failure, cancellation/interruption and workflow completion. Snapshot creation must be consistent with concurrent state transitions.

Restore rules:

- `Completed` remains completed;
- `Pending` remains pending;
- persisted `Running` becomes `Interrupted`;
- `Waiting` is restored only when its request metadata is safe and serializable; sensitive input must be requested again;
- `Failed` is not silently retried and requires an application-level recovery decision.

Reject incompatible workflow IDs/versions or unknown step IDs unless an explicit migration is supplied. Do not silently map old checkpoint state onto a changed workflow.

## State ownership and concurrency

Do not pass a shared mutable installation-state map to concurrent steps.

Application packages own typed scenario state and define how step inputs/outputs are shared. Prefer disjoint step outputs or explicit synchronization. The orchestrator owns only scheduling state, statuses, request correlation and execution lifecycle.

A snapshot must be safe to read while steps are running. Internal state transitions need a clear synchronization strategy (a single scheduler owner or carefully scoped locking); callers must not receive mutable references to internal maps or slices.

## Bubble Tea integration

Bubble Tea remains an adapter, not an orchestrator dependency.

The application translates orchestrator events/requests into UI messages and translates user responses back into orchestrator calls. Interactive external commands such as `systemd-cryptenroll` must be run through the current terminal using the UI/application adapter (for example, Bubble Tea's process execution support), not by the generic orchestrator.

## Suggested package files

Keep files flat inside the package and split only by responsibility:

```text
processes/orchestrator/
  orchestrator.go
  step.go
  runtime.go
  state.go
  checkpoint.go
  event.go
  request.go
  errors.go
```

## Implementation sequence

1. Implement and test graph validation and deterministic DAG scheduling.
2. Add bounded parallel execution and fail-fast cancellation.
3. Add request/response handling with `Waiting` while independent branches continue.
4. Add cooperative global pause/resume.
5. Add snapshots, checkpoint schema validation and restore.
6. Add reconciliation for interrupted steps.
7. Migrate the existing installation scenario into `application/installation` without changing the binary name, command-line arguments, environment contract, entrypoint, installation sequence, defaults or user-visible behavior.

Each stage should build and pass `go test ./...`. Do not keep a second legacy installation implementation after migration; route the existing scenario through the new orchestrator.
