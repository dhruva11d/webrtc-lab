# SFU lab runbook: every step, in order

This is how to run the whole lab: the SFU, the phone publisher, the viewer pages, the dashboard and the 4K recording.
Commands are for **PowerShell on Windows** and can be pasted as they are. The examples use the secret
`pick-your-own-long-secret-123`. It is fine for this private lab; you may change it to any text of 16 or more
characters without `<` or `>`, but then change it in **every** command. Use the **same** secret everywhere in one session.

Never paste tokens, the secret or `monitoring\metrics-token.txt` into chats, issues or screenshots.

---

## 0. What you need installed (once)

| Tool | Why | Check |
|---|---|---|
| Go | builds and runs the SFU | `go version` |
| Node.js 22 | gate scripts, 4K recorder | `node --version` |
| Google Chrome | headless viewer, page tests | opens normally |
| Docker Desktop | Prometheus and Grafana | `docker --version`, Desktop must be **running** |
| Tailscale (PC and phone) | phone on mobile data reaches the PC | tray icon says Connected |
| Flutter + the phone app | the publisher (`C:\Users\HP\StudioProjects\webrtc_android`) | app is installed on the phone |

One-time install of the script dependencies:

```
cd D:\webrtc-lab\sfu-lab\tools\gate
npm install
```

---

## 1. One-time setup

### 1.1 Tailscale
1. PC: install from https://tailscale.com/download, sign in, check the tray icon says **Connected**.
2. Phone: install Tailscale from the Play Store, sign in with the **same account**, turn it on.
3. PC address: `& "C:\Program Files\Tailscale\tailscale.exe" ip -4` (yours was `100.84.22.23`).

### 1.2 Firewall rules (needs Administrator, first run only)
Open an Administrator PowerShell: `Start-Process powershell -Verb RunAs`, then run step 2.1 below.
The script adds rules that accept TCP 8090 and UDP 50000-50100 **only from Tailscale addresses**.
If you see `Cannot add the firewall rule`, the window is not Administrator.

### 1.3 Monitoring containers
```
cd D:\webrtc-lab\sfu-lab\monitoring
docker compose up -d
```
Grafana: http://localhost:3000, Prometheus: http://localhost:9090

---

## 2. Every session

### 2.1 Start the SFU
Stop any older SFU first (a stale one on port 8090 answers with an old secret and gives `401`):
```
Get-NetTCPConnection -LocalPort 8090 -State Listen -ErrorAction SilentlyContinue | ForEach-Object { Stop-Process -Id $_.OwningProcess }
```
Then, in a PowerShell window you leave open:
```
cd D:\webrtc-lab\sfu-lab
.\deploy\tailnet.ps1 -Secret "pick-your-own-long-secret-123"
```
It builds the SFU, creates 24-hour tokens, and prints:
- `Phone app, server`: `http://100.x.y.z:8090`
- `Phone app, token`: the publisher token
- `Watch on the PC`: a grid link with a viewer token

It ends with `sfu-lab: open http://0.0.0.0:8090/...` and no `bind` error. That window is the SFU log.

**Same-PC test without a secret or Tailscale** (open mode, anyone who can reach the port can use it):
```
cd D:\webrtc-lab\sfu-lab
go run ./cmd/sfu
```
Pages: http://127.0.0.1:8090/simulcast.html (publish), `simulcast-view.html?room=default&from=main` (watch), `simulcast-grid.html` (all publishers).

### 2.2 Publish from the phone
1. Phone: **Wi-Fi off**, Tailscale **on**, mobile data on.
2. Open the app, tab **Publish to SFU**. Fill in:
   - SFU base URL: the printed `http://100.x.y.z:8090` (a **colon** before 8090)
   - room `demo`, user `phone`
   - token: the printed publisher token
3. Choose resolution (4K), codec (H264), layer cap (f cap 16 Mbps), then **Publish 3 layers**.
4. Status `401: invalid or expired token` means the token was made with a different secret or has expired: restart step 2.1 and copy the new token.

### 2.3 Watch
Open the printed `Watch on the PC` link in Chrome. A tile with live video means the whole path works.
For one publisher with controls and a chart, open
`http://127.0.0.1:8090/simulcast-view.html?room=demo&from=phone&token=<viewer token>`.

### 2.4 Is the path direct?
```
& "C:\Program Files\Tailscale\tailscale.exe" ping --until-direct=false -c 10 motorola-edge-60-pro
```
`via [IPv6 or IPv4 address]` is direct. `via DERP(...)` is relayed, which adds delay and limits speed.

### 2.5 Dashboard
Make a metrics token (valid 24 hours) and restart Prometheus, in a second normal PowerShell, with the **same** secret:
```
cd D:\webrtc-lab\sfu-lab\monitoring
.\up.ps1 -Secret "pick-your-own-long-secret-123"
```
Check http://localhost:9090/targets shows `sfu` **UP**, then open http://localhost:3000/d/sfu/sfu?orgId=1&from=now-10m&to=now

| Target error | Meaning |
|---|---|
| `401 Unauthorized` | secret differs from the SFU's, or token expired: rerun `up.ps1` |
| `connection refused` | SFU not running, or bound to `127.0.0.1` only |
| `context deadline exceeded` | Windows firewall blocks Docker: ask for a rule |

### 2.6 Record a 4K run (10 minutes)
With the phone publishing, in a second PowerShell:
```
cd D:\webrtc-lab\sfu-lab\tools\gate
$env:SFU_ROOM_SECRET="pick-your-own-long-secret-123"
$env:SFU="http://127.0.0.1:8090"
$env:RUN_LABEL="mobile5g"
node run4k.mjs
```
Leave the phone untouched, screen on, same spot. Results: `tools\gate\out4k\<label>-<time>.csv` and `.json`.
Environment knobs: `RUN_SECONDS` (600), `RUN_LAYER` (f), `RUN_ROOM` (demo), `RUN_USER` (phone), `RUN_WAIT` (180).
Compare the columns `fps` (counted from decoded frames) and `fps_chrome` (Chrome's own figure): they disagreed in the PC self-test and are not yet explained.

### 2.7 Stop
Press `Ctrl+C` in the SFU window. Stop the app on the phone. `docker compose down` in `monitoring` if you want the containers gone.

---

## 3. Checks that prove the code works (no phone needed)

| Command | What it proves |
|---|---|
| `node quality\validate.js --fast` (from `D:\webrtc-lab`) | detectors and formatting, run after every change |
| `node quality\validate.js` | adds all Go tests and `go mod tidy -diff`; finish with 0 errors |
| `node quality\validate.js --self-test` | each detector still catches its bad fixture |

Browser checks against a test SFU on port 8091 (open mode, no secret, unless noted). Start it first:
```
cd D:\webrtc-lab\sfu-lab
go build -o bin\sfu.exe ./cmd/sfu
.\bin\sfu.exe -addr 127.0.0.1:8091 -udp-port 50123 -viewer-udp-ports 50201-50230
```
Then in `tools\gate`, with `$env:SFU="http://127.0.0.1:8091"`:

| Script | What it proves |
|---|---|
| `node metrics-check.mjs` | `/metrics` values are real and move |
| `node load-check.mjs` | 10 publishers x 3 viewers: tiles play, no goroutine growth, clean teardown (about 3 minutes) |
| `node room-check.mjs` | token rules, room isolation, control endpoints (needs `GATE_TOKEN_BIN` and an SFU started **with** `SFU_ROOM_SECRET`) |
| `node gate.mjs` | the Stage 6 gate graph (bwe or loss policy) |

Stop the test SFU with `Get-NetTCPConnection -LocalPort 8091 -State Listen | ForEach-Object { Stop-Process -Id $_.OwningProcess }`.

---

## 4. Ports

| Port | Protocol | Used for |
|---|---|---|
| 8090 | TCP | pages, signaling, `/metrics` |
| 50000 | UDP | the publisher's media |
| 50001-50100 | UDP | one port per viewer |
| 9090 | TCP | Prometheus |
| 3000 | TCP | Grafana |

---

## 5. Troubleshooting

| Symptom | Likely cause and fix |
|---|---|
| Phone: `401 ... invalid or expired token` | token from another secret or older than 24 h; restart 2.1 and recopy |
| SFU window: `bind: Only one usage of each socket address` | an older SFU holds 8090: stop it (2.1) |
| SFU window: `bind: An attempt was made to access a socket in a way forbidden by its access permissions` | the same cause in other words: an SFU is **already running** on 8090 (check `Get-NetTCPConnection -LocalPort 8090 -State Listen`); use it, do not start a second one |
| `Cannot add the firewall rule` | not an Administrator window |
| Phone cannot connect at all | typed `.` instead of `:` before 8090; Tailscale off on the phone or PC |
| Tile appears but stays black | UDP 50000-50100 blocked: rerun `tailnet.ps1` as Administrator, send the first 15 SFU log lines (token lines removed) |
| Grafana empty | SFU not running, or `up.ps1` not rerun with the SFU's secret, or time range too old |
| After closing a page the viewer lingers about 30 s | the SFU only notices when ICE fails; known, not fixed |

---

## 6. Not done or not verified yet
- The 4K recorder has only run on the PC against a stand-in publisher at 720p, never against the phone.
- The public HTTPS server (Oracle VM plus Caddy, files in `deploy\`) is prepared but **not deployed**: the debit card was rejected.
- `deploy\setup.sh` and `deploy\sfu.service` have never run on a real VM.
- Dashboard: the containers were running and Grafana answered, but I have not seen the `sfu` target UP or the panels filled with live data from the phone.
- Tokens sit in page URLs, traffic is plain HTTP over Tailscale (which itself is encrypted), and there is no token revocation.

## Call test logs (no copy and paste)

Every call test writes CSV files into `sfu-lab\calllogs\` on the PC:

- `<time>-<case>-<room>-<user>.csv`: what the **phone** saw (events, network changes, receive resolution/fps/kbps, audio kbps, send kbps, RTT). The app uploads it every 5 s and when you press Leave.
- `<time>-<case>-sfu.csv`: what the **SFU** saw (every metric, every 2 s). Start it with `$env:SFU_ROOM_SECRET="<your secret>"; $env:SFU="http://127.0.0.1:8090"; $env:WATCH_CASE="wifi"; node tools\gate\callwatch.mjs` and stop with Ctrl+C.

Type the same case name in the app's "test case" field and in `WATCH_CASE`. While the phone has no network it keeps up to 400 rows and uploads them when the network returns.
