// Records one run of the phone publishing into a room: a headless Chrome viewer watches it while this
// script samples the viewer's own stats and the SFU's /metrics every 5 s, then writes a CSV and a summary.
// Start the SFU and publish from the phone first (or run this and publish within RUN_WAIT seconds).
import puppeteer from "puppeteer-core";
import { execFileSync } from "node:child_process";
import { appendFileSync, mkdirSync, writeFileSync } from "node:fs";

const base = process.env.SFU || "http://127.0.0.1:8090";
const chrome = process.env.GATE_CHROME || "C:/Program Files/Google/Chrome/Application/chrome.exe";
const tokenBin = process.env.GATE_TOKEN_BIN || "D:/webrtc-lab/sfu-lab/bin/roomtoken.exe";
const room = process.env.RUN_ROOM || "demo";
const user = process.env.RUN_USER || "phone";
const seconds = Number(process.env.RUN_SECONDS || 600);
const layer = process.env.RUN_LAYER || "f";
const waitSeconds = Number(process.env.RUN_WAIT || 180);
const label = (process.env.RUN_LABEL || "run").replace(/[^A-Za-z0-9_-]/g, "");
const outDir = process.env.OUT || "out4k";
const sleep = ms => new Promise(r => setTimeout(r, ms));

const secret = process.env.SFU_ROOM_SECRET || "";
const mint = (role, extra = []) =>
  execFileSync(tokenBin, ["-role", role, ...extra, "-ttl", "2h"], { env: process.env }).toString().trim();
const subTok = secret ? mint("sub", ["-room", room]) : "";
const metTok = secret ? mint("metrics") : "";
const withTok = (url, t) => (t ? url + (url.includes("?") ? "&" : "?") + "token=" + t : url);

const metrics = async () => {
  const res = await fetch(withTok(`${base}/metrics`, metTok));
  if (!res.ok) throw new Error(`/metrics answered ${res.status}`);
  return res.text();
};
const num = (text, re) => { const m = text.match(re); return m ? Number(m[1]) : null; };
const q = s => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const lineVal = (text, name, labels) => num(text, new RegExp(`^${name}\\{[^}]*${q(labels)}[^}]*\\} (\\S+)$`, "m"));
const median = a => { const s = a.filter(Number.isFinite).sort((x, y) => x - y); return s.length ? s[Math.floor(s.length / 2)] : null; };
const pct = (a, p) => { const s = a.filter(Number.isFinite).sort((x, y) => x - y); return s.length ? s[Math.min(s.length - 1, Math.floor(s.length * p))] : null; };

console.log(`waiting up to ${waitSeconds}s for ${room}/${user} to publish...`);
let live = false;
for (let t0 = Date.now(); Date.now() - t0 < waitSeconds * 1000 && !live; await sleep(3000)) {
  try {
    const res = await fetch(withTok(`${base}/simulcast-room?room=${room}`, subTok));
    if (res.status === 401) throw new Error("viewer token rejected: SFU_ROOM_SECRET must match the SFU's secret");
    live = (await res.json()).publishers.includes(user);
  } catch (e) { if (String(e).includes("rejected")) throw e; }
}
if (!live) { console.log("FAIL the publisher never appeared"); process.exit(1); }
console.log("publisher is live, starting the viewer");

const browser = await puppeteer.launch({
  executablePath: chrome,
  headless: "new",
  args: ["--autoplay-policy=no-user-gesture-required"],
});
const rows = [];
// Rows are appended to the CSV as they are sampled, so stopping early with Ctrl+C keeps the data.
mkdirSync(outDir, { recursive: true });
const stamp = new Date().toISOString().replace(/[:.]/g, "-").slice(0, 19);
const csvPath = `${outDir}/${label}-${stamp}.csv`;
let cols = null;
process.on("SIGINT", () => {
  console.log("\ninterrupted: saving what was collected so far");
  const code = finish();
  browser.close().catch(() => {}).finally(() => process.exit(code));
  setTimeout(() => process.exit(code), 5000);
});
try {
  const page = await browser.newPage();
  await page.goto(`${base}/simulcast-view.html?room=${room}&from=${user}${subTok ? "&token=" + subTok : ""}`);
  await page.evaluate(l => document.querySelector(`button.L[data-l="${l}"]`).click(), layer);
  await page.evaluate(() => document.getElementById("sub").click());
  await sleep(8000);

  const t0 = Date.now();
  let prev = null;
  while (Date.now() - t0 < seconds * 1000) {
    await sleep(5000);
    const v = await page.evaluate(async () => {
      if (typeof pc === "undefined" || !pc) return null;
      let out = null;
      (await pc.getStats()).forEach(s => {
        if (s.type === "inbound-rtp" && s.kind === "video") {
          out = {
            fps: s.framesPerSecond ?? null, w: s.frameWidth ?? 0, h: s.frameHeight ?? 0, bytes: s.bytesReceived,
            decoded: s.framesDecoded, dropped: s.framesDropped ?? 0, lost: s.packetsLost, pli: s.pliCount ?? 0,
            nack: s.nackCount ?? 0, freezes: s.freezeCount ?? 0, jitterMs: (s.jitter ?? 0) * 1000,
            decodeS: s.totalDecodeTime ?? 0,
          };
        }
      });
      return out;
    });
    let m = "";
    try { m = await metrics(); } catch (e) { console.log("metrics: " + e.message); }
    const now = Date.now();
    const kbps = v && prev ? ((v.bytes - prev.bytes) * 8) / (now - prev.t) : null;
    const decMs = v && prev && v.decoded > prev.decoded ? ((v.decodeS - prev.decodeS) / (v.decoded - prev.decoded)) * 1000 : null;
    // Chrome reports framesPerSecond only intermittently, so count decoded frames ourselves.
    const fpsCalc = v && prev ? Number((((v.decoded - prev.decoded) * 1000) / (now - prev.t)).toFixed(1)) : null;
    if (v) prev = { ...v, t: now };
    rows.push({
      t: Math.round((now - t0) / 1000),
      fps: fpsCalc,
      fps_chrome: v?.fps ?? null, w: v?.w ?? 0, h: v?.h ?? 0, recv_kbps: kbps === null ? null : Math.round(kbps),
      decode_ms: decMs === null ? null : Number(decMs.toFixed(1)),
      dropped: v?.dropped ?? null, lost: v?.lost ?? null, pli: v?.pli ?? null, nack: v?.nack ?? null,
      freezes: v?.freezes ?? null, jitter_ms: v ? Number(v.jitterMs.toFixed(1)) : null,
      rtt_ms: num(m, /^sfu_viewer_rtt_ms\{[^}]*\} (\S+)$/m),
      est_kbps: num(m, /^sfu_viewer_estimate_kbps\{[^}]*\} (\S+)$/m),
      send_kbps: num(m, /^sfu_viewer_send_kbps\{[^}]*\} (\S+)$/m),
      pub_f_kbps: lineVal(m, "sfu_publisher_layer_kbps", `user="${user}",layer="f"`),
      pub_h_kbps: lineVal(m, "sfu_publisher_layer_kbps", `user="${user}",layer="h"`),
      pub_q_kbps: lineVal(m, "sfu_publisher_layer_kbps", `user="${user}",layer="q"`),
      kf_viewer_pli: lineVal(m, "sfu_keyframe_requests_total", 'reason="viewer_pli"'),
      kf_switch: lineVal(m, "sfu_keyframe_requests_total", 'reason="layer_switch"'),
      kf_suppressed: lineVal(m, "sfu_keyframe_requests_total", 'reason="viewer_pli_suppressed"'),
      pub_rtt_ms: num(m, /^sfu_publisher_rtt_ms\{[^}]*\} (\S+)$/m),
      pub_f_recv: lineVal(m, "sfu_publisher_received_packets_total", `user="${user}",layer="f"`),
      pub_f_lost: lineVal(m, "sfu_publisher_lost_packets_total", `user="${user}",layer="f"`),
      pub_f_recovered: lineVal(m, "sfu_publisher_recovered_packets_total", `user="${user}",layer="f"`),
      viewer_dropped: num(m, /^sfu_viewer_dropped_packets_total\{[^}]*\} (\S+)$/m),
    });
    const r = rows[rows.length - 1];
    if (!cols) { cols = Object.keys(r); appendFileSync(csvPath, cols.join(",") + "\n"); }
    appendFileSync(csvPath, cols.map(c => r[c] ?? "").join(",") + "\n");
    console.log(`t=${r.t}s fps=${r.fps ?? "-"} ${r.w}x${r.h} recv=${r.recv_kbps ?? "-"}kbps rtt=${r.rtt_ms ?? "-"}ms est=${r.est_kbps ?? "-"} pli=${r.pli ?? "-"} lost=${r.lost ?? "-"}`);
  }
} finally {
  await browser.close();
}

function finish() {
if (!rows.length) { console.log("no samples were collected"); return 1; }
const fps = rows.map(r => r.fps);
const last = rows[rows.length - 1] || {};
const first = rows[0] || {};
const pliTotal = (last.pli ?? 0) - (first.pli ?? 0);
const lostTotal = (last.lost ?? 0) - (first.lost ?? 0);
const droppedTotal = (last.dropped ?? 0) - (first.dropped ?? 0);
const pubLost = (last.pub_f_lost ?? 0) - (first.pub_f_lost ?? 0);
const pubRecv = (last.pub_f_recv ?? 0) - (first.pub_f_recv ?? 0);
const pubRec = (last.pub_f_recovered ?? 0) - (first.pub_f_recovered ?? 0);
const good = fps.filter(f => f !== null && f >= 25).length;
const summary = {
  samples: rows.length, seconds, layer, resolution: `${last.w}x${last.h}`,
  fps_median: median(fps), fps_p10: pct(fps, 0.1), share_of_samples_at_25fps_or_more: rows.length ? Number((good / rows.length).toFixed(2)) : null,
  recv_kbps_median: median(rows.map(r => r.recv_kbps)), est_kbps_median: median(rows.map(r => r.est_kbps)),
  rtt_ms_median: median(rows.map(r => r.rtt_ms)), rtt_ms_p95: pct(rows.map(r => r.rtt_ms), 0.95), rtt_ms_max: Math.max(...rows.map(r => r.rtt_ms ?? 0)),
  decode_ms_median: median(rows.map(r => r.decode_ms)),
  viewer_pli_total: pliTotal, packets_lost_total: lostTotal, frames_dropped_total: droppedTotal,
  freezes_total: (last.freezes ?? 0) - (first.freezes ?? 0),
  pub_rtt_ms_median: median(rows.map(r => r.pub_rtt_ms)), pub_rtt_ms_p95: pct(rows.map(r => r.pub_rtt_ms), 0.95),
  phone_to_sfu_lost_f: pubLost, phone_to_sfu_received_f: pubRecv,
  phone_to_sfu_loss_percent_f: pubRecv + pubLost > 0 ? Number(((pubLost / (pubRecv + pubLost)) * 100).toFixed(2)) : null,
  phone_to_sfu_recovered_f: pubRec,
  phone_to_sfu_unrecovered_percent_f: pubRecv + pubLost > 0 ? Number((((pubLost - pubRec) / (pubRecv + pubLost)) * 100).toFixed(2)) : null,
  sfu_dropped_to_viewer: (last.viewer_dropped ?? 0) - (first.viewer_dropped ?? 0),
  viewer_pli_forwarded: (last.kf_viewer_pli ?? 0) - (first.kf_viewer_pli ?? 0),
  viewer_pli_suppressed: (last.kf_suppressed ?? 0) - (first.kf_suppressed ?? 0),
  hint_for_P16: pliTotal === 0 ? "no viewer PLIs in this run"
    : lostTotal === 0 ? (droppedTotal > 0 ? "PLIs with dropped frames but no loss: the viewer's decoder/CPU is the first suspect" : "PLIs with no loss and no dropped frames: look at the publisher's keyframe pacing")
    : pubLost >= 0.5 * lostTotal ? "most of the viewer's loss already happened between the phone and the SFU: the phone's network path is the first suspect"
    : pubLost < 0.1 * lostTotal ? "the loss happens after the SFU (SFU to viewer, same PC): look at forwarding bursts and the viewer's socket buffer, not the phone's network"
    : "loss is split between the phone leg and the SFU-to-viewer leg",
  csv: csvPath,
};
writeFileSync(csvPath.replace(".csv", ".json"), JSON.stringify(summary, null, 1));
console.log("\nSUMMARY");
console.log(JSON.stringify(summary, null, 1));
return rows.length >= 3 ? 0 : 1;
}
process.exit(finish());
