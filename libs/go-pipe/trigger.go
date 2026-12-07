package gopipe

// Trigger is the run-trigger seam. v1 ships ManualTrigger only; schedule and
// webhook triggers are reserved for later and will implement this interface.
type Trigger interface {
	Kind() string
}

// ManualTrigger is the only v1 trigger: a pipe is run explicitly via Engine.Run
// or the admin API.
type ManualTrigger struct{}

// Kind implements Trigger.
func (ManualTrigger) Kind() string { return "manual" }

var _ Trigger = ManualTrigger{}
