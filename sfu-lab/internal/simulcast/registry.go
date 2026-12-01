package simulcast

import (
	"encoding/json"
	"log"
	"maps"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"sfu-lab/internal/codec"
	"sfu-lab/internal/roomauth"
)

type simLayer struct {
	pc    *webrtc.PeerConnection
	ssrc  uint32
	codec webrtc.RTPCodecCapability
}

func (l *simLayer) requestKeyframe() {
	l.pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: l.ssrc}})
}

type simRegistry struct {
	mu     sync.RWMutex
	layers map[string]*simLayer
	subs   map[string]*simSub
	rates  map[string]float64
}

func newRegistry() *simRegistry {
	return &simRegistry{layers: map[string]*simLayer{}, subs: map[string]*simSub{}, rates: map[string]float64{}}
}

const (
	defaultRoom = "default"
	defaultUser = "main"
)

var nameOK = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

type roomSet struct {
	mu   sync.Mutex
	regs map[string]*simRegistry
}

var rooms = &roomSet{regs: map[string]*simRegistry{}}

func (rs *roomSet) get(room, user string) *simRegistry {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	key := room + "/" + user
	r := rs.regs[key]
	if r == nil {
		r = newRegistry()
		rs.regs[key] = r
	}
	return r
}

func (rs *roomSet) findSub(id string) *simSub {
	rs.mu.Lock()
	regs := make([]*simRegistry, 0, len(rs.regs))
	for _, r := range rs.regs {
		regs = append(regs, r)
	}
	rs.mu.Unlock()
	for _, r := range regs {
		r.mu.RLock()
		s := r.subs[id]
		r.mu.RUnlock()
		if s != nil {
			return s
		}
	}
	return nil
}

func (rs *roomSet) live(room string) []string {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	users := []string{}
	for key, r := range rs.regs {
		rm, user, _ := strings.Cut(key, "/")
		if rm != room {
			continue
		}
		r.mu.RLock()
		n := len(r.layers)
		r.mu.RUnlock()
		if n > 0 {
			users = append(users, user)
		}
	}
	sort.Strings(users)
	return users
}

func roomAndUser(r *http.Request, userParam string) (room, user string, ok bool) {
	q := r.URL.Query()
	room, user = q.Get("room"), q.Get(userParam)
	if room == "" {
		room = defaultRoom
	}
	if user == "" {
		user = defaultUser
	}
	return room, user, nameOK.MatchString(room) && nameOK.MatchString(user)
}

func RoomHandler(auth *roomauth.Auth) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		room := r.URL.Query().Get("room")
		if room == "" {
			room = defaultRoom
		}
		if !nameOK.MatchString(room) {
			http.Error(w, "room must be 1-32 letters, digits, - or _", http.StatusBadRequest)
			return
		}
		if !auth.Check(w, r, roomauth.RoleSubscribe, room, "") {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"room": room, "publishers": rooms.live(room)})
	}
}

const rateSmoothing = 0.3

func (r *simRegistry) recordRate(rid string, kbps float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.rates[rid]; ok {
		kbps = old + rateSmoothing*(kbps-old)
	}
	r.rates[rid] = kbps
}

func (r *simRegistry) rateSnapshot() map[string]float64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]float64, len(r.rates))
	maps.Copy(out, r.rates)
	return out
}

func (r *simRegistry) newPublisher() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.layers = map[string]*simLayer{}
	r.rates = map[string]float64{}
	for _, s := range r.subs {
		s.sel.reset()
	}
}

func (r *simRegistry) dropPublisher(pc *webrtc.PeerConnection) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for rid, l := range r.layers {
		if l.pc == pc {
			delete(r.layers, rid)
		}
	}
	if len(r.layers) == 0 {
		r.rates = map[string]float64{}
	}
}

func (r *simRegistry) setLayer(rid string, l *simLayer) {
	r.mu.Lock()
	r.layers[rid] = l
	r.mu.Unlock()
}

func (r *simRegistry) publisherCodec() (webrtc.RTPCodecCapability, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, l := range r.layers {
		return l.codec, true
	}
	return webrtc.RTPCodecCapability{}, false
}

func (r *simRegistry) askKeyframe(rid, reason string) {
	r.mu.RLock()
	l := r.layers[rid]
	r.mu.RUnlock()
	if l != nil {
		log.Printf("keyframe request to publisher layer %q: %s", rid, reason)
		l.requestKeyframe()
	}
}

func (r *simRegistry) dispatch(rid string, pkt *rtp.Packet) {
	r.mu.RLock()
	layer := r.layers[rid]
	subs := make([]*simSub, 0, len(r.subs))
	for _, s := range r.subs {
		subs = append(subs, s)
	}
	r.mu.RUnlock()
	for _, s := range subs {
		if layer != nil && s.mime != "" && !codec.Same(s.mime, layer.codec.MimeType) {
			s.warnMismatch(layer.codec.MimeType)
			continue
		}
		s.sel.handle(rid, pkt)
	}
}
