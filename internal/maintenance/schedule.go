package maintenance

import (
	"context"
	"fmt"
	"time"

	"github.com/agm650/TrainPilot-server/internal/clock"
)

// NextDailyRun selects the first valid instant at/after the requested wall time
// on each local date. This handles gaps and picks only the first repeated time.
func NextDailyRun(after time.Time, runAt string, location *time.Location) (time.Time, error) {
	target, err := time.Parse("15:04", runAt)
	if err != nil {
		return time.Time{}, ErrInvalidRequest
	}
	if location == nil {
		location = time.Local
	}
	local := after.In(location)
	for day := 0; day < 4; day++ {
		date := local.AddDate(0, 0, day)
		y, m, d := date.Date()
		start := time.Date(y, m, d, 0, 0, 0, 0, location).Add(-3 * time.Hour)
		for i := 0; i < 30*60; i++ {
			instant := start.Add(time.Duration(i) * time.Minute)
			wall := instant.In(location)
			wy, wm, wd := wall.Date()
			if wy != y || wm != m || wd != d {
				continue
			}
			if wall.Hour()*60+wall.Minute() < target.Hour()*60+target.Minute() {
				continue
			}
			if instant.After(after) {
				return instant, nil
			}
			break // Never choose a second occurrence on an already elapsed local date.
		}
	}
	return time.Time{}, fmt.Errorf("no local maintenance time available")
}

func waitUntil(ctx context.Context, c clock.Clock, at time.Time) error {
	if timer, ok := c.(interface {
		WaitUntil(context.Context, time.Time) error
	}); ok {
		return timer.WaitUntil(ctx, at)
	}
	delay := at.Sub(c.Now())
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
