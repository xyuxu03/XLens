package cronexpr

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, time.UTC)
	if err != nil {
		panic(err)
	}
	return t
}

func TestParseErrors(t *testing.T) {
	for _, bad := range []string{"", "* * * *", "* * * * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *", "* * * * 8", "a * * * *", "*/0 * * * *", "@bogus"} {
		_, err := Parse(bad)
		require.Error(t, err, "expr %q should fail", bad)
	}
}

func TestNextBasic(t *testing.T) {
	s, err := Parse("*/15 * * * *")
	require.NoError(t, err)
	require.Equal(t, at("2026-01-01 00:15"), s.Next(at("2026-01-01 00:00")))
	require.Equal(t, at("2026-01-01 00:45"), s.Next(at("2026-01-01 00:30")))
	require.Equal(t, at("2026-01-01 01:00"), s.Next(at("2026-01-01 00:45")))
}

func TestNextDaily(t *testing.T) {
	s, _ := Parse("30 2 * * *")
	require.Equal(t, at("2026-01-02 02:30"), s.Next(at("2026-01-01 03:00")))
	require.Equal(t, at("2026-01-01 02:30"), s.Next(at("2026-01-01 00:00")))
}

func TestNextWeeklyAndMonthBounds(t *testing.T) {
	// 2026-01-01 is a Thursday; next Monday 00:00 is 2026-01-05.
	s, _ := Parse("0 0 * * 1")
	require.Equal(t, at("2026-01-05 00:00"), s.Next(at("2026-01-01 00:00")))

	// Month rollover for a specific day-of-month.
	m, _ := Parse("0 0 15 * *")
	require.Equal(t, at("2026-02-15 00:00"), m.Next(at("2026-01-16 00:00")))

	// Year rollover.
	y, _ := Parse("0 0 1 1 *")
	require.Equal(t, at("2027-01-01 00:00"), y.Next(at("2026-01-02 00:00")))
}

func TestVixieDaySemantics(t *testing.T) {
	// Both DOM and DOW restricted → either matches (Vixie cron).
	s, _ := Parse("0 0 1 * 1")
	// 2026-01-01 is Thursday (DOM=1 → match).
	require.Equal(t, at("2026-01-01 00:00"), s.Next(at("2025-12-31 12:00")))
	// Next after that: Monday 2026-01-05 (DOW=1) before Feb 1.
	require.Equal(t, at("2026-01-05 00:00"), s.Next(at("2026-01-01 01:00")))
}

func TestShorthandsAndRanges(t *testing.T) {
	h, _ := Parse("@hourly")
	require.Equal(t, at("2026-01-01 01:00"), h.Next(at("2026-01-01 00:30")))
	d, _ := Parse("@daily")
	require.Equal(t, at("2026-01-02 00:00"), d.Next(at("2026-01-01 00:30")))
	r, _ := Parse("0 9-17 * * 1-5")
	require.Equal(t, at("2026-01-01 09:00"), r.Next(at("2026-01-01 08:00")))
	require.Equal(t, at("2026-01-02 09:00"), r.Next(at("2026-01-01 18:00"))) // Friday 18:00 → next weekday
}
