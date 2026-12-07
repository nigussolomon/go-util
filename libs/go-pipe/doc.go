// Package gopipe provides a declarative, read-only data pipe: connect to a remote
// system (REST API, external database, or uploaded CSV), authenticate per that
// system's requirements, map the remote schema onto a local model, and land the
// result in an isolated, disposable GORM database — while the audit ledger and
// pipe definitions survive.
//
// The guiding invariant is two persistence planes: a disposable data plane
// (landing tables, identity map, quarantine) that can be thrown away and rebuilt,
// and a durable control + audit plane (definitions, run metadata, audit ledger).
//
// Behavioral spec: docs/requirements/go-pipe.md. Implementation plan:
// docs/PLAN-GO-PIPE.md.
package gopipe
