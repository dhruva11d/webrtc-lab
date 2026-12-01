package adapt

import (
	"testing"
	"time"
)

func feedBWE(a *BWEAdapter, est float64, secs int, t0 time.Time, from int) (string, int) {
	for i := 0; i < secs; i++ {
		if l, ch := a.Observe(est, nil, t0.Add(time.Duration(from+i)*time.Second)); ch {
			return l, from + i
		}
	}
	return "", -1
}

func TestFittingLayerUsesHeadroom(t *testing.T) {
	cases := map[float64]int{100: 0, 200: 0, 600: 1, 800: 1, 1800: 2, 5000: 2}
	for est, want := range cases {
		if got := fittingLayer(est, nil); got != want {
			t.Errorf("estimate %.0f: want index %d, got %d", est, want, got)
		}
	}
}

func TestMeasuredRateOverridesTheAssumedNeed(t *testing.T) {
	measured := map[string]float64{"q": 150, "h": 500, "f": 16000}
	cases := map[float64]int{2440: 1, 17000: 1, 19000: 2, 30000: 2}
	for est, want := range cases {
		if got := fittingLayer(est, measured); got != want {
			t.Errorf("estimate %.0f with f measured at 16000: want index %d, got %d", est, want, got)
		}
	}
}

func TestMeasuredRateBelowTheFloorIsIgnored(t *testing.T) {
	if got := fittingLayer(1800, map[string]float64{"f": 200}); got != 2 {
		t.Fatalf("a tiny measured rate must not lower the floor, got index %d", got)
	}
}

func TestDropsToTheFittingLayerAfterTwoLowReadings(t *testing.T) {
	a := NewBWEAdapter("f")
	t0 := time.Now()
	if l, at := feedBWE(a, 300, 5, t0, 10); l != "q" || at != 11 {
		t.Fatalf("want q after two readings, got %q at %d", l, at)
	}
}

func TestStepsUpOneLayerAfterSustainedHeadroom(t *testing.T) {
	a := NewBWEAdapter("q")
	t0 := time.Now()
	if l, _ := feedBWE(a, 5000, 4, t0, 20); l != "" {
		t.Fatalf("four good readings are not enough, got %q", l)
	}
	if l, _ := feedBWE(a, 5000, 20, t0, 24); l != "h" {
		t.Fatalf("want one step up to h, got %q", l)
	}
}

func TestFailedProbeLengthensTheWait(t *testing.T) {
	a := NewBWEAdapter("h")
	t0 := time.Now()
	_, at := feedBWE(a, 5000, 30, t0, 20)
	if at < 0 {
		t.Fatal("expected a step up")
	}
	if _, at2 := feedBWE(a, 300, 10, t0, at+1); at2 < 0 {
		t.Fatal("expected a step down")
	}
	if a.upWait <= baseUpWait {
		t.Fatalf("a failed probe must lengthen the wait, got %v", a.upWait)
	}
}

func TestStepsUpWhenEstimateIsPinnedAtTheReceivedRateCeiling(t *testing.T) {
	a := NewBWEAdapter("q")
	measured := map[string]float64{"q": 150}
	t0 := time.Now()
	var got string
	for i := 0; i < 40 && got == ""; i++ {
		got, _ = a.Observe(245, measured, t0.Add(time.Duration(i)*time.Second))
	}
	if got != "h" {
		t.Fatalf("estimate pinned at 1.6x the sent rate must trigger a trial step up, got %q", got)
	}
}

func TestNoTrialWhenEstimateIsNotPinned(t *testing.T) {
	a := NewBWEAdapter("q")
	measured := map[string]float64{"q": 150}
	t0 := time.Now()
	for i := 0; i < 120; i++ {
		if l, ch := a.Observe(160, measured, t0.Add(time.Duration(i)*time.Second)); ch {
			t.Fatalf("estimate barely above the sent rate means the link is full, got a move to %q", l)
		}
	}
}

func TestFailedTrialBacksOffAndDropsBack(t *testing.T) {
	a := NewBWEAdapter("q")
	measured := map[string]float64{"q": 150, "h": 500}
	t0 := time.Now()
	_, at := feedBWE2(a, 245, measured, 40, t0, 0)
	if at < 0 {
		t.Fatal("expected a trial step up")
	}
	if l, at2 := feedBWE2(a, 120, measured, 10, t0, at+1); l != "q" || at2 < 0 {
		t.Fatalf("a collapsing estimate must drop back to q, got %q", l)
	}
	if a.upWait <= baseUpWait {
		t.Fatalf("failed trial must lengthen the wait, got %v", a.upWait)
	}
}

func feedBWE2(a *BWEAdapter, est float64, measured map[string]float64, secs int, t0 time.Time, from int) (string, int) {
	for i := 0; i < secs; i++ {
		if l, ch := a.Observe(est, measured, t0.Add(time.Duration(from+i)*time.Second)); ch {
			return l, from + i
		}
	}
	return "", -1
}
