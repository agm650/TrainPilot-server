package maintenance

import (
	"testing"
	"time"
)

func TestNextDailyRunUsesLocalCalendarAcrossDST(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, after, clock, want string }{
		{"before", "2026-03-07T05:30:00Z", "01:00", "2026-03-07T06:00:00Z"},
		{"next-date", "2026-03-07T06:00:00Z", "01:00", "2026-03-08T06:00:00Z"},
		{"spring-gap", "2026-03-08T05:00:00Z", "02:30", "2026-03-08T07:00:00Z"},
		{"first-repeated-time", "2026-11-01T04:30:00Z", "01:00", "2026-11-01T05:00:00Z"},
		{"no-second-repeated-time", "2026-11-01T05:30:00Z", "01:00", "2026-11-02T06:00:00Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after, _ := time.Parse(time.RFC3339, tc.after)
			want, _ := time.Parse(time.RFC3339, tc.want)
			got, err := NextDailyRun(after, tc.clock, ny)
			if err != nil || !got.Equal(want) {
				t.Fatal(got, want, err)
			}
		})
	}
}
