package gopipe

import "time"

// Pipe is the public view of a registered pipe definition.
type Pipe struct {
	ID        string
	Name      string
	Version   int
	Status    string
	ProjectID string
}

// RunCounts are the per-run record counts. They are metadata only — no data that
// moved is ever returned by the engine.
type RunCounts struct {
	Pulled   int
	Written  int
	Rejected int
	Failed   int
}

// Run is the public view of one execution. It mirrors the durable pipe_runs row
// and carries only status/counts, never the landed data.
type Run struct {
	ID         string
	PipeID     string
	Status     string
	Counts     RunCounts
	Watermark  string
	Error      string
	StartedAt  time.Time
	FinishedAt time.Time
}
