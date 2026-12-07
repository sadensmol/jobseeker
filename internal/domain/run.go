package domain

import "time"

type RunID int64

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
