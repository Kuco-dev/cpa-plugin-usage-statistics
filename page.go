package main

// usagePageHTML renders the public dashboard shell, never credentials or data.
// Management requests remain authenticated by CPA. The isolated compatibility
// adapter below reads an existing same-origin Management Center saved login;
// memory-only or cross-origin logins require host support and fail closed.
func usagePageHTML() string {
	return `<!doctype html>
<html lang="ko">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Usage &amp; Cost</title>
<style>
/* CPAMC management UI dark theme tokens (warm gray). */
:root {
  color-scheme: dark;
  font-family: Inter, ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif;
  --bg: #151412;
  --fg: #f6f4f1;
  --muted: #9c958d;
  --muted-2: #c9c3bb;
  --border: #3a3530;
  --border-strong: #4a453f;
  --card: #1d1b18;
  --card-2: #262320;
  --hover: #2e2a26;
  --primary: #8b8680;
  --primary-hover: #9a948e;
  --ok: #10b981;
  --ok-text: #6ee7b7;
  --ok-bg: rgba(6,78,59,.3);
  --ok-border: #059669;
  --warn: #ffd862;
  --err: #c65746;
  --err-text: #f1b0a6;
  --err-bg: rgba(198,87,70,.24);
  --err-border: rgba(198,87,70,.5);
  --radius: 12px;
}
* { box-sizing: border-box; }
body { margin: 0; background: var(--bg); color: var(--fg); }
main { max-width: 1280px; margin: 0 auto; padding: 28px 24px; }
.hero { background: var(--card); border: 1px solid var(--border); border-radius: 16px; padding: 22px 24px; margin-bottom: 24px; position: relative; overflow: hidden; }
.hero::after { content: "USAGE"; position: absolute; right: 18px; top: 50%; transform: translateY(-50%);
  font-size: 64px; font-weight: 800; letter-spacing: .04em; color: rgba(246,244,241,.04); pointer-events: none; }
.hero .eyebrow { font-size: 11px; color: var(--muted); text-transform: uppercase; letter-spacing: .14em; margin-bottom: 6px; }
h1 { font-size: 26px; margin: 0 0 6px; letter-spacing: -.02em; font-weight: 750; }
h2 { font-size: 11px; margin: 28px 0 12px; color: var(--muted); font-weight: 650; text-transform: uppercase; letter-spacing: .12em; }
.sub { color: var(--muted); font-size: 12.5px; }
.row { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
input, select, button {
  font: inherit; color: var(--fg); background: var(--card-2);
  border: 1px solid var(--border); border-radius: 10px; padding: 8px 13px;
}
input::placeholder { color: var(--muted); }
input:focus, select:focus { outline: none; border-color: var(--border-strong); }
button { cursor: pointer; transition: background .15s, border-color .15s, color .15s; color: var(--muted-2); }
button:hover { background: var(--hover); border-color: var(--border-strong); color: var(--fg); }
button.primary { background: var(--primary); color: #fff; border-color: var(--primary); font-weight: 550; }
button.primary:hover { background: var(--primary-hover); border-color: var(--primary-hover); }
button.danger { background: var(--err); color: #fff; border-color: var(--err); font-weight: 550; }
button.toggle-on { background: var(--primary); color: #fff; border-color: var(--primary); }
.cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 12px; }
.card { background: var(--card); border: 1px solid var(--border); border-radius: var(--radius); padding: 16px 18px; transition: border-color .15s, background .15s; }
.card:hover { border-color: var(--border-strong); background: var(--card-2); }
.card .label { font-size: 11px; color: var(--muted); text-transform: uppercase; letter-spacing: .06em; }
.card .value { font-size: 22px; font-weight: 700; margin-top: 8px; word-break: break-all; letter-spacing: -.01em; }
.card .note { font-size: 11px; color: var(--warn); margin-top: 4px; }
.panel { background: var(--card); border: 1px solid var(--border); border-radius: var(--radius); padding: 6px 14px; }
table { width: 100%; border-collapse: collapse; font-size: 13px; }
th, td { text-align: right; padding: 9px 10px; border-bottom: 1px solid var(--border); white-space: nowrap; }
tbody tr:last-child td { border-bottom: none; }
th:first-child, td:first-child { text-align: left; }
th { color: var(--muted); font-weight: 550; font-size: 11px; text-transform: uppercase; letter-spacing: .06em; }
tbody tr { transition: background .12s; }
tbody tr:hover { background: var(--card-2); }
.notice { background: var(--card); border: 1px solid var(--warn); border-left: 3px solid var(--warn);
  border-radius: 10px; padding: 10px 12px; font-size: 12px; margin: 8px 0; border-color: var(--border); border-left-color: var(--warn); color: var(--muted-2); }
.error { border-left-color: var(--err); color: var(--err-text); }
.chart-box { background: var(--card); border: 1px solid var(--border); border-radius: var(--radius); padding: 16px 18px; transition: border-color .15s; }
.chart-box:hover { border-color: var(--border-strong); }
.charts { display: grid; grid-template-columns: repeat(auto-fill, minmax(360px, 1fr)); gap: 12px; }
canvas { width: 100%; height: 170px; display: block; }
.chart-title { font-size: 11px; color: var(--muted); margin-bottom: 10px; font-weight: 600; text-transform: uppercase; letter-spacing: .08em; }
.hidden { display: none !important; }
.pill { display: inline-block; font-size: 11px; font-weight: 550; border: 1px solid var(--border); border-radius: 6px; padding: 2px 9px; color: var(--muted); background: var(--card-2); }
.pill.ok { color: var(--ok-text); border-color: var(--ok-border); background: var(--ok-bg); }
.pill.bad { color: var(--err-text); border-color: var(--err-border); background: var(--err-bg); }
.pill.auto { color: var(--muted-2); border-color: var(--border-strong); background: var(--card-2); }
dialog { background: var(--card); color: var(--fg); border: 1px solid var(--border); border-radius: 14px; max-width: 460px; width: 92vw; padding: 20px; }
dialog::backdrop { background: rgba(0,0,0,.6); }
.field { margin: 10px 0; }
.field label { display: block; font-size: 12px; color: var(--muted); margin-bottom: 4px; }
.field input { width: 100%; }
@media (max-width: 640px) { main { padding: 14px; } canvas { height: 140px; } .hero::after { display: none; } }
</style>
</head>
<body>
<main>
  <div class="hero">
    <div class="eyebrow">Usage &amp; Cost</div>
    <h1>사용량 및 비용</h1>
    <div class="sub">logs/access.log에서 수집한 토큰 사용량과 예상 비용 통계입니다. 주요 모델 가격은 자동으로 등록됩니다.</div>
  </div>


  <section class="row" style="margin-bottom:14px">
    <select id="range-select">
      <option value="24h">최근 24시간</option>
      <option value="7d" selected>최근 7일</option>
      <option value="30d">최근 30일</option>
      <option value="all">전체</option>
    </select>
    <span class="row" style="gap:0">
      <button id="cur-usd" class="toggle-on" style="border-radius:10px 0 0 10px">USD</button>
      <button id="cur-krw" style="border-radius:0 10px 10px 0">KRW</button>
    </span>
    <button id="refresh-btn">새로고침</button>
    <button id="pricing-btn">가격 설정</button>
    <button id="rate-btn">환율 설정</button>
    <button id="cleanup-btn" class="danger">정리 실행</button>
    <span id="status-pill" class="pill">연결 중…</span>
    <span id="key-source-pill" class="pill auto hidden">자동 인증</span>
  </section>

  <div id="msg"></div>

  <section id="content" class="hidden">
    <h2>요약</h2>
    <div class="cards" id="summary-cards"></div>

    <h2>차트</h2>
    <div class="charts">
      <div class="chart-box"><div class="chart-title">시간별 입력 토큰</div><canvas id="c-input"></canvas></div>
      <div class="chart-box"><div class="chart-title">시간별 출력 토큰</div><canvas id="c-output"></canvas></div>
      <div class="chart-box"><div class="chart-title">시간별 전체 토큰</div><canvas id="c-total"></canvas></div>
      <div class="chart-box"><div class="chart-title">시간별 예상 비용</div><canvas id="c-cost"></canvas></div>
      <div class="chart-box"><div class="chart-title">모델별 토큰 사용량</div><canvas id="c-model-tokens"></canvas></div>
      <div class="chart-box"><div class="chart-title">모델별 예상 비용</div><canvas id="c-model-cost"></canvas></div>
    </div>

    <h2>모델별 통계</h2>
    <div class="panel" style="overflow-x:auto">
      <table>
        <thead><tr>
          <th>모델</th><th>이벤트 수</th><th>입력 토큰</th><th>출력 토큰</th>
          <th>기록된 전체</th><th>계산된 전체</th><th>예상 비용</th><th>가격</th><th>마지막 사용</th>
        </tr></thead>
        <tbody id="model-table"></tbody>
      </table>
    </div>

    <h2>진단</h2>
    <div class="cards" id="health-cards"></div>
  </section>

  <dialog id="pricing-dialog">
    <h2 style="margin-top:0;text-transform:none;letter-spacing:0;font-size:15px;color:var(--fg)">모델 가격 설정 (USD / 1M tokens)</h2>
    <div class="notice">주요 모델의 가격은 이벤트 수집 시 자동으로 등록됩니다. 여기서 저장하면 수동 가격이 자동 가격보다 우선 적용됩니다.</div>
    <div class="field"><label>모델명</label><input id="p-model" list="model-list"><datalist id="model-list"></datalist></div>
    <div class="field"><label>입력 토큰 가격 (USD per 1M)</label><input id="p-input" type="number" step="any" min="0"></div>
    <div class="field"><label>출력 토큰 가격 (USD per 1M)</label><input id="p-output" type="number" step="any" min="0"></div>
    <div class="field"><label><input id="p-recalc" type="checkbox" style="width:auto"> 이 모델의 과거 이벤트 비용도 재계산 (명시적 재계산)</label></div>
    <div class="row" style="justify-content:flex-end">
      <button id="p-cancel">닫기</button>
      <button id="p-save" class="primary">저장</button>
    </div>
    <div id="p-list" style="margin-top:12px;font-size:12px"></div>
  </dialog>

  <dialog id="rate-dialog">
    <h2 style="margin-top:0;text-transform:none;letter-spacing:0;font-size:15px;color:var(--fg)">USD/KRW 환율 설정</h2>
    <div class="notice">환율 출처가 확정되지 않아 수동 설정 방식입니다. 외부 환율 API는 호출하지 않습니다.</div>
    <div class="field"><label>1 USD당 KRW</label><input id="r-rate" type="number" step="any" min="0"></div>
    <div class="field"><label>출처 (선택)</label><input id="r-source" placeholder="예: 한국은행 고시환율"></div>
    <div id="r-info" style="font-size:12px;color:var(--muted)"></div>
    <div class="row" style="justify-content:flex-end;margin-top:10px">
      <button id="r-cancel">닫기</button>
      <button id="r-save" class="primary">저장</button>
    </div>
  </dialog>

<script>
"use strict";
const API = "/v0/management/usage-statistics";
let currency = "USD";
let exchangeRate = null; // {rate, effectiveAt, ...} or null
let lastData = { summary: null, timeseries: null, modelSeries: null, models: null, health: null };


const $ = (id) => document.getElementById(id);
const msgBox = $("msg");

// ---- read-only Management Center saved-login compatibility adapter ----
// Verified against CPAMC v1.27.3 (enc::v2::), with legacy v1 compatibility.
// This is not a session API or encryption. Never write or migrate credentials.
const savedLogin = (() => {
  const salt = "cli-proxy-api-webui::secure-storage";
  return () => {
    try {
      if (window.parent !== window && window.parent.location.origin !== location.origin) return "";
      if (localStorage.getItem("isLoggedIn") !== "true") return "";
      const raw = localStorage.getItem("cli-proxy-auth") || "";
      const legacy = raw.startsWith("enc::v1::");
      if (!legacy && !raw.startsWith("enc::v2::")) return "";
      const keyBytes = new TextEncoder().encode(salt + "|" + location.host + (legacy ? "|" + navigator.userAgent : ""));
      const bin = atob(raw.slice(9));
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i) ^ keyBytes[i % keyBytes.length];
      const parsed = JSON.parse(new TextDecoder().decode(bytes));
      const state = parsed && parsed.state;
      if (!state || state.rememberPassword !== true || typeof state.apiBase !== "string") return "";
      const base = new URL(state.apiBase);
      if (base.origin !== location.origin || base.pathname.replace(/\/$/, "") !== "" || base.search || base.hash || base.username || base.password) return "";
      return typeof state.managementKey === "string" ? state.managementKey.trim() : "";
    } catch { return ""; }
  };
})();

function loginRequired() {
  return Object.assign(new Error("Management Center 로그인이 필요하거나 저장된 로그인이 만료되었습니다. 같은 주소의 Management Center에서 로그인 상태를 갱신하세요. 이 호스트는 저장된 로그인만 공유하므로 ‘비밀번호 기억’이 필요합니다."), { auth: true });
}

let authRevision = 0;
function clearSessionView() {
  lastData = { summary: null, timeseries: null, modelSeries: null, models: null, health: null };
  exchangeRate = null;
  $("content").classList.add("hidden");
  $("key-source-pill").classList.add("hidden");
  $("status-pill").textContent = "로그인 갱신 필요";
  $("status-pill").className = "pill bad";
  for (const id of ["summary-cards", "model-table", "health-cards", "model-list", "p-list", "r-info"]) $(id).textContent = "";
  for (const id of ["p-model", "p-input", "p-output", "r-rate", "r-source"]) $(id).value = "";
  $("p-recalc").checked = false;
  $("pricing-dialog").close();
  $("rate-dialog").close();
  showMessage(loginRequired().message, true);
}
window.addEventListener("storage", (event) => {
  if (event.key === null || event.key === "cli-proxy-auth" || event.key === "isLoggedIn") {
    authRevision++;
    clearSessionView();
  }
});

// Serialize every request, including settings writes: the CPA host bans an IP
// after five failures, so parallel startup probes are unsafe with an expired key.
const api = (() => {
  let queue = Promise.resolve();
  const blockedKeys = new Set(); // memory only; never retry these credentials in this page
  return (path, opts = {}) => {
    const key = savedLogin();
    const revision = authRevision;
    const request = queue.then(async () => {
      if (!key || blockedKeys.has(key) || savedLogin() !== key || revision !== authRevision) throw loginRequired();
      const match = typeof path === "string" && path.match(/^\/(capabilities|summary|timeseries|models|events|health|pricing|exchange-rate|cleanup)(?:\?[^#]*)?$/);
      const method = (opts.method || "GET").toUpperCase();
      const allowed = match && (method === "GET" && match[1] !== "cleanup" || method === "PUT" && ["pricing", "exchange-rate"].includes(match[1]) || method === "POST" && match[1] === "cleanup");
      if (!allowed) throw new Error("허용되지 않은 통계 API 요청입니다.");
      const url = new URL(API + path, location.origin);
      if ([...url.searchParams.keys()].some(name => !["from", "to", "bucket", "groupBy", "model", "limit", "offset"].includes(name))) throw new Error("허용되지 않은 통계 API 쿼리입니다.");
      const controller = new AbortController();
      const timeout = setTimeout(() => controller.abort(), 15000);
      try {
        const res = await fetch(API + path, {
          method,
          body: opts.body,
          credentials: "omit",
          mode: "same-origin",
          redirect: "error",
          cache: "no-store",
          referrerPolicy: "no-referrer",
          signal: controller.signal,
          headers: {
            ...(opts.body ? { "Content-Type": "application/json" } : {}),
            "Authorization": "Bearer " + key,
          },
        }).catch(() => {
          // A lost response may still count as an auth failure at the host.
          blockedKeys.add(key);
          throw loginRequired();
        });
        if (res.status === 401 || res.status === 403) {
          blockedKeys.add(key);
          throw loginRequired();
        }
        const data = await res.json().catch((err) => {
          if (!controller.signal.aborted && err && err.name === "SyntaxError") return {};
          blockedKeys.add(key);
          throw loginRequired();
        });
        if (savedLogin() !== key || revision !== authRevision) throw loginRequired();
        if (!res.ok) throw new Error(data.error || ("HTTP " + res.status));
        return data;
      } finally {
        clearTimeout(timeout);
      }
    });
    queue = request.catch(() => {});
    return request.catch((err) => {
      if (err.auth) clearSessionView();
      throw err;
    });
  };
})();

function showMessage(text, isError) {
  msgBox.innerHTML = "";
  if (!text) return;
  const div = document.createElement("div");
  div.className = "notice" + (isError ? " error" : "");
  div.textContent = text;
  msgBox.appendChild(div);
}

function rangeParams() {
  const value = $("range-select").value;
  if (value === "all") return "";
  const now = new Date();
  const from = new Date(now);
  if (value === "24h") from.setHours(now.getHours() - 24);
  if (value === "7d") from.setDate(now.getDate() - 7);
  if (value === "30d") from.setDate(now.getDate() - 30);
  return "?from=" + encodeURIComponent(from.toISOString()) + "&to=" + encodeURIComponent(now.toISOString());
}

function bucketParam() {
  return $("range-select").value === "24h" ? "hour" : ($("range-select").value === "all" ? "day" : ($("range-select").value === "7d" ? "hour" : "day"));
}

// ---- currency formatting (display rounding is separate from stored USD) ----
function formatUSD(v) {
  if (v == null) return "N/A";
  if (v === 0) return "$0";
  if (Math.abs(v) < 0.01) return "$" + v.toFixed(6);
  if (Math.abs(v) < 1) return "$" + v.toFixed(4);
  return "$" + v.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}
function formatKRW(usd) {
  if (usd == null) return "N/A";
  if (!exchangeRate || !exchangeRate.rate) return "환율 미설정";
  const v = usd * exchangeRate.rate;
  if (v === 0) return "₩0";
  if (Math.abs(v) < 1) return "₩" + v.toFixed(2);
  return "₩" + Math.round(v).toLocaleString("ko-KR");
}
function formatCost(usd) { return currency === "USD" ? formatUSD(usd) : formatKRW(usd); }
function formatInt(v) { return v == null ? "N/A" : Number(v).toLocaleString(); }

// ---- rendering ----
function card(label, value, note) {
  return '<div class="card"><div class="label">' + label + '</div><div class="value">' + value + '</div>' +
    (note ? '<div class="note">' + note + '</div>' : "") + "</div>";
}

function renderSummary(s) {
  const krwNote = currency === "KRW" && (!exchangeRate || !exchangeRate.rate)
    ? "환율이 설정되지 않았습니다. [환율 설정]에서 등록하세요." : "";
  $("summary-cards").innerHTML =
    card("전체 이벤트 수", formatInt(s.events)) +
    card("입력 토큰 합계", formatInt(s.inputTokens)) +
    card("출력 토큰 합계", formatInt(s.outputTokens)) +
    card("전체 토큰 합계", formatInt(s.totalTokens)) +
    card("예상 비용", formatCost(s.estimatedCostUsd), krwNote) +
    card("가격 미등록 이벤트", formatInt(s.unpricedEvents)) +
    card("토큰 합계 불일치", formatInt(s.mismatchEvents)) +
    card("마지막 수집 시각", s.lastCollectedAt ? new Date(s.lastCollectedAt).toLocaleString() : "N/A");
}

function setupCanvas(canvas) {
  const ctx = canvas.getContext("2d");
  const dpr = window.devicePixelRatio || 1;
  const w = canvas.clientWidth, h = canvas.clientHeight;
  canvas.width = w * dpr; canvas.height = h * dpr;
  ctx.scale(dpr, dpr);
  ctx.clearRect(0, 0, w, h);
  return { ctx, w, h };
}

// Warm-gray dark theme chart tokens (matches the management UI).
const CHART = {
  line: "#c9c3bb",
  fillTop: "rgba(201,195,187,.22)",
  fillBottom: "rgba(201,195,187,0)",
  dotRing: "rgba(201,195,187,.35)",
  grid: "rgba(246,244,241,.05)",
  text: "#9c958d",
  palette: ["#c9c3bb", "#10b981", "#ffd862", "#c65746", "#8b8680", "#6ee7b7", "#e0aa14", "#f1b0a6"],
};

function emptyChart(ctx, h) {
  ctx.fillStyle = CHART.text; ctx.font = "12px sans-serif";
  ctx.fillText("데이터 없음", 10, h / 2);
}

// Smooth line chart with horizontal grid lines and gradient area fill,
// matching the management UI aesthetic.
function drawLineChart(canvas, labels, values, formatValue) {
  const { ctx, w, h } = setupCanvas(canvas);
  if (!values.length) { emptyChart(ctx, h); return; }

  const pad = { l: 10, r: 10, t: 14, b: 20 };
  const max = Math.max(...values, 1);
  const plotW = w - pad.l - pad.r;
  const plotH = h - pad.t - pad.b;
  const stepX = plotW / Math.max(values.length - 1, 1);
  const xAt = (i) => pad.l + i * stepX;
  const yAt = (v) => pad.t + plotH - (v / max) * plotH;

  // grid lines
  ctx.strokeStyle = CHART.grid;
  ctx.lineWidth = 1;
  for (let g = 0; g <= 3; g++) {
    const y = pad.t + (plotH * g) / 3;
    ctx.beginPath(); ctx.moveTo(pad.l, y); ctx.lineTo(w - pad.r, y); ctx.stroke();
  }

  // area fill
  const grad = ctx.createLinearGradient(0, pad.t, 0, h - pad.b);
  grad.addColorStop(0, CHART.fillTop);
  grad.addColorStop(1, CHART.fillBottom);
  ctx.beginPath();
  ctx.moveTo(xAt(0), yAt(values[0]));
  for (let i = 1; i < values.length; i++) {
    const x0 = xAt(i - 1), y0 = yAt(values[i - 1]);
    const x1 = xAt(i), y1 = yAt(values[i]);
    const cx = (x0 + x1) / 2;
    ctx.bezierCurveTo(cx, y0, cx, y1, x1, y1);
  }
  ctx.lineTo(xAt(values.length - 1), h - pad.b);
  ctx.lineTo(pad.l, h - pad.b);
  ctx.closePath();
  ctx.fillStyle = grad;
  ctx.fill();

  // line
  ctx.beginPath();
  ctx.moveTo(xAt(0), yAt(values[0]));
  for (let i = 1; i < values.length; i++) {
    const x0 = xAt(i - 1), y0 = yAt(values[i - 1]);
    const x1 = xAt(i), y1 = yAt(values[i]);
    const cx = (x0 + x1) / 2;
    ctx.bezierCurveTo(cx, y0, cx, y1, x1, y1);
  }
  ctx.strokeStyle = CHART.line;
  ctx.lineWidth = 2;
  ctx.lineJoin = "round";
  ctx.stroke();

  // end point dot
  const lastX = xAt(values.length - 1), lastY = yAt(values[values.length - 1]);
  ctx.beginPath(); ctx.arc(lastX, lastY, 3, 0, Math.PI * 2);
  ctx.fillStyle = CHART.line; ctx.fill();
  ctx.beginPath(); ctx.arc(lastX, lastY, 5.5, 0, Math.PI * 2);
  ctx.strokeStyle = CHART.dotRing; ctx.lineWidth = 2; ctx.stroke();

  // labels
  ctx.fillStyle = CHART.text; ctx.font = "10px sans-serif";
  ctx.fillText(labels[0] || "", pad.l, h - 6);
  const lastLabel = labels[labels.length - 1] || "";
  ctx.fillText(lastLabel, w - pad.r - ctx.measureText(lastLabel).width, h - 6);
  ctx.fillText(formatValue(max), pad.l, 10);
}

// Multi-series line chart: one line per model over the shared time buckets.
function drawMultiLineChart(canvas, labels, seriesList, formatValue) {
  const { ctx, w, h } = setupCanvas(canvas);
  const nonEmpty = seriesList.filter(s => s.values.some(v => v > 0));
  if (!labels.length || !nonEmpty.length) { emptyChart(ctx, h); return; }

  const palette = CHART.palette;
  const legendH = 16;
  const pad = { l: 10, r: 10, t: 14, b: 20 + legendH };
  const max = Math.max(...nonEmpty.flatMap(s => s.values), 1);
  const plotW = w - pad.l - pad.r;
  const plotH = h - pad.t - pad.b;
  const stepX = plotW / Math.max(labels.length - 1, 1);
  const xAt = (i) => pad.l + i * stepX;
  const yAt = (v) => pad.t + plotH - (v / max) * plotH;

  ctx.strokeStyle = CHART.grid;
  ctx.lineWidth = 1;
  for (let g = 0; g <= 3; g++) {
    const y = pad.t + (plotH * g) / 3;
    ctx.beginPath(); ctx.moveTo(pad.l, y); ctx.lineTo(w - pad.r, y); ctx.stroke();
  }

  nonEmpty.slice(0, palette.length).forEach((series, si) => {
    const color = palette[si % palette.length];
    ctx.beginPath();
    ctx.moveTo(xAt(0), yAt(series.values[0] || 0));
    for (let i = 1; i < labels.length; i++) {
      const x0 = xAt(i - 1), y0 = yAt(series.values[i - 1] || 0);
      const x1 = xAt(i), y1 = yAt(series.values[i] || 0);
      const cx = (x0 + x1) / 2;
      ctx.bezierCurveTo(cx, y0, cx, y1, x1, y1);
    }
    ctx.strokeStyle = color;
    ctx.lineWidth = 1.8;
    ctx.lineJoin = "round";
    ctx.stroke();
  });

  // legend
  ctx.font = "10px sans-serif";
  let lx = pad.l;
  const ly = h - 6;
  nonEmpty.slice(0, palette.length).forEach((series, si) => {
    const color = palette[si % palette.length];
    const name = series.name.length > 22 ? series.name.slice(0, 21) + "…" : series.name;
    ctx.fillStyle = color;
    ctx.fillRect(lx, ly - 7, 8, 3);
    lx += 11;
    ctx.fillStyle = CHART.text;
    ctx.fillText(name, lx, ly - 2);
    lx += ctx.measureText(name).width + 12;
  });
  ctx.fillStyle = CHART.text;
  ctx.fillText(formatValue(max), pad.l, 10);
}

function renderTimeseries(ts) {
  const labels = ts.points.map(p => p.bucket.slice(5));
  drawLineChart($("c-input"), labels, ts.points.map(p => p.inputTokens), formatInt);
  drawLineChart($("c-output"), labels, ts.points.map(p => p.outputTokens), formatInt);
  drawLineChart($("c-total"), labels, ts.points.map(p => p.totalTokens), formatInt);
  drawLineChart($("c-cost"), labels, ts.points.map(p => p.estimatedCostUsd), v => formatCost(v));
}

// renderModelCharts draws per-model multi-line charts from the grouped
// timeseries (one line per model over the shared time buckets).
function renderModelCharts(grouped) {
  const points = (grouped && grouped.points) || [];
  const buckets = [...new Set(points.map(p => p.bucket))].sort();
  const labels = buckets.map(b => b.slice(5));
  const byModel = new Map();
  points.forEach(p => {
    if (!byModel.has(p.model)) byModel.set(p.model, new Map());
    byModel.get(p.model).set(p.bucket, p);
  });
  const totals = [...byModel.entries()].map(([name, m]) => ({
    name,
    total: [...m.values()].reduce((acc, p) => acc + (p.totalTokens || 0), 0),
    map: m,
  })).sort((a, b) => b.total - a.total).slice(0, 8);

  const tokenSeries = totals.map(s => ({
    name: s.name,
    values: buckets.map(b => (s.map.get(b) || {}).totalTokens || 0),
  }));
  const costSeries = totals.map(s => ({
    name: s.name,
    values: buckets.map(b => (s.map.get(b) || {}).estimatedCostUsd || 0),
  }));
  drawMultiLineChart($("c-model-tokens"), labels, tokenSeries, formatInt);
  drawMultiLineChart($("c-model-cost"), labels, costSeries, v => formatCost(v));
}

function renderModels(data) {
  const models = data.models || [];
  $("model-table").innerHTML = models.map(m =>
    "<tr><td>" + escapeHTML(m.model) + "</td><td>" + formatInt(m.events) + "</td><td>" + formatInt(m.inputTokens) +
    "</td><td>" + formatInt(m.outputTokens) + "</td><td>" + formatInt(m.reportedTotalTokens) +
    "</td><td>" + formatInt(m.calculatedTotalTokens) + "</td><td>" + formatCost(m.estimatedCostUsd) +
    '</td><td>' + (m.hasPricing ? '<span class="pill ok">등록</span>' : '<span class="pill bad">미등록</span>') +
    "</td><td>" + (m.lastUsedAt ? new Date(m.lastUsedAt).toLocaleString() : "N/A") + "</td></tr>"
  ).join("") || '<tr><td colspan="9" style="text-align:center;color:var(--muted)">데이터 없음</td></tr>';
  const datalist = $("model-list");
  datalist.innerHTML = models.map(m => '<option value="' + escapeHTML(m.model) + '">').join("");
}

function renderHealth(h) {
  const c = h.collector || {};
  $("health-cards").innerHTML =
    card("Collector 상태", h.healthy ? '<span class="pill ok">정상</span>' : '<span class="pill bad">오류</span>', c.lastError || "") +
    card("마지막 오프셋", formatInt(c.lastOffset) + " / " + formatInt(c.lastSize) + " bytes") +
    card("파싱 오류 수", formatInt(h.parserErrorCount)) +
    card("토큰 합계 불일치 수", formatInt(h.totalTokensMismatchCount)) +
    card("마지막 정리", h.lastCleanupAt ? new Date(h.lastCleanupAt).toLocaleString() : "아직 없음",
      h.lastCleanupResult ? "삭제 이벤트: " + formatInt(h.lastCleanupResult.deletedEvents) : "");
  const note = document.createElement("div");
  note.className = "notice";
  note.textContent = "응답 시간(latency)·TTFT·Provider·상태 코드 통계는 현재 access.log에 해당 필드가 없어 제공되지 않습니다.";
  $("health-cards").appendChild(note);
}

function escapeHTML(s) {
  return String(s).replace(/[&<>"']/g, ch => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[ch]));
}

// ---- load ----
async function loadAll() {
  showMessage("");
  try {
    const range = rangeParams();
    const bucket = bucketParam();
    const tsQuery = range ? range + "&bucket=" + bucket : "?bucket=" + bucket;
    const [summary, timeseries, modelSeries, models, health, rate] = await Promise.all([
      api("/summary" + range),
      api("/timeseries" + tsQuery),
      api("/timeseries" + tsQuery + "&groupBy=model"),
      api("/models" + range),
      api("/health"),
      api("/exchange-rate"),
    ]);
    exchangeRate = rate && rate.rate ? rate : null;
    lastData = { summary, timeseries, modelSeries, models, health };
    $("content").classList.remove("hidden");
    renderSummary(summary);
    renderTimeseries(timeseries);
    renderModelCharts(modelSeries);
    renderModels(models);
    renderHealth(health);

    $("status-pill").textContent = "연결됨";
    $("status-pill").className = "pill ok";
    $("key-source-pill").classList.remove("hidden");
  } catch (err) {
    showMessage(err.message, true);
    $("status-pill").textContent = "오류";
    $("status-pill").className = "pill bad";
    if (err.auth) {
      $("content").classList.add("hidden");
      $("key-source-pill").classList.add("hidden");
    }
  }
}

function rerenderCosts() {
  if (!lastData.summary) return;
  renderSummary(lastData.summary);
  renderTimeseries(lastData.timeseries);
  renderModelCharts(lastData.modelSeries);
  renderModels(lastData.models);
}

// ---- events ----

$("refresh-btn").addEventListener("click", loadAll);
$("range-select").addEventListener("change", loadAll);
$("cur-usd").addEventListener("click", () => setCurrency("USD"));
$("cur-krw").addEventListener("click", () => setCurrency("KRW"));

function setCurrency(next) {
  currency = next;
  $("cur-usd").className = next === "USD" ? "toggle-on" : "";
  $("cur-krw").className = next === "KRW" ? "toggle-on" : "";
  $("cur-usd").style.borderRadius = "10px 0 0 10px";
  $("cur-krw").style.borderRadius = "0 10px 10px 0";
  if (next === "KRW" && (!exchangeRate || !exchangeRate.rate)) {
    showMessage("환율이 설정되지 않았습니다. [환율 설정] 버튼에서 1 USD당 KRW 환율을 등록하세요.", true);
  } else {
    showMessage("");
  }
  rerenderCosts();
}

// pricing dialog
$("pricing-btn").addEventListener("click", async () => {
  const revision = authRevision;
  try {
    const data = await api("/pricing");
    if (revision !== authRevision) return;
    $("p-list").innerHTML = (data.rules || []).map(r =>
      escapeHTML(r.model) + " — in $" + r.inputPricePerMillion + "/M, out $" + r.outputPricePerMillion + "/M (v" + r.version + ")"
    ).join("<br>") || "등록된 가격 규칙이 없습니다.";
  } catch (err) {
    if (err.auth || revision !== authRevision) return;
    $("p-list").textContent = err.message;
  }
  $("pricing-dialog").showModal();
});
$("p-cancel").addEventListener("click", () => $("pricing-dialog").close());
$("p-save").addEventListener("click", async () => {
  try {
    await api("/pricing", { method: "PUT", body: JSON.stringify({
      model: $("p-model").value.trim(),
      inputPricePerMillion: parseFloat($("p-input").value),
      outputPricePerMillion: parseFloat($("p-output").value),
      recalculate: $("p-recalc").checked,
    })});
    $("pricing-dialog").close();
    loadAll();
  } catch (err) { $("p-list").textContent = err.message; }
});

// rate dialog
$("rate-btn").addEventListener("click", async () => {
  const revision = authRevision;
  try {
    const rate = await api("/exchange-rate");
    if (revision !== authRevision) return;
    if (rate && rate.rate) {
      $("r-rate").value = rate.rate;
      $("r-source").value = rate.sourceName || "";
      $("r-info").textContent = "적용 기준: " + (rate.effectiveAt || "-") + " / 수정: " + (rate.updatedAt || "-");
    } else {
      $("r-info").textContent = "환율 미설정";
    }
  } catch (err) {
    if (err.auth || revision !== authRevision) return;
    $("r-info").textContent = err.message;
  }
  $("rate-dialog").showModal();
});
$("r-cancel").addEventListener("click", () => $("rate-dialog").close());
$("r-save").addEventListener("click", async () => {
  try {
    await api("/exchange-rate", { method: "PUT", body: JSON.stringify({
      rate: parseFloat($("r-rate").value),
      sourceName: $("r-source").value.trim(),
    })});
    $("rate-dialog").close();
    loadAll();
  } catch (err) { $("r-info").textContent = err.message; }
});

$("cleanup-btn").addEventListener("click", async () => {
  if (!confirm("보존 기간을 초과한 데이터를 정리합니다. 계속할까요?\n보존 기간을 줄이면 다음 정리 작업에서 오래된 데이터가 삭제될 수 있습니다.")) return;
  try {
    const result = await api("/cleanup", { method: "POST" });
    showMessage("정리 완료: 이벤트 " + result.deletedEvents + "건 삭제, 집계 " + result.aggregatedDays + "건 반영");
    loadAll();
  } catch (err) { showMessage(err.message, true); }
});

// No credential form or separate storage: try the existing host login once.
loadAll();
window.addEventListener("resize", () => rerenderCosts());
</script>
</main>
</body>
</html>`
}
