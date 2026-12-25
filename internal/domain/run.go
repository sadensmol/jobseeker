package domain

import "time"

type RunID int64

// RunKind tells the daily digest from an on-demand one; only daily runs decide whether today's digest is done.
type RunKind string

const (
	RunKindDaily RunKind = "daily"
	RunKindShow  RunKind = "show"
)

type RunStatus string

const (
	RunRunning RunStatus = "running"
	RunDone    RunStatus = "done"
	RunFailed  RunStatus = "failed"
)

type Run struct {
	ID        RunID
	Status    RunStatus
	StartedAt time.Time
}
