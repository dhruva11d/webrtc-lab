# System design and deployment plan (draft for agreement)

Written 2026-12-02. Nothing in the "Stages" section below is started until you agree to it.
Facts about free plans come from web searches done on this date and **change often**: every free plan is marked "verify before relying on it".

---

## 1. Goal

**Product goal (new priority):** two people, each with the app installed on their own phone, make a **video call with sound** through our own server, at the **best quality their network can carry**, and it keeps working when the network changes.

**Research goal (parked until the call works):** push one publisher to sustained 4K from a phone.

Not goals yet: group calls above about 4 people, recording, chat, push notifications, iOS, end-to-end encryption.

## 2. What exists today (honest status)

| Piece | State | Evidence |
|---|---|---|
| SFU (Go, Pion): receives 3 simulcast layers (q/h/f) per publisher, forwards one layer per viewer | works | PC tests, phone over Tailscale |
| Per-viewer bandwidth estimate (GCC) picks the layer | works on PC; weak on the phone path (estimate collapses at 4K) | runs on 2026-12-01 and 2026-12-02 |
| Rooms and users, token auth (HMAC), combined call token | built, unit-tested | Go tests |
| Loss repair (RTX stripped, late packets forwarded) | fixed and verified **only on a PC stand-in** | A/B run: fps 2-5 to 20 |
| Audio forwarding (Opus) | **built, unit-tested, not tested with a browser or phone** | Go tests only |
| Phone app: publish only (no audio, no viewing the other side) | works | Wi-Fi and 5G runs |
| Metrics, Prometheus, Grafana, load test (10 publishers x 3 viewers) | works on PC | gate scripts |
| Public HTTPS server | **not deployed** (Oracle card rejected); files written, never run on a VM | deploy/ folder |
| Reachability from a phone on mobile data | works through Tailscale | grid tile shown |

## 3. Architecture

```
 Phone A (Flutter app)                                   Phone B (Flutter app)
   camera+mic -> 3 simulcast layers + Opus                 camera+mic -> same
        | media (SRTP over UDP)                                 | media
        v                                                       v
   +------------------------- SFU (Go, Pion) -------------------------+
   |  signaling API (HTTPS)   room registry   token check             |
   |  per-viewer layer choice (bandwidth estimate)  keyframe control  |
   |  loss repair (NACK + retransmission)   /metrics                  |
   +-------+--------------------------------------+-------------------+
           | media to each viewer                  | metrics
           v                                       v
   Phone B / Phone A (watching the other)     Prometheus -> Grafana

 Helpers: TURN relay (when UDP is blocked), HTTPS reverse proxy (Caddy),
          token service (issues call tokens; today a command line tool), DNS name.
```

### Key decisions and why

| # | Decision | Why | Cost of the choice |
|---|---|---|---|
| A1 | SFU (forwards, does not decode), not mesh and not MCU | works for 2-10 people, low server CPU, lets each viewer get a different quality | server needs bandwidth in = out; more code than peer-to-peer |
| A2 | Simulcast: phone sends 3 qualities, SFU picks per viewer | one weak viewer cannot drag everyone down | phone uploads about 1.3x more |
| A3 | Per-viewer bandwidth estimate drives the layer | adapts to the network without asking the user | the estimate is slow to recover and was unreliable at 4K; needs more tuning |
| A4 | Call quality target is **720p at 30 fps** (layers about 180p / 360p / 720p) | hardware H.264 holds this, and 5G/Wi-Fi carry it | lower than the 4K research goal, by design |
| A5 | H.264 preferred on phones, VP8 allowed | hardware encoder: cool and fast | profile and level matching between phones is the main compatibility risk |
| A6 | Stateless server: rooms live in memory, restart ends calls | simplest to run and to host free | a restart drops everyone; needs reconnect logic in the app |
| A7 | Token auth: HMAC token, `pub~sub` combined "call token", 24 h life | no user database needed | tokens in URLs, no revocation (known gap) |
| A8 | Signaling over plain HTTPS POST (offer in, answer out) | very small | no server-initiated messages; "who joined" is polled every 3 s |
| A9 | Fixed UDP ports (50000-50100) | a firewall can allow exactly these | one port per viewer caps viewers per server at about 100 |
| A10 | Loss repair by plain retransmission (no RTX) | an SFU that forwards the original stream can only use retransmissions on that stream | lost packets cost one round trip; keyframes still needed when a keyframe is lost |
| A11 | Keep **our own SFU** for learning, with a managed SFU as a fallback for a public beta | this project exists to learn WebRTC deeply | operating it ourselves is work |

### Quality targets for the call (to be agreed)

| Measure | Target |
|---|---|
| Time from tapping Join to seeing the other person | under 3 s on Wi-Fi, under 5 s on 5G |
| Video | 720p, 24-30 fps when the network allows; falls back to 360p / 180p without freezing |
| Freeze after packet loss | repair within about 1 round trip; no waiting for a keyframe in the common case |
| Audio | continuous; never dropped before video degrades; echo cancelled |
| Wi-Fi to mobile data switch | call recovers within 10 s without the user rejoining |
| Server at 10 simultaneous 1:1 calls | steady CPU and memory, no growth over 30 minutes |

## 4. Stages

Each stage ends with a gate you can check yourself. Learning gates follow the lab rule: predict, build, observe, break, explain.

### Stage 1: Call MVP on the free private network (Tailscale)  *(in progress)*
- **Build:** SFU audio forwarding and call token (done in code); test pages with audio; a **Call tab** in the phone app (mic permission, join a room, publish camera and mic at 720p, find the other person, show them, speakerphone, leave).
- **Host:** your PC plus Tailscale. Free, works now. Both phones must install Tailscale.
- **Gate:** two phones (or one phone plus a browser) see and hear each other for 5 minutes; an automated browser check shows audio bytes arriving; all Go tests and `validate.js` clean.
- **Learning gate:** explain why the SFU needs a separate audio path and why the call token has two parts.
- **Risks:** codec profile mismatch between two different phones; echo; the phone's estimate reacts slowly.

### Stage 2: Make the media path trustworthy
- **Build:** verify loss repair on the phone path at 720p; a **call quality report** recorded by the SFU for each call (loss, repair rate, layer changes, RTT per leg, freezes); fix the estimator's slow recovery; ICE restart so a Wi-Fi to 5G change does not end the call; reconnect when the SFU restarts.
- **Host:** same as Stage 1.
- **Gate:** a scripted 10-minute call with a forced network change shows recovery under 10 s, unrecovered loss under 1%, and no freeze over 2 s.
- **Learning gate (owed):** explain why the estimate drops fast but cannot recover without probing; explain what a retransmission does for a viewer.

### Stage 3: App quality of use
- **Build:** mute and camera-off, front/back camera, rotation, app in background or screen lock, permission prompts, no echo, call timer, clear error messages (401, no network, other person left), join by room code.
- **Gate:** a checklist of 15 manual cases run on both phones, results written down.

### Stage 4: Token service (no more command line)
- **Build:** a small endpoint in the SFU that, given a room code and a name, returns a call token; short life and rate limit. Room codes are random and expire. Optional: the token goes in a header, not in the URL.
- **Gate:** someone who has never seen the lab joins a call by typing a code; tokens cannot be reused after expiry; tests cover forgery, expiry, and wrong room.

### Stage 5: Public deployment on a free plan
See section 5. **Build:** HTTPS (Caddy), fixed UDP ports opened, a name, systemd service, a TURN relay, backups of the config, a health check.
- **Gate:** a person on a different network, **without Tailscale**, joins a call from a normal browser or the app. The same call works when UDP is blocked (TURN over TCP/TLS).

### Stage 6: Mobile network hardening
- **Build:** TURN fallback tested on 5G, Wi-Fi with a captive or strict firewall, and IPv6-only; adaptive audio (lower bitrate, FEC) on loss; screen-off behaviour.
- **Gate:** the call survives 30% simulated loss and a 2 s outage using the existing impairment tools.

### Stage 7: Operations and safety
- **Build:** dashboard panels for call health, alerts (SFU down, loss above a limit), log without secrets, rate limits per IP, a load test at the target size, a documented restart and upgrade procedure, secrets in a file with permissions.
- **Gate:** 30-minute soak at 10 simultaneous calls with flat memory and goroutines; a game-day where the SFU is killed and the app reconnects.

### Stage 8: Resume the 4K research
- **Build:** use the Stage 2 quality report with 1080p, then 4K on the phone, with the loss repair now in place; compare against the benchmark.
- **Gate:** one written finding: what limits sustained 4K from this phone (encoder, uplink, estimator, or viewer decoder), with the evidence.

### Optional later
Group calls of 3 to 6 (viewer grid in the app), recording, chat, push notifications, iOS, end-to-end encryption, running several SFUs.

## 5. Free deployment options (verify each before relying on it)

| Option | What it gives | Limits and risks | Use it for |
|---|---|---|---|
| **Your PC + Tailscale** | free private network, direct UDP worked from a phone on 5G | PC must be on; every user installs Tailscale; not public | Stages 1-3, demos to friends |
| **Oracle Cloud Always Free VM** | free VM with a public IP | your debit card was rejected; reports say the free **Arm allowance was cut in half in 2026** (to about 2 CPUs and 12 GB), sources disagree on dates; check Oracle's own page; instances over a limit were reportedly shut down | Stage 5 if a card works |
| **Google Cloud e2-micro** | one small always-free VM | only certain US regions (far from India: higher delay); needs a card; small CPU | Stage 5 fallback; test delay first |
| **Cheap VPS** (roughly a few dollars a month, check current prices) | reliable, public, UDP open | not free | Stage 5 if free options fail |
| **Managed SFU: LiveKit Cloud free plan** | hosted SFU, TURN included | free plan has a hard cap on minutes and participants (pricing changes; check livekit.com/pricing); replaces our SFU, so it is a fallback, not a learning path | public beta without servers |
| **Managed: Cloudflare Realtime (SFU + TURN)** | hosted SFU and TURN | a free allowance of about 1,000 GB shared between SFU and TURN; different API from ours | public beta; TURN only |
| **Free TURN relay** (Open Relay by Metered: about 20 GB a month, community) | relay when UDP is blocked | small quota; reliability unknown | testing TURN |
| **Self-hosted coturn on the same VM** | TURN under our control | needs ports and a TLS certificate; relays use the VM's bandwidth | Stage 5-6 |
| **DuckDNS name + Caddy + Let's Encrypt** | free name and HTTPS certificate | third-party dependency | Stage 5 |
| Vercel, Netlify, Cloudflare Workers or Tunnel | static pages and HTTP APIs | **cannot carry UDP media**, so no SFU | only the web pages or a token API |

**Recommended path:** develop on the PC with Tailscale (free, now). For the first public test, try Oracle again (different or a credit card), else a VPS for one month, else a managed free plan. Keep the deployment scripts in `deploy/` as the single source of truth.

## 6. Risks that can change the plan

1. **Phone codec compatibility:** two different phones may not agree on H.264 profile or level. Mitigation: test both phones in Stage 1; allow VP8 fallback.
2. **Estimator quality:** layer choice is only as good as the estimate. Mitigation: Stage 2 measurement, and a simple rule-based fallback if needed.
3. **Mobile NAT and UDP blocking:** some networks block UDP. Mitigation: TURN over TCP/TLS (Stage 5-6).
4. **Free tiers shrink:** Oracle just did. Mitigation: nothing in the design depends on one provider.
5. **App background limits on Android:** a call can be killed when the screen locks. Mitigation: a foreground service (Stage 3).
6. **My own tendency to fix small things:** each stage has one gate; anything not needed for the gate waits.

## 7. Agreed decisions (2026-12-02)

| # | Question | Answer |
|---|---|---|
| 1 | Call quality target | **720p is enough**; 1080p later |
| 2 | Who uses it in the next 3 months | **You and one friend, on different networks over the internet** |
| 3 | Platforms | **Android only** |
| 4 | SFU | **Our own SFU is the main path** |
| 5 | Credit card | **None.** Oracle and Google (which need a card) are out; managed free plans are the fallback |
| 6 | Stage order | **As written (1, 2, 3, 4 first), with Stage 5 changed as below** |

### Stage 5 revised: friend access without a server

The agreed audience is two people. A public server is not needed for that, and without a card we cannot get a free one.
- **Primary:** your PC runs our SFU. Your friend installs Tailscale on their own phone, signs in with their **own** account, and you **share your PC** with them (Tailscale "node sharing"). Their phone reaches the SFU at your PC's `100.x` address from any network. Free, no card, they see only your PC, not your phone or other devices.
- **Costs and limits:** your PC must be on and the SFU running; both people install Tailscale; the friend's path to your PC may be relayed by Tailscale if a direct path is blocked (more delay). **Not yet tested: sharing on your account, and a friend on another network.** Verify in the Stage 5 gate.
- **Fallback for strangers, later:** a managed free plan (Cloudflare Realtime or LiveKit Cloud) or a paid VPS. This is a new decision at that time, and the deployment files in `deploy/` stay ready.
- **Stage 5 gate (revised):** your friend, on their own network, joins a call with you over Tailscale for 10 minutes; recorded call quality report shows direct or relayed path, delay, and unrecovered loss.

## 8. Progress log

**2026-12-02, Stage 1 gate (phone + browser).** Verified from uploaded logs in `calllogs/` (`switch-v6`): a 344 s call, phone and browser seeing and hearing each other; the phone received 720p at about 1.5 Mbps and 30 fps for about 156 s, 360p for about 108 s and 180p for about 6 s (earlier runs sat on 180p nearly the whole call). Audio stayed at 20-30 kbps throughout. Recovery after Wi-Fi was switched off: media back about 3 s after the app noticed (rebuild on interface loss), video flowing within about 12 s.
Fixes behind this: SFU audio forwarding and call tokens; publisher and viewer rebuild; estimator rules (`internal/adapt/bandwidth.go`) tested with `tools/gate/estimator-lab.mjs`.

Still open for Stage 1: **two different phones** (codec profile match, echo, speaker) and the friend over a shared Tailscale machine (Stage 5 revised).
Open for Stage 2: after a route change the phone's own sender holds its rate at about 650 kbps for about 35 s (`tx_limit=bandwidth`, camera still at 24 fps, so the camera is not the cause); the receive picture dips to 360p for 10-20 s now and then on Wi-Fi.
