package orchestrator

import "runtime"

// Options configures the executor.
type Options struct {
	// MaxParallelism limits the number of concurrently executing steps.
	// Values less than one use GOMAXPROCS.
	MaxParallelism int
}

func (o Options) parallelism() int {
	if o.MaxParallelism > 0 {
		return o.MaxParallelism
	}

	parallelism := runtime.GOMAXPROCS(0)
	if parallelism < 1 {
		return 1
	}
	return parallelism
}
