package simulcast

import (
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"

	"sfu-lab/internal/codec"
	"sfu-lab/internal/sdp"
)

var keyDebug = os.Getenv("SFU_KEYDEBUG") != ""

func PublishHandler(api *webrtc.API) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		offer, ok := sdp.DecodeOffer(w, r)
		if !ok {
			return
		}
		pc, err := api.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
			log.Println("simulcast publisher connection:", s)
			if s == webrtc.PeerConnectionStateFailed || s == webrtc.PeerConnectionStateClosed {
				pc.Close()
			}
		})

		sim.newPublisher()

		pc.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
			if remote.Kind() != webrtc.RTPCodecTypeVideo {
				return
			}
			cap := remote.Codec().RTPCodecCapability
			isKey := codec.Keyframe(cap.MimeType)
			if isKey == nil {
				switch strings.ToLower(cap.MimeType) {
				case "video/rtx", "video/red", "video/ulpfec", "video/flexfec-03":
				default:
					log.Printf("track %s ignored: only VP8 and H264 are supported", cap.MimeType)
				}
				return
			}
			rid := remote.RID()
			if rid == "" {
				log.Println("track without RID: the browser did not send simulcast")
			}
			log.Printf("layer started: rid=%q ssrc=%d codec=%s fmtp=%q", rid, remote.SSRC(), cap.MimeType, cap.SDPFmtpLine)
			sim.setLayer(rid, &simLayer{pc: pc, ssrc: uint32(remote.SSRC()), codec: cap})
			pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: uint32(remote.SSRC())}})

			var n, keyframes, bytes uint64
			flagged := 0
			var tr seqTracker
			start := time.Now()
			for {
				pkt, _, err := remote.ReadRTP()
				if err != nil {
					log.Printf("layer %q ended: %v", rid, err)
					return
				}
				if !tr.accept(pkt.SequenceNumber) {
					continue
				}
				n++
				bytes += uint64(len(pkt.Payload))
				if isKey(pkt.Payload) {
					keyframes++
					if keyDebug && flagged < 20 {
						flagged++
						head := pkt.Payload
						if len(head) > 10 {
							head = head[:10]
						}
						log.Printf("keydebug rid=%q seq=%d ts=%d marker=%v len=%d head=%s", rid, pkt.SequenceNumber, pkt.Timestamp, pkt.Marker, len(pkt.Payload), hex.EncodeToString(head))
					}
				}
				sim.dispatch(rid, pkt)

				if time.Since(start) >= 2*time.Second {
					s := time.Since(start).Seconds()
					log.Printf("layer %-2q: %4.0f pkt/s %5.0f kbps | keyframes=%d lost=%d", rid, float64(n)/s, float64(bytes)*8/s/1000, keyframes, tr.lost)
					n, bytes, start = 0, 0, time.Now()
				}
			}
		})

		answer, err := sdp.Negotiate(pc, offer)
		if err != nil {
			pc.Close()
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(answer)
	}
}
