package main

// usagePageHTML renders the "Usage & Cost" resource page. The page is served
// from the CPA backend origin inside the Management Center iframe, so it asks
// for the CPA management key and calls the authenticated Management API with
// Authorization: Bearer <key>. The key is kept in sessionStorage only.
func usagePageHTML() string {
	return `<!doctype html>
<html lang="ko">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Usage &amp; Cost</title>
<style>
:root {
  color-scheme: light dark;
  font-family: Inter, ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif;
  --bg: Canvas; --fg: CanvasText;
  --muted: color-mix(in srgb, CanvasText 55%, Canvas);
  --border: color-mix(in srgb, CanvasText 16%, Canvas);
  --card: color-mix(in srgb, CanvasText 4%, Canvas);
  --accent: #4f8cff;
  --warn: #d97706;
  --err: #dc2626;
}
* { box-sizing: border-box; }
body { margin: 0; background: var(--bg); color: var(--fg); }
main { max-width: 1200px; margin: 0 auto; padding: 20px; }
h1 { font-size: 20px; margin: 0 0 4px; }
h2 { font-size: 15px; margin: 24px 0 8px; }
.sub { color: var(--muted); font-size: 12px; margin-bottom: 16px; }
.row { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
input, select, button {
  font: inherit; color: inherit; background: var(--card);
  border: 1px solid var(--border); border-radius: 8px; padding: 7px 10px;
}
button { cursor: pointer; }
button.primary { background: var(--accent); color: #fff; border-color: var(--accent); }
button.toggle-on { background: var(--accent); color: #fff; border-color: var(--accent); }
.cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 10px; }
.card { background: var(--card); border: 1px solid var(--border); border-radius: 10px; padding: 12px; }
.card .label { font-size: 11px; color: var(--muted); }
.card .value { font-size: 18px; font-weight: 600; margin-top: 4px; word-break: break-all; }
.card .note { font-size: 11px; color: var(--warn); margin-top: 2px; }
table { width: 100%; border-collapse: collapse; font-size: 13px; }
th, td { text-align: right; padding: 6px 8px; border-bottom: 1px solid var(--border); white-space: nowrap; }
th:first-child, td:first-child { text-align: left; }
th { color: var(--muted); font-weight: 500; font-size: 11px; }
.notice { background: var(--card); border: 1px solid var(--border); border-left: 3px solid var(--warn);
  border-radius: 8px; padding: 10px 12px; font-size: 12px; margin: 8px 0; }
.error { border-left-color: var(--err); color: var(--err); }
.chart-box { background: var(--card); border: 1px solid var(--border); border-radius: 10px; padding: 12px; }
.charts { display: grid; grid-template-columns: repeat(auto-fill, minmax(340px, 1fr)); gap: 10px; }
canvas { width: 100%; height: 160px; display: block; }
.chart-title { font-size: 12px; color: var(--muted); margin-bottom: 6px; }
.hidden { display: none !important; }
.pill { display: inline-block; font-size: 11px; border: 1px solid var(--border); border-radius: 99px; padding: 1px 8px; color: var(--muted); }
.pill.ok { color: #16a34a; border-color: #16a34a; }
.pill.bad { color: var(--err); border-color: var(--err); }
dialog { background: var(--bg); color: var(--fg); border: 1px solid var(--border); border-radius: 12px; max-width: 460px; width: 92vw; }
dialog::backdrop { background: rgba(0,0,0,.4); }
.field { margin: 10px 0; }
.field label { display: block; font-size: 12px; color: var(--muted); margin-bottom: 4px; }
.field input { width: 100%; }
@media (max-width: 640px) { main { padding: 12px; } canvas { height: 130px; } }
</style>
</head>
<body>
<main>
  <h1>사용량 및 비용 <span style="font-weight:400;font-size:13px;color:var(--muted)">Usage &amp; Cost</span></h1>
  <div class="sub">logs/access.log에서 수집한 토큰 사용량과 예상 비용 통계입니다.</div>

  <section id="auth-section" class="row" style="margin-bottom:14px">
    <input id="mgmt-key" type="password" placeholder="CPA Management Key" style="min-width:240px">
    <button id="connect-btn" class="primary">연결</button>
    <select id="range-select">
      <option value="24h">최근 24시간</option>
      <option value="7d" selected>최근 7일</option>
      <option value="30d">최근 30일</option>
      <option value="all">전체</option>
    </select>
    <span class="row" style="gap:0">
      <button id="cur-usd" class="toggle-on" style="border-radius:8px 0 0 8px">USD</button>
      <button id="cur-krw" style="border-radius:0 8px 8px 0">KRW</button>
    </span>
    <button id="refresh-btn">새로고침</button>
    <button id="pricing-btn">가격 설정</button>
    <button id="rate-btn">환율 설정</button>
    <button id="cleanup-btn">정리 실행</button>
    <span id="status-pill" class="pill">미연결</span>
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
    <div style="overflow-x:auto">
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
    <h2 style="margin-top:0">모델 가격 설정 (USD / 1M tokens)</h2>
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
    <h2 style="margin-top:0">USD/KRW 환율 설정</h2>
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
let lastData = { summary: null, timeseries: null, models: null, health: null };

const $ = (id) => document.getElementById(id);
const msgBox = $("msg");

function mgmtKey() { return sessionStorage.getItem("usage-stats-key") || ""; }

async function api(path, opts = {}) {
  const res = await fetch(API + path, {
    ...opts,
    headers: {
      "Authorization": "Bearer " + mgmtKey(),
      ...(opts.body ? { "Content-Type": "application/json" } : {}),
      ...(opts.headers || {}),
    },
  });
  if (res.status === 401 || res.status === 403) throw new Error("인증 실패: 관리 키를 확인하세요.");
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || ("HTTP " + res.status));
  return data;
}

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

function drawLineChart(canvas, labels, values, formatValue) {
  const ctx = canvas.getContext("2d");
  const dpr = window.devicePixelRatio || 1;
  const w = canvas.clientWidth, h = canvas.clientHeight;
  canvas.width = w * dpr; canvas.height = h * dpr;
  ctx.scale(dpr, dpr);
  ctx.clearRect(0, 0, w, h);
  const fg = getComputedStyle(document.body).color;
  if (!values.length) {
    ctx.fillStyle = fg; ctx.globalAlpha = .5; ctx.font = "12px sans-serif";
    ctx.fillText("데이터 없음", 10, h / 2); ctx.globalAlpha = 1;
    return;
  }
  const pad = { l: 8, r: 8, t: 8, b: 18 };
  const max = Math.max(...values, 1);
  const stepX = (w - pad.l - pad.r) / Math.max(values.length - 1, 1);
  ctx.strokeStyle = "#4f8cff"; ctx.lineWidth = 1.5; ctx.beginPath();
  values.forEach((v, i) => {
    const x = pad.l + i * stepX;
    const y = h - pad.b - (v / max) * (h - pad.t - pad.b);
    i === 0 ? ctx.moveTo(x, y) : ctx.lineTo(x, y);
  });
  ctx.stroke();
  ctx.fillStyle = "#4f8cff22";
  ctx.lineTo(pad.l + (values.length - 1) * stepX, h - pad.b);
  ctx.lineTo(pad.l, h - pad.b); ctx.closePath(); ctx.fill();
  ctx.fillStyle = fg; ctx.globalAlpha = .6; ctx.font = "10px sans-serif";
  ctx.fillText(labels[0] || "", pad.l, h - 5);
  const lastLabel = labels[labels.length - 1] || "";
  ctx.fillText(lastLabel, w - pad.r - ctx.measureText(lastLabel).width, h - 5);
  ctx.fillText(formatValue(max), pad.l, 12);
  ctx.globalAlpha = 1;
}

function drawBarChart(canvas, labels, values, formatValue) {
  const ctx = canvas.getContext("2d");
  const dpr = window.devicePixelRatio || 1;
  const w = canvas.clientWidth, h = canvas.clientHeight;
  canvas.width = w * dpr; canvas.height = h * dpr;
  ctx.scale(dpr, dpr);
  ctx.clearRect(0, 0, w, h);
  const fg = getComputedStyle(document.body).color;
  if (!values.length) {
    ctx.fillStyle = fg; ctx.globalAlpha = .5; ctx.font = "12px sans-serif";
    ctx.fillText("데이터 없음", 10, h / 2); ctx.globalAlpha = 1;
    return;
  }
  const top = labels.slice(0, 8);
  const vals = values.slice(0, 8);
  const max = Math.max(...vals, 1);
  const rowH = (h - 8) / top.length;
  top.forEach((label, i) => {
    const y = 4 + i * rowH;
    const barW = (vals[i] / max) * (w - 140);
    ctx.fillStyle = "#4f8cff";
    ctx.fillRect(120, y + 2, Math.max(barW, 1), rowH - 6);
    ctx.fillStyle = fg; ctx.font = "10px sans-serif"; ctx.globalAlpha = .8;
    ctx.fillText(label.length > 16 ? label.slice(0, 15) + "…" : label, 4, y + rowH / 2 + 3);
    ctx.fillText(formatValue(vals[i]), 124 + Math.max(barW, 1), y + rowH / 2 + 3);
    ctx.globalAlpha = 1;
  });
}

function renderTimeseries(ts) {
  const labels = ts.points.map(p => p.bucket.slice(5));
  drawLineChart($("c-input"), labels, ts.points.map(p => p.inputTokens), formatInt);
  drawLineChart($("c-output"), labels, ts.points.map(p => p.outputTokens), formatInt);
  drawLineChart($("c-total"), labels, ts.points.map(p => p.totalTokens), formatInt);
  drawLineChart($("c-cost"), labels, ts.points.map(p => p.estimatedCostUsd), v => formatCost(v));
}

function renderModels(data) {
  const models = data.models || [];
  drawBarChart($("c-model-tokens"), models.map(m => m.model), models.map(m => m.reportedTotalTokens || m.calculatedTotalTokens), formatInt);
  drawBarChart($("c-model-cost"), models.map(m => m.model), models.map(m => m.estimatedCostUsd), v => formatCost(v));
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
    const [summary, timeseries, models, health, rate] = await Promise.all([
      api("/summary" + range),
      api("/timeseries" + tsQuery),
      api("/models" + range),
      api("/health"),
      api("/exchange-rate"),
    ]);
    exchangeRate = rate && rate.rate ? rate : null;
    lastData = { summary, timeseries, models, health };
    renderSummary(summary);
    renderTimeseries(timeseries);
    renderModels(models);
    renderHealth(health);
    $("content").classList.remove("hidden");
    $("status-pill").textContent = "연결됨";
    $("status-pill").className = "pill ok";
  } catch (err) {
    showMessage(err.message, true);
    $("status-pill").textContent = "오류";
    $("status-pill").className = "pill bad";
  }
}

function rerenderCosts() {
  if (!lastData.summary) return;
  renderSummary(lastData.summary);
  renderTimeseries(lastData.timeseries);
  renderModels(lastData.models);
}

// ---- events ----
$("connect-btn").addEventListener("click", () => {
  const key = $("mgmt-key").value.trim();
  if (!key) { showMessage("관리 키를 입력하세요.", true); return; }
  sessionStorage.setItem("usage-stats-key", key);
  loadAll();
});
$("refresh-btn").addEventListener("click", loadAll);
$("range-select").addEventListener("change", loadAll);
$("cur-usd").addEventListener("click", () => setCurrency("USD"));
$("cur-krw").addEventListener("click", () => setCurrency("KRW"));

function setCurrency(next) {
  currency = next;
  $("cur-usd").className = next === "USD" ? "toggle-on" : "";
  $("cur-krw").className = next === "KRW" ? "toggle-on" : "";
  $("cur-usd").style.borderRadius = "8px 0 0 8px";
  $("cur-krw").style.borderRadius = "0 8px 8px 0";
  if (next === "KRW" && (!exchangeRate || !exchangeRate.rate)) {
    showMessage("환율이 설정되지 않았습니다. [환율 설정] 버튼에서 1 USD당 KRW 환율을 등록하세요.", true);
  } else {
    showMessage("");
  }
  rerenderCosts();
}

// pricing dialog
$("pricing-btn").addEventListener("click", async () => {
  try {
    const data = await api("/pricing");
    $("p-list").innerHTML = (data.rules || []).map(r =>
      escapeHTML(r.model) + " — in $" + r.inputPricePerMillion + "/M, out $" + r.outputPricePerMillion + "/M (v" + r.version + ")"
    ).join("<br>") || "등록된 가격 규칙이 없습니다.";
  } catch (err) { $("p-list").textContent = err.message; }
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
  try {
    const rate = await api("/exchange-rate");
    if (rate && rate.rate) {
      $("r-rate").value = rate.rate;
      $("r-source").value = rate.sourceName || "";
      $("r-info").textContent = "적용 기준: " + (rate.effectiveAt || "-") + " / 수정: " + (rate.updatedAt || "-");
    } else {
      $("r-info").textContent = "환율 미설정";
    }
  } catch (err) { $("r-info").textContent = err.message; }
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
  if (!confirm("보존 기간(" + "365일 기본" + ")을 초과한 데이터를 정리합니다. 계속할까요?\n보존 기간을 줄이면 다음 정리 작업에서 오래된 데이터가 삭제될 수 있습니다.")) return;
  try {
    const result = await api("/cleanup", { method: "POST" });
    showMessage("정리 완료: 이벤트 " + result.deletedEvents + "건 삭제, 집계 " + result.aggregatedDays + "건 반영");
    loadAll();
  } catch (err) { showMessage(err.message, true); }
});

// auto-connect when a key is already stored
if (mgmtKey()) { $("mgmt-key").value = "********"; loadAll(); }
window.addEventListener("resize", () => rerenderCosts());
</script>
</main>
</body>
</html>`
}
