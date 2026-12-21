package cli

import "testing"

func TestClock(t *testing.T) {
	for in, want := range map[float64]string{0: "0:00", 59.9: "0:59", 600: "10:00", 3723: "1:02:03"} {
		if got := clock(in); got != want {
			t.Errorf("clock(%v) = %q, want %q", in, got, want)
		}
	}
}
