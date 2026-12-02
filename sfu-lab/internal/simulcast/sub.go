package simulcast

import (
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor/pkg/cc"

	"sfu-lab/internal/adapt"
	"sfu-lab/internal/netem"
	"sfu-lab/internal/roomauth"
)

type simSub struct {
	id   string
	room string
	reg  *simRegistry
	sel  *selector
	pc   *webrtc.PeerConnection

	audioWrite func(*rtp.Packet) error // set before the viewer is registered, nil when it did not ask for audio
	auto       atomic.Bool
	adMu       sync.Mutex
	ad         *adapt.LossAdapter

	bweMode atomic.Bool
	bweAd   *adapt.BWEAdapter

	serMu   sync.Mutex
	series  []seriesPoint
	started time.Time

	est       cc.BandwidthEstimator
	shaper    *netem.ShapedConn
	mux       ice.UDPMux
	done      chan struct{}
	closeOnce sync.Once

	mime       string
	mismatched atomic.Bool
}

func (s *simSub) warnMismatch(publisherMime string) {
	if s.mismatched.CompareAndSwap(false, true) {
		log.Printf("[sub %s] this viewer was set up for %s but the publisher sends %s: reload the viewer page", s.tag(), s.mime, publisherMime)
	}
}

func (s *simSub) policyName() string {
	if s.bweMode.Load() {
		return "bwe"
	}
	return "loss"
}

func (s *simSub) onEstimate(estKbps float64, now time.Time) {
	if !s.auto.Load() || !s.bweMode.Load() {
		return
	}
	s.adMu.Lock()
	layer, changed := s.bweAd.Observe(estKbps, s.reg.rateSnapshot(), now)
	s.adMu.Unlock()
	if changed {
		log.Printf("[sub %s] auto(bwe): estimate %.0f kbps, moving to layer %q", s.tag(), estKbps, layer)
		s.sel.setTarget(layer)
	}
}

func (s *simSub) onLoss(lossPct float64) {
	if !s.auto.Load() || s.bweMode.Load() {
		return
	}
	s.adMu.Lock()
	layer, changed := s.ad.Observe(lossPct, time.Now())
	s.adMu.Unlock()
	if lossPct >= adapt.LossUpPct || changed {
		log.Printf("[sub %s] auto: reported loss %.1f%% on %q", s.tag(), lossPct, s.sel.currentLayer())
	}
	if changed {
		log.Printf("[sub %s] auto: moving to layer %q", s.tag(), layer)
		s.sel.setTarget(layer)
	}
}

func (s *simSub) setAuto(on, bwe bool) {
	if on {
		s.adMu.Lock()
		s.ad = adapt.NewLossAdapter(s.sel.targetLayer())
		s.bweAd = adapt.NewBWEAdapter(s.sel.targetLayer())
		s.adMu.Unlock()
		s.bweMode.Store(bwe)
	}
	s.auto.Store(on)
}

// tag is the short form of the secret id that is safe to put in logs.
func (s *simSub) tag() string { return s.id[:min(8, len(s.id))] }

// subFor finds the viewer named by ?id= and requires a viewer token for its room.
func subFor(w http.ResponseWriter, r *http.Request, auth *roomauth.Auth) *simSub {
	sub := findSub(r)
	if sub == nil {
		http.Error(w, "unknown subscriber", http.StatusNotFound)
		return nil
	}
	if !auth.Check(w, r, roomauth.RoleSubscribe, sub.room, "") {
		return nil
	}
	return sub
}

func findSub(r *http.Request) *simSub {
	return rooms.findSub(r.URL.Query().Get("id"))
}
