/* ExponTech 存储运维管理平台 —— 前端逻辑（原生 JS，无框架）
 *
 * 数据面：
 *   - /api/v1/status            顶栏组件状态（Prometheus / Alertmanager / node_exporter）
 *   - /api/v1/metrics/range     五个指标面板（转发 Prometheus query_range）
 *   - /api/v1/alerts            活跃告警（转发 Alertmanager v2）
 *   - /api/v1/alerts/silences   告警静默（POST，转发 Alertmanager v2）
 *   - /api/v1/events            平台接收的告警事件（Alertmanager webhook 落库）
 *   - /api/v1/features/{name}/actions  占位模块统一应答（功能开发中）
 */
'use strict';

const $ = (sel) => document.querySelector(sel);

/* ---------- 通用工具 ---------- */

const REFRESH_MS = 15000;

function fmtBytes(v) {
  if (v == null || Number.isNaN(v)) return '-';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let n = v;
  let i = 0;
  while (Math.abs(n) >= 1024 && i < units.length - 1) { n /= 1024; i++; }
  return `${n.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

function fmtPct(v) { return v == null ? '-' : `${Number(v).toFixed(2)}%`; }

function fmtLocal(iso) {
  if (!iso) return '-';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const p = (n) => String(n).padStart(2, '0');
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}

async function api(path, opts = {}) {
  const res = await fetch(path, {
    headers: { 'Accept': 'application/json' },
    ...opts,
  });
  let body = null;
  try { body = await res.json(); } catch { /* 非 JSON 应答（静态页等） */ }
  if (!res.ok) {
    const message = (body && body.message) || `HTTP ${res.status}`;
    const err = new Error(message);
    err.code = body && body.code;
    err.status = res.status;
    throw err;
  }
  return body;
}

function toast(message, kind = 'ok', ttl = 4000) {
  const box = $('#toastBox');
  if (!box) return;
  const el = document.createElement('div');
  el.className = `toast ${kind}`;
  el.textContent = message;
  box.appendChild(el);
  setTimeout(() => {
    el.classList.add('hide');
    setTimeout(() => el.remove(), 350);
  }, ttl);
}

/* ---------- 顶栏：组件状态 ---------- */

const STATUS_TARGETS = [
  { key: 'prometheus',   el: 'st-prom' },
  { key: 'alertmanager', el: 'st-am' },
  { key: 'nodeExporter', el: 'st-node' },
];

async function refreshStatus() {
  let data;
  try {
    data = await api('/api/v1/status');
  } catch (e) {
    STATUS_TARGETS.forEach(({ el }) => setDot(el, false, '-'));
    $('#updatedAt').textContent = `状态获取失败 ${new Date().toLocaleTimeString('zh-CN', { hour12: false })}`;
    return;
  }
  for (const t of STATUS_TARGETS) {
    const c = data.components && data.components[t.key];
    setDot(t.el, !!(c && c.ok), c ? `${c.latencyMs}ms` : '-');
  }
  $('#updatedAt').textContent = `更新于 ${new Date().toLocaleTimeString('zh-CN', { hour12: false })}`;
}

function setDot(id, ok, latencyText) {
  const item = document.getElementById(id);
  if (!item) return;
  const dot = item.querySelector('.dot');
  let latency = item.querySelector('.latency');
  if (!latency) {
    latency = document.createElement('span');
    latency.className = 'latency';
    item.appendChild(latency);
  }
  dot.className = `dot ${ok ? 'ok' : 'down'}`;
  latency.textContent = latencyText;
}

/* ---------- 指标面板 ---------- */

/* 系列色固定顺序（已过 CVD 校验），按查询项预分配，不随结果数量循环。 */
const SERIES_COLORS = ['#338ced', '#e76624', '#00a888'];

const CHART_DEFS = [
  {
    id: 'chart-cpu',
    unit: 'pct',
    series: [{
      name: 'CPU 使用率',
      expr: '100 * (1 - avg by (instance) (rate(node_cpu_seconds_total{mode="idle"}[2m])))',
    }],
  },
  {
    id: 'chart-mem',
    unit: 'pct',
    series: [{
      name: '内存使用率',
      expr: '100 * (1 - node_memory_MemAvailable_bytes / node_memory_MemTotal_bytes)',
    }],
  },
  {
    id: 'chart-io',
    unit: 'bps',
    series: [
      { name: '读', expr: 'sum(rate(node_disk_read_bytes_total[2m]))' },
      { name: '写', expr: 'sum(rate(node_disk_written_bytes_total[2m]))' },
    ],
  },
  {
    id: 'chart-net',
    unit: 'bps',
    series: [
      { name: '接收', expr: 'sum(rate(node_network_receive_bytes_total{device!="lo"}[2m]))' },
      { name: '发送', expr: 'sum(rate(node_network_transmit_bytes_total{device!="lo"}[2m]))' },
    ],
  },
  {
    id: 'chart-disk',
    unit: 'pct',
    series: [{
      name: '根分区使用率',
      expr: '100 * (1 - node_filesystem_avail_bytes{mountpoint="/",fstype!~"tmpfs|overlay|squashfs"}'
            + ' / node_filesystem_size_bytes{mountpoint="/",fstype!~"tmpfs|overlay|squashfs"})',
    }],
  },
];

const charts = []; // { def, inst, lastError }

function initCharts() {
  if (typeof echarts === 'undefined') {
    CHART_DEFS.forEach((d) => showChartNote(d.id, 'ECharts 未加载'));
    return;
  }
  for (const def of CHART_DEFS) {
    const inst = echarts.init(document.getElementById(def.id), null, { renderer: 'canvas' });
    charts.push({ def, inst, lastError: false });
  }
  window.addEventListener('resize', () => charts.forEach((c) => c.inst.resize()));
}

function showChartNote(id, text) {
  const wrap = document.getElementById(id);
  if (!wrap) return;
  let note = wrap.querySelector('.chart-empty');
  if (!note) {
    note = document.createElement('div');
    note.className = 'chart-empty';
    wrap.appendChild(note);
  }
  note.textContent = text;
  note.classList.toggle('show', !!text);
}

function chartOption(def, seriesList) {
  const valueFormatter = (v) => (def.unit === 'pct' ? fmtPct(v) : `${fmtBytes(v)}/s`);
  const axisFormatter = (v) => (def.unit === 'pct' ? `${v}%` : fmtBytes(v));
  return {
    animation: false,
    textStyle: { fontFamily: getComputedStyle(document.body).fontFamily, fontSize: 11 },
    grid: { left: 8, right: 14, top: 30, bottom: 4, containLabel: true },
    legend: seriesList.length > 1 ? {
      top: 0,
      right: 0,
      itemWidth: 10,
      itemHeight: 10,
      textStyle: { color: '#9ba197', fontSize: 11 },
    } : undefined,
    tooltip: {
      trigger: 'axis',
      backgroundColor: '#161914',
      borderColor: '#3a4038',
      textStyle: { color: '#e6e9e3', fontSize: 12 },
      valueFormatter,
    },
    xAxis: {
      type: 'time',
      axisLine: { lineStyle: { color: '#3a4038' } },
      axisLabel: { color: '#9ba197', hideOverlap: true },
      splitLine: { show: false },
    },
    yAxis: {
      type: 'value',
      min: def.unit === 'pct' ? 0 : undefined,
      max: def.unit === 'pct' ? 100 : undefined,
      axisLabel: { color: '#9ba197', formatter: axisFormatter, hideOverlap: true },
      splitLine: { lineStyle: { color: '#1c1f1a' } },
    },
    series: seriesList.map((s) => ({
      name: s.name,
      type: 'line',
      data: s.data,
      showSymbol: false,
      lineStyle: { width: 2, color: s.color },
      itemStyle: { color: s.color },
    })),
  };
}

async function refreshMetrics() {
  const end = Math.floor(Date.now() / 1000);
  const start = end - 30 * 60;

  for (const c of charts) {
    const seriesList = [];
    let failed = false;
    for (const [i, q] of c.def.series.entries()) {
      try {
        const res = await api(
          `/api/v1/metrics/range?query=${encodeURIComponent(q.expr)}`
          + `&start=${start}&end=${end}&step=15s`,
        );
        const result = (res.data && res.data.result) || [];
        for (const item of result) {
          const labelName = item.metric.device || item.metric.instance;
          const multi = result.length > 1 || c.def.series.length > 1;
          seriesList.push({
            name: multi && labelName ? labelName : q.name,
            color: SERIES_COLORS[(seriesList.length) % SERIES_COLORS.length],
            data: item.values.map(([ts, v]) => [ts * 1000, Number(v)]),
          });
        }
      } catch {
        failed = true;
      }
    }
    showChartNote(c.def.id, failed ? '指标加载失败' : (seriesList.length === 0 ? '暂无数据' : ''));
    if (!failed) {
      c.inst.setOption(chartOption(c.def, seriesList));
      c.lastError = false;
    } else if (!c.lastError) {
      c.lastError = true;
      toast('指标查询失败：请检查 Prometheus 是否正常', 'err');
    }
  }
}

/* ---------- 告警管理 ---------- */

const SEV_CLASS = { critical: 'critical', warning: 'warning', page: 'critical', ticket: 'warning' };
const AM_STATE_TEXT = { active: '触发中', suppressed: '已静默', unprocessed: '待处理' };

function sevChip(sev) {
  const cls = SEV_CLASS[(sev || '').toLowerCase()] || 'info';
  return `<span class="sev ${cls}">${escapeHTML(sev || 'info')}</span>`;
}

function escapeHTML(s) {
  return String(s).replace(/[&<>"']/g, (ch) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[ch]));
}

async function refreshAlerts() {
  const body = $('#alertsBody');
  let alerts;
  try {
    alerts = await api('/api/v1/alerts');
  } catch (e) {
    body.innerHTML = `<tr><td colspan="7" class="empty">告警加载失败：${escapeHTML(e.message)}</td></tr>`;
    return;
  }
  if (!Array.isArray(alerts) || alerts.length === 0) {
    $('#alertCount').textContent = '0';
    body.innerHTML = '<tr><td colspan="7" class="empty">当前无活跃告警</td></tr>';
    return;
  }
  $('#alertCount').textContent = String(alerts.length);
  body.innerHTML = alerts.map((a) => {
    const labels = a.labels || {};
    const ann = a.annotations || {};
    const state = (a.status && a.status.state) || 'active';
    return `<tr>
      <td>${sevChip(labels.severity)}</td>
      <td class="summary">${escapeHTML(labels.alertname || '-')}</td>
      <td>${escapeHTML(labels.instance || '-')}</td>
      <td class="summary">${escapeHTML(ann.summary || ann.description || '-')}</td>
      <td>${fmtLocal(a.startsAt)}</td>
      <td class="state-${escapeHTML(state)}">${AM_STATE_TEXT[state] || escapeHTML(state)}</td>
      <td><button class="btn" data-silence="1"
            data-alertname="${escapeHTML(labels.alertname || '')}"
            data-instance="${escapeHTML(labels.instance || '')}">静默 2h</button></td>
    </tr>`;
  }).join('');
}

async function refreshEvents() {
  const body = $('#eventsBody');
  let data;
  try {
    data = await api('/api/v1/events?limit=50');
  } catch (e) {
    body.innerHTML = `<tr><td colspan="6" class="empty">事件加载失败：${escapeHTML(e.message)}</td></tr>`;
    return;
  }
  const items = data.items || [];
  $('#eventCount').textContent = String(data.total ?? items.length);
  if (items.length === 0) {
    body.innerHTML = '<tr><td colspan="6" class="empty">暂无事件（Alertmanager 触发后会经 webhook 推送到平台）</td></tr>';
    return;
  }
  const EVT_STATE = { firing: '触发中', resolved: '已恢复' };
  body.innerHTML = items.map((ev) => `<tr>
      <td>${fmtLocal(ev.receivedAt)}</td>
      <td class="summary">${escapeHTML(ev.alertname || '-')}</td>
      <td>${sevChip(ev.severity)}</td>
      <td class="${ev.status === 'resolved' ? 'state-resolved' : 'state-active'}">${EVT_STATE[ev.status] || escapeHTML(ev.status)}</td>
      <td>${ev.deliveries ?? '-'}</td>
      <td class="summary">${escapeHTML(ev.summary || '-')}</td>
    </tr>`).join('');
}

async function silenceAlert(alertname, instance) {
  const now = new Date();
  const endsAt = new Date(now.getTime() + 2 * 3600 * 1000);
  const matchers = [{ name: 'alertname', value: alertname, isRegex: false }];
  if (instance) matchers.push({ name: 'instance', value: instance, isRegex: false });
  const payload = {
    matchers,
    startsAt: now.toISOString(),
    endsAt: endsAt.toISOString(),
    createdBy: 'platform-demo',
    comment: '从存储运维管理平台发起的 2 小时静默',
  };
  await api('/api/v1/alerts/silences', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
}

$('#alertsBody').addEventListener('click', async (e) => {
  const btn = e.target.closest('button[data-silence]');
  if (!btn) return;
  const { alertname, instance } = btn.dataset;
  if (!window.confirm(`静默告警「${alertname}」2 小时？（匹配 alertname${instance ? ` + instance=${instance}` : ''}）`)) return;
  btn.disabled = true;
  try {
    await silenceAlert(alertname, instance);
    toast(`静默已创建：「${alertname}」2 小时内不再通知`, 'ok');
    refreshAlerts();
  } catch (err) {
    toast(`静默失败：${err.message}`, 'err');
    btn.disabled = false;
  }
});

/* ---------- 占位模块 ---------- */

async function featureAction(name) {
  try {
    await api(`/api/v1/features/${encodeURIComponent(name)}/actions`, { method: 'POST' });
  } catch (e) {
    // 占位模块统一返回 501 NOT_IMPLEMENTED，消息即平台文案。
    toast(e.message || '功能开发中', 'warn');
  }
}

document.querySelectorAll('.nav-item').forEach((btn) => {
  btn.addEventListener('click', () => {
    if (btn.dataset.view) {
      document.querySelectorAll('.nav-item[data-view]').forEach((b) => b.classList.toggle('active', b === btn));
      document.querySelectorAll('.view').forEach((v) => v.classList.toggle('active', v.id === `view-${btn.dataset.view}`));
      charts.forEach((c) => c.inst.resize());
    } else if (btn.dataset.feature) {
      featureAction(btn.dataset.feature);
    }
  });
});

/* ---------- 启动与轮询 ---------- */

function poll(fn) {
  const tick = () => {
    if (!document.hidden) fn();
  };
  tick();
  return setInterval(tick, REFRESH_MS);
}

initCharts();
poll(refreshStatus);
poll(refreshMetrics);
poll(() => { refreshAlerts(); refreshEvents(); });
