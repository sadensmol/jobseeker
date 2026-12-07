package scheduler

import (
	"fmt"
	"time"
)

var clockFloor = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

type DailyTime struct{ Hour, Minute int }

func ParseDailyTime(s string) (DailyTime, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return DailyTime{}, fmt.Errorf("cannot parse daily time %q: %w", s, err)
	}
	return DailyTime{Hour: t.Hour(), Minute: t.Minute()}, nil
}

func (d DailyTime) slot(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), d.Hour, d.Minute, 0, 0, now.Location())
}

// DigestDue expects now in the digest zone: today's digest is due from its time on, until a digest starts.
// A digest missed while the bot was off is due when it starts later that day.
func DigestDue(now time.Time, at DailyTime, lastStarted time.Time) bool {
	slot := at.slot(now)
	return !now.Before(slot) && lastStarted.Before(slot)
}

func ClockSane(now time.Time) bool {
	return now.After(clockFloor)
}
