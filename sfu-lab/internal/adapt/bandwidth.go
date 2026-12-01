package adapt

import "time"

// Floors used until a layer's real send rate has been measured; the measured rate wins when higher.
var layerNeedKbps = map[string]float64{"q": 150, "h": 500, "f": 1500}

const (
	bweHeadroom    = 0.85
	bweDownNeeded  = 2
	bweUpNeeded    = 5
	bweLayerMargin = 1.0

	// GCC caps its estimate near 1.5x the rate it receives, so a sender that
	// only sends the layer the estimate allows can never see the estimate rise.
	bwePinnedMin = 1.2
	bwePinnedMax = 1.7
)

type BWEAdapter struct {
	idx        int
	low, high  int
	pinned     int
	lastChange time.Time
	lastUp     time.Time
	upWait     time.Duration
}

func NewBWEAdapter(layer string) *BWEAdapter {
	a := &BWEAdapter{idx: 1, upWait: baseUpWait}
	for i, l := range layerOrder {
		if l == layer {
			a.idx = i
		}
	}
	return a
}

func layerNeed(layer string, measuredKbps map[string]float64) float64 {
	if m := measuredKbps[layer]; m > layerNeedKbps[layer] {
		return m
	}
	return layerNeedKbps[layer]
}

func fittingLayer(estKbps float64, measuredKbps map[string]float64) int {
	best := 0
	for i, l := range layerOrder {
		if estKbps*bweHeadroom >= layerNeed(l, measuredKbps)*bweLayerMargin {
			best = i
		}
	}
	return best
}

func (a *BWEAdapter) appLimited(estKbps float64, measuredKbps map[string]float64) bool {
	if a.idx >= len(layerOrder)-1 {
		return false
	}
	cur := layerNeed(layerOrder[a.idx], measuredKbps)
	return estKbps >= bwePinnedMin*cur && estKbps <= bwePinnedMax*cur
}

func (a *BWEAdapter) stepUp(now time.Time) (string, bool) {
	a.idx++
	a.low, a.high, a.pinned = 0, 0, 0
	a.lastChange = now
	a.lastUp = now
	return layerOrder[a.idx], true
}

func (a *BWEAdapter) Observe(estKbps float64, measuredKbps map[string]float64, now time.Time) (string, bool) {
	fit := fittingLayer(estKbps, measuredKbps)
	switch {
	case fit < a.idx:
		a.low++
		a.high, a.pinned = 0, 0
	case fit > a.idx:
		a.high++
		a.low, a.pinned = 0, 0
		if !a.lastUp.IsZero() && now.Sub(a.lastUp) > stableToBase {
			a.upWait = baseUpWait
		}
	default:
		a.low, a.high = 0, 0
		if a.appLimited(estKbps, measuredKbps) {
			a.pinned++
		} else {
			a.pinned = 0
		}
	}

	if a.low >= bweDownNeeded && now.Sub(a.lastChange) >= minHold {
		if !a.lastUp.IsZero() && now.Sub(a.lastUp) < failedProbe {
			a.upWait = min(a.upWait*2, maxUpWait)
		}
		a.idx = fit
		a.low, a.high = 0, 0
		a.lastChange = now
		return layerOrder[a.idx], true
	}
	if (a.high >= bweUpNeeded || a.pinned >= bweUpNeeded) && now.Sub(a.lastChange) >= a.upWait {
		return a.stepUp(now)
	}
	return "", false
}
