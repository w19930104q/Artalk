package quiethours_test

import (
	"testing"
	"time"

	"github.com/artalkjs/artalk/v2/internal/quiethours"
	"github.com/stretchr/testify/require"
)

func TestAtDefaultOvernightWindow(t *testing.T) {
	loc := time.FixedZone("CST", 8*60*60)

	t.Run("evening start is active", func(t *testing.T) {
		now := time.Date(2026, 12, 11, 23, 30, 0, 0, loc)
		window, err := quiethours.AtLocation(now, quiethours.DefaultStart, quiethours.DefaultEnd, loc)
		require.NoError(t, err)
		require.True(t, window.Active)
		require.Equal(t, time.Date(2026, 12, 11, 23, 0, 0, 0, loc), window.Start)
		require.Equal(t, time.Date(2026, 12, 12, 8, 0, 0, 0, loc), window.End)
	})

	t.Run("early morning belongs to previous evening window", func(t *testing.T) {
		now := time.Date(2026, 12, 12, 0, 30, 0, 0, loc)
		window, err := quiethours.AtLocation(now, quiethours.DefaultStart, quiethours.DefaultEnd, loc)
		require.NoError(t, err)
		require.True(t, window.Active)
		require.Equal(t, time.Date(2026, 12, 11, 23, 0, 0, 0, loc), window.Start)
		require.Equal(t, time.Date(2026, 12, 12, 8, 0, 0, 0, loc), window.End)
	})

	t.Run("end boundary is outside", func(t *testing.T) {
		now := time.Date(2026, 12, 12, 8, 0, 0, 0, loc)
		window, err := quiethours.AtLocation(now, quiethours.DefaultStart, quiethours.DefaultEnd, loc)
		require.NoError(t, err)
		require.False(t, window.Active)
	})

	t.Run("before start is outside", func(t *testing.T) {
		now := time.Date(2026, 12, 11, 22, 59, 59, 0, loc)
		window, err := quiethours.AtLocation(now, quiethours.DefaultStart, quiethours.DefaultEnd, loc)
		require.NoError(t, err)
		require.False(t, window.Active)
	})

	t.Run("after end is outside", func(t *testing.T) {
		now := time.Date(2026, 12, 12, 8, 1, 0, 0, loc)
		window, err := quiethours.AtLocation(now, quiethours.DefaultStart, quiethours.DefaultEnd, loc)
		require.NoError(t, err)
		require.False(t, window.Active)
	})
}

func TestAtSameDayWindow(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, loc)
	window, err := quiethours.AtLocation(now, "09:00", "18:00", loc)
	require.NoError(t, err)
	require.True(t, window.Active)
	require.Equal(t, time.Date(2026, 12, 11, 9, 0, 0, 0, loc), window.Start)
	require.Equal(t, time.Date(2026, 12, 11, 18, 0, 0, 0, loc), window.End)

	end := time.Date(2026, 12, 11, 18, 0, 0, 0, loc)
	window, err = quiethours.AtLocation(end, "09:00", "18:00", loc)
	require.NoError(t, err)
	require.False(t, window.Active)
}

func TestNormalizeClock(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  string
	}{
		{input: "23:00", want: "23:00"},
		{input: "8:05", want: "08:05"},
		{input: "23:00:30", want: "23:00"},
		{input: " 07:00 ", want: "07:00"},
	} {
		got, err := quiethours.NormalizeClock(tc.input)
		require.NoError(t, err, tc.input)
		require.Equal(t, tc.want, got, tc.input)
	}

	for _, invalid := range []string{"", "24:00", "23:60", "noon", "12", "12:00:60"} {
		_, err := quiethours.NormalizeClock(invalid)
		require.Error(t, err, invalid)
	}
}
