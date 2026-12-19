'use strict';
'require view';
'require rpc';

const callGetServiceState = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'get_service_state'
});
const callSetServiceEnabled = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'set_service_enabled',
	params: ['enabled']
});
const callGetOverview = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'get_overview'
});
const callGetConfig = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'get_config'
});
const callSaveConfig = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'save_config',
	params: ['payload']
});
const callStartTest = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'start_test',
	params: ['payload']
});
const callStopTest = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'stop_test'
});
const callGetLiveStatus = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'get_live_status'
});
const callApplyNode = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'apply_node',
	params: ['group', 'node']
});
const callListRuns = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'list_runs',
	params: ['limit']
});
const callGetRun = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'get_run',
	params: ['run_id']
});
const callDeleteRun = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'delete_run',
	params: ['run_id']
});
const callClearHistory = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'clear_history'
});
const callListPlans = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'list_plans'
});
const callCreatePlan = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'create_plan',
	params: ['payload']
});
const callControlPlan = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'control_plan',
	params: ['plan_id', 'action']
});
const callClearPlans = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'clear_plans'
});
const callGetReport = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'get_report',
	params: ['plan_id', 'days', 'include_markdown']
});
const callGetSwitcherStatus = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'get_switcher_status'
});
const callSaveSwitcherConfig = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'save_switcher_config',
	params: ['payload']
});
const callSwitcherManualAction = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'switcher_manual_action',
	params: ['rule_id', 'target_mode']
});
const callClearSwitcherEvents = rpc.declare({
	object: 'luci.xos_speedtest',
	method: 'clear_switcher_events'
});

function fmtSpeed(bps) {
	if (!bps || bps <= 0) return '-';
	const mb = bps / (1024 * 1024);
	if (mb >= 1) return mb.toFixed(2) + ' MB/s';
	return Math.round(bps / 1024) + ' KB/s';
}

function fmtBytes(b) {
	if (!b || b <= 0) return '0 KB';
	const gb = b / (1024 * 1024 * 1024);
	if (gb >= 1) return gb.toFixed(2) + ' GB';
	const mb = b / (1024 * 1024);
	if (mb >= 1) return mb.toFixed(1) + ' MB';
	return (b / 1024).toFixed(1) + ' KB';
}

function fmtTime(ts) {
	if (!ts) return '-';
	const d = new Date(ts * 1000);
	const pad = n => String(n).padStart(2, '0');
	return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function fmtShortTime(ts) {
	if (!ts) return '-';
	const d = new Date(ts * 1000);
	const pad = n => String(n).padStart(2, '0');
	return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function downloadTextFile(filename, content, mime) {
	const blob = new Blob([content], { type: mime || 'text/plain;charset=utf-8' });
	const url = URL.createObjectURL(blob);
	const a = document.createElement('a');
	a.href = url;
	a.download = filename;
	document.body.appendChild(a);
	a.click();
	setTimeout(() => {
		document.body.removeChild(a);
		URL.revokeObjectURL(url);
	}, 200);
}

function delayClass(ms) {
	if (ms < 0) return 'xst-delay-dead';
	if (ms === 0) return 'xst-muted';
	if (ms <= 120) return 'xst-delay-good';
	if (ms <= 260) return 'xst-delay-mid';
	return 'xst-delay-slow';
}

const UNLOCK_META = {
	OA: {
		name: 'OpenAI / ChatGPT',
		yes: 'OpenAI / ChatGPT 已解锁（API 与对话正常可用）',
		no: 'OpenAI / ChatGPT 未解锁（当前落地地区不支持或被风控拦截）',
		err: 'OpenAI / ChatGPT 检测超时或连接失败'
	},
	GM: {
		name: 'Google Gemini',
		yes: 'Google Gemini 已解锁（可正常访问使用）',
		no: 'Google Gemini 未解锁（当前地区不支持或被拦截）',
		err: 'Google Gemini 检测超时或连接失败'
	},
	CL: {
		name: 'Anthropic Claude',
		yes: 'Anthropic Claude 已解锁（可正常访问使用）',
		no: 'Anthropic Claude 未解锁（当前地区不支持或被拦截）',
		err: 'Anthropic Claude 检测超时或连接失败'
	},
	NF: {
		name: 'Netflix 奈飞',
		yes: 'Netflix 奈飞已完整解锁（可看全部版权非自制剧与自制剧）',
		originals: 'Netflix 奈飞仅解锁自制剧（第三方版权剧集不可看）',
		no: 'Netflix 奈飞未解锁（当前地区不可用或被封锁）',
		err: 'Netflix 奈飞检测超时或连接失败'
	},
	YT: {
		name: 'YouTube',
		yes: 'YouTube 已正常解锁（未送中，支持完整区域服务）',
		no: 'YouTube 受限或已送中（识别为不支持区域）',
		err: 'YouTube 区域检测超时或连接失败'
	}
};

function buildUnlockTooltip(shortLabel, item) {
	const meta = UNLOCK_META[shortLabel] || { name: shortLabel };
	const st = (item && item.status) || '';
	const region = item && item.region ? item.region : '';
	const detail = item && item.detail ? item.detail : '';
	let main = meta[st] || `${meta.name}：${detail || st}`;
	if (shortLabel === 'YT' && st === 'no' && region === 'CN') {
		main = 'YouTube 已送中（被识别为中国大陆地区，Premium 等功能受限）';
	}
	const extra = [];
	if (region) extra.push(`识别地区：${region}`);
	if (detail && !main.includes(detail)) extra.push(`详情：${detail}`);
	return extra.length > 0 ? `${main}\n${extra.join(' · ')}` : main;
}

function renderUnlockBadge(shortLabel, item) {
	if (!item || !item.status) return null;
	const st = item.status;
	let txt = shortLabel;
	if (st === 'yes') txt += item.region ? ` ${item.region}` : ' ✓';
	else if (st === 'originals') txt += ' 自制';
	else if (st === 'no') txt += ' ✕';
	else txt += ' ?';
	const tip = buildUnlockTooltip(shortLabel, item);
	return E('span', {
		class: 'xst-badge ' + st,
		'data-tip': tip,
		tabindex: '0'
	}, txt);
}

function renderSparklineSVG(samples) {
	const w = 220, h = 44;
	const vals = (samples && samples.length > 1) ? samples : [0, 0];
	const max = Math.max(1024 * 1024, ...vals);
	const step = w / Math.max(1, vals.length - 1);
	const pts = vals.map((v, i) => `${(i * step).toFixed(1)},${(h - 4 - (v / max) * (h - 8)).toFixed(1)}`);
	const area = `0,${h} ${pts.join(' ')} ${w},${h}`;
	const ns = 'http://www.w3.org/2000/svg';
	const svg = document.createElementNS(ns, 'svg');
	svg.setAttribute('viewBox', `0 0 ${w} ${h}`);
	svg.setAttribute('height', String(h));
	svg.innerHTML = `<polygon points="${area}" fill="rgba(37,99,235,0.14)"></polygon><polyline points="${pts.join(' ')}" fill="none" stroke="#2563eb" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"></polyline>`;
	return svg;
}

function renderHourlyChartSVG(hourly, peakStart, peakEnd) {
	const w = 720, h = 180, padL = 42, padR = 16, padT = 18, padB = 28;
	const plotW = w - padL - padR;
	const plotH = h - padT - padB;
	const ns = 'http://www.w3.org/2000/svg';
	const svg = document.createElementNS(ns, 'svg');
	svg.setAttribute('viewBox', `0 0 ${w} ${h}`);

	const delays = hourly.map(x => x.avg_delay_ms || 0);
	const maxDelay = Math.max(150, ...delays);
	const xAt = hr => padL + (hr / 23) * plotW;
	const yAt = ms => padT + plotH - (ms / maxDelay) * plotH;

	let inner = '';
	// 晚高峰背景阴影
	const px1 = xAt(Math.max(0, peakStart || 19));
	const px2 = xAt(Math.min(23, (peakEnd || 24) - 1));
	inner += `<rect x="${px1.toFixed(1)}" y="${padT}" width="${Math.max(12, px2 - px1).toFixed(1)}" height="${plotH}" fill="rgba(217,119,6,0.10)" rx="4"></rect>`;
	inner += `<text x="${(px1 + 4).toFixed(1)}" y="${padT + 12}" font-size="10" fill="#d97706">晚高峰</text>`;

	// 网格线
	for (let i = 0; i <= 3; i++) {
		const val = Math.round((maxDelay * i) / 3);
		const y = yAt(val);
		inner += `<line x1="${padL}" y1="${y.toFixed(1)}" x2="${w - padR}" y2="${y.toFixed(1)}" stroke="rgba(148,163,184,0.25)" stroke-dasharray="3,3"></line>`;
		inner += `<text x="${padL - 6}" y="${(y + 4).toFixed(1)}" font-size="10" text-anchor="end" fill="#64748b">${val}ms</text>`;
	}

	// X 轴小时刻度
	for (let hr = 0; hr < 24; hr += 3) {
		const x = xAt(hr);
		inner += `<text x="${x.toFixed(1)}" y="${h - 8}" font-size="10" text-anchor="middle" fill="#64748b">${String(hr).padStart(2, '0')}:00</text>`;
	}

	// 折线与数据点
	const segPts = [];
	hourly.forEach(pt => {
		if (pt.samples > 0 && pt.avg_delay_ms > 0) {
			segPts.push(`${xAt(pt.hour).toFixed(1)},${yAt(pt.avg_delay_ms).toFixed(1)}`);
		}
	});
	if (segPts.length >= 2) {
		inner += `<polyline points="${segPts.join(' ')}" fill="none" stroke="#2563eb" stroke-width="2.2" stroke-linejoin="round" stroke-linecap="round"></polyline>`;
	}
	hourly.forEach(pt => {
		if (pt.samples > 0 && pt.avg_delay_ms > 0) {
			const cx = xAt(pt.hour).toFixed(1);
			const cy = yAt(pt.avg_delay_ms).toFixed(1);
			inner += `<circle cx="${cx}" cy="${cy}" r="3.2" fill="#2563eb"><title>${String(pt.hour).padStart(2, '0')}:00 · 均延迟 ${pt.avg_delay_ms}ms · 可用率 ${pt.availability}% (样本 ${pt.samples})</title></circle>`;
		}
	});
	if (segPts.length === 0) {
		inner += `<text x="${w / 2}" y="${h / 2}" text-anchor="middle" font-size="13" fill="#94a3b8">暂无分时采样数据，请先运行测速或启动周期观测计划</text>`;
	}
	svg.innerHTML = inner;
	return svg;
}

return view.extend({
	load: function() {
		return callGetServiceState().then(svc => {
			if (!svc || !svc.running) {
				return { service: svc || { enabled: false, running: false, pid: 0 } };
			}
			return Promise.all([
				callGetOverview(),
				callGetConfig(),
				callGetLiveStatus(),
				callListPlans(),
				callListRuns(30)
			]).then(([ov, cfg, live, plans, runs]) => ({
				service: svc,
				overview: ov,
				config: cfg && cfg.config ? cfg.config : null,
				live: live && live.snapshot ? live.snapshot : null,
				plans: plans && plans.plans ? plans.plans : [],
				runs: runs && runs.runs ? runs.runs : []
			}));
		}).catch(err => ({
			service: { enabled: false, running: false, pid: 0 },
			loadError: String(err)
		}));
	},

	handleSaveApply: null,
	handleSave: null,
	handleReset: null,

	render: function(initial) {
		// 注入独立样式表
		if (!document.getElementById('xos-speedtest-css')) {
			const link = document.createElement('link');
			link.id = 'xos-speedtest-css';
			link.rel = 'stylesheet';
			link.href = L.resource('view/xos-speedtest/style.css') + '?v=103';
			document.head.appendChild(link);
		}

		const state = {
			tab: 'live',
			service: initial.service || { enabled: false, running: false, pid: 0 },
			togglingService: false,
			overview: initial.overview || null,
			config: initial.config || null,
			live: initial.live || null,
			viewingRun: null,
			plans: initial.plans || [],
			runs: initial.runs || [],
			report: null,
			reportTab: 'overall',
			trendDays: 7,
			trendReport: null,

			// 实时测速表单状态（每项独立开关）
			form: {
				source_mode: 'openclash',
				sample_mode: (initial.config && initial.config.defaults && initial.config.defaults.sample_mode) || 'per_region',
				group: '',
				provider: '',
				keyword: '',
				external_raw: '',
				exclude_info_nodes: true,
				enable_delay: true,
				skip_dead_nodes: true,
				enable_speed: true,
				early_stop_enable: true,
				enable_ip: true,
				enable_openai: true,
				enable_gemini: true,
				enable_claude: true,
				enable_netflix: false,
				enable_youtube: false,
				show_advanced: false,
				speed_url: (initial.config && initial.config.defaults && initial.config.defaults.speed_url) || '',
				speed_duration_sec: (initial.config && initial.config.defaults && initial.config.defaults.speed_duration_sec) || 6,
				speed_max_bytes_mb: (initial.config && initial.config.defaults && initial.config.defaults.speed_max_bytes_mb) || 30,
				early_stop_min_kbps: (initial.config && initial.config.defaults && initial.config.defaults.early_stop_min_kbps) || 512
			},

			// 结果表格过滤与目标策略组
			resultFilter: {
				text: '',
				chip: 'all',
				sortBy: 'speed',
				targetGroup: ''
			},

			// 周期观测计划创建表单（每日三时段打卡 × 多轮汇总）
			planForm: {
				name: '',
				days: 2,
				group: '',
				provider: '',
				sample_mode: 'per_region',
				enable_offpeak: true,
				offpeak_time: '04:00',
				enable_day: true,
				day_time: '14:00',
				enable_peak: true,
				peak_time: '21:30',
				rounds_per_slot: 1,
				enable_continuous_delay: false,
				delay_interval_min: 30,
				enable_bandwidth: true,
				bandwidth_max_nodes: 12,
				bandwidth_duration_sec: 4,
				bandwidth_max_mb: 15,
				enable_unlock: true,
				total_budget_mb: 800,
				run_immediately: true
			},

			// 智能切流状态与编辑器
			switcher: null,
			editingRule: null
		};

		// 默认选第一个可用的 Selector 策略组作为一键切换目标
		if (state.overview && state.overview.openclash && state.overview.openclash.selector_groups && state.overview.openclash.selector_groups.length > 0) {
			state.resultFilter.targetGroup = state.overview.openclash.selector_groups[0].name;
		}

		const root = E('div', { class: 'xst-root' });
		const toastEl = E('div', { class: 'xst-toast' });
		document.body.appendChild(toastEl);
		let toastTimer = null;

		// 全局防裁切瞬时浮窗提示（支持 PC 鼠标悬停 + 手机轻点）
		let tipEl = document.getElementById('xos-speedtest-tooltip');
		if (!tipEl) {
			tipEl = E('div', { id: 'xos-speedtest-tooltip', class: 'xst-tooltip' });
			document.body.appendChild(tipEl);
		}
		let activeTipTarget = null;
		function showTipFor(target) {
			const text = target && target.getAttribute('data-tip');
			if (!text) return;
			activeTipTarget = target;
			tipEl.textContent = text;
			tipEl.className = 'xst-tooltip show';
			const rect = target.getBoundingClientRect();
			const tw = tipEl.offsetWidth || 200;
			const th = tipEl.offsetHeight || 40;
			let left = rect.left + rect.width / 2 - tw / 2;
			left = Math.max(10, Math.min(window.innerWidth - tw - 10, left));
			let top = rect.top - th - 8;
			if (top < 10) top = rect.bottom + 8;
			tipEl.style.left = Math.round(left) + 'px';
			tipEl.style.top = Math.round(top) + 'px';
		}
		function hideTip() {
			activeTipTarget = null;
			tipEl.className = 'xst-tooltip';
		}
		root.addEventListener('mouseover', ev => {
			const t = ev.target && ev.target.closest ? ev.target.closest('[data-tip]') : null;
			if (t) showTipFor(t);
		});
		root.addEventListener('mouseout', ev => {
			const t = ev.target && ev.target.closest ? ev.target.closest('[data-tip]') : null;
			if (t && t === activeTipTarget) hideTip();
		});
		root.addEventListener('click', ev => {
			const t = ev.target && ev.target.closest ? ev.target.closest('[data-tip]') : null;
			if (t) {
				if (activeTipTarget === t) hideTip();
				else showTipFor(t);
			} else if (activeTipTarget) {
				hideTip();
			}
		});
		window.addEventListener('scroll', hideTip, true);

		function toast(msg, type) {
			toastEl.textContent = msg;
			toastEl.className = 'xst-toast show' + (type ? ' ' + type : '');
			if (toastTimer) clearTimeout(toastTimer);
			toastTimer = setTimeout(() => {
				toastEl.className = 'xst-toast';
			}, 3200);
		}

		let pollTimer = null;
		function isEditingInput() {
			const el = document.activeElement;
			return el && root.contains(el) && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT');
		}
		function startPolling() {
			stopPolling();
			pollTimer = setInterval(() => {
				if (!document.body.contains(root) || !state.service.running) {
					stopPolling();
					return;
				}
				callGetLiveStatus().then(res => {
					if (res && res.ok && res.snapshot) {
						const wasRunning = state.live && state.live.running;
						state.live = res.snapshot;
						if (wasRunning && !res.snapshot.running) {
							stopPolling();
							refreshSecondary();
							return;
						}
						if (state.tab === 'live' && !isEditingInput()) renderApp();
					}
				}).catch(() => {});
			}, 750);
		}

		function stopPolling() {
			if (pollTimer) {
				clearInterval(pollTimer);
				pollTimer = null;
			}
		}

		let swPollTimer = null;
		function loadSwitcherStatus(silent) {
			if (!state.service.running) return Promise.resolve();
			return callGetSwitcherStatus().then(res => {
				if (res && res.ok && res.status) {
					state.switcher = res.status;
					if (!silent || (state.tab === 'switcher' && !state.editingRule && !isEditingInput())) {
						renderApp();
					}
				}
			}).catch(() => {});
		}
		function startSwitcherPolling() {
			stopSwitcherPolling();
			swPollTimer = setInterval(() => {
				if (!document.body.contains(root) || !state.service.running || state.tab !== 'switcher') {
					stopSwitcherPolling();
					return;
				}
				loadSwitcherStatus(true);
			}, 2500);
		}
		function stopSwitcherPolling() {
			if (swPollTimer) {
				clearInterval(swPollTimer);
				swPollTimer = null;
			}
		}

		function refreshAll() {
			return callGetServiceState().then(svc => {
				state.service = svc || { enabled: false, running: false, pid: 0 };
				if (!state.service.running) {
					stopPolling();
					renderApp();
					return;
				}
				return Promise.all([
					callGetOverview(),
					callGetConfig(),
					callGetLiveStatus(),
					callListPlans(),
					callListRuns(30)
				]).then(([ov, cfg, live, plans, runs]) => {
					state.overview = ov;
					if (cfg && cfg.config) {
						state.config = cfg.config;
						if (!state.form.speed_url) state.form.speed_url = cfg.config.defaults.speed_url;
						if (!state.form.sample_mode && cfg.config.defaults.sample_mode) state.form.sample_mode = cfg.config.defaults.sample_mode;
					}
					if (live && live.snapshot) state.live = live.snapshot;
					if (plans && plans.plans) state.plans = plans.plans;
					if (runs && runs.runs) state.runs = runs.runs;
					if (!state.resultFilter.targetGroup && ov && ov.openclash && ov.openclash.selector_groups && ov.openclash.selector_groups.length > 0) {
						state.resultFilter.targetGroup = ov.openclash.selector_groups[0].name;
					}
					if (state.live && state.live.running) startPolling();
					renderApp();
				});
			});
		}

		function refreshSecondary() {
			if (!state.service.running) return;
			Promise.all([callGetOverview(), callListPlans(), callListRuns(30)]).then(([ov, plans, runs]) => {
				if (ov && ov.ok) state.overview = ov;
				if (plans && plans.plans) state.plans = plans.plans;
				if (runs && runs.runs) state.runs = runs.runs;
				renderApp();
			}).catch(() => {});
		}

		function toggleMasterService(enable) {
			state.togglingService = true;
			renderApp();
			callSetServiceEnabled(enable).then(res => {
				state.togglingService = false;
				state.service = res || { enabled: enable, running: enable, pid: 0 };
				if (enable && state.service.running) {
					toast('节点测速服务已启动', 'ok');
					refreshAll();
				} else if (!enable) {
					stopPolling();
					toast('节点测速服务已彻底停用（零后台占用）', 'ok');
					renderApp();
				} else {
					toast('启动服务失败，请检查日志', 'err');
					renderApp();
				}
			}).catch(err => {
				state.togglingService = false;
				toast('切换服务状态失败: ' + err, 'err');
				renderApp();
			});
		}

		function makeSwitch(checked, onChange, disabled) {
			const input = E('input', {
				type: 'checkbox',
				checked: checked ? 'checked' : null,
				disabled: disabled ? 'disabled' : null,
				change: ev => onChange(ev.target.checked)
			});
			return E('label', { class: 'xst-switch' }, [
				input,
				E('span', { class: 'xst-switch-track' })
			]);
		}

		function applyNodeToGroup(nodeName, groupOverride) {
			const group = groupOverride || state.resultFilter.targetGroup;
			if (!group) {
				toast('请先选择目标 OpenClash 策略组', 'err');
				return;
			}
			callApplyNode(group, nodeName).then(res => {
				if (res && res.ok) {
					const sel = res.selected || nodeName;
					const msg = sel === nodeName
						? `已将「${group}」切换至：${nodeName}`
						: `已将「${group}」切换至该节点所属地区组：${sel}`;
					toast(msg, 'ok');
					refreshSecondary();
				} else {
					toast((res && res.error) || '切换失败', 'err');
				}
			}).catch(err => toast('切换失败: ' + err, 'err'));
		}

		function confirmClearAllHistory() {
			if (!confirm('确认清空全部历史测速批次、采样记录与报告缓存？\n（配置项与运行中的观测计划本身不会受影响）')) return;
			callClearHistory().then(r => {
				if (r && r.ok) {
					state.runs = [];
					state.viewingRun = null;
					state.trendReport = null;
					state.report = null;
					if (state.live && !state.live.running) {
						state.live = { stage: 'idle', stage_text: '空闲', results: [] };
					}
					toast('已清空全部历史记录与报告缓存', 'ok');
					refreshSecondary();
					if (state.tab === 'history') loadTrend(state.trendDays);
				} else {
					toast((r && r.error) || '清理失败', 'err');
				}
			}).catch(err => toast('清理失败: ' + err, 'err'));
		}

		// --- 头部总状态与总开关 ---
		function renderHeader() {
			const oc = state.overview && state.overview.openclash;
			const sched = state.overview && state.overview.schedules_summary;
			const activeSchedCount = sched ? [sched.delay, sched.bandwidth, sched.unlock].filter(Boolean).length : 0;
			const runningPlan = (state.plans || []).find(p => p.status === 'running');

			const badges = [];
			if (state.service.running) {
				badges.push(E('span', { class: 'xst-pill ok' }, [E('span', { class: 'xst-dot' }), `服务运行中 (PID ${state.service.pid})`]));
				if (oc && oc.running) {
					badges.push(E('span', { class: 'xst-pill info' }, `OpenClash 在线 · ${oc.total_nodes} 节点`));
				} else {
					badges.push(E('span', { class: 'xst-pill err' }, 'OpenClash 未连接'));
				}
				if (runningPlan) {
					badges.push(E('span', { class: 'xst-pill warn' }, `观测中：${runningPlan.name} (${runningPlan.rounds_delay} 轮)`));
				}
				const swSum = state.overview && state.overview.switcher_summary;
				if (swSum && swSum.enabled) {
					badges.push(E('span', { class: swSum.dry_run ? 'xst-pill warn' : 'xst-pill ok' }, swSum.dry_run ? '智能切流：演练观测中' : '智能切流：自动接管中'));
				}
				badges.push(E('span', { class: 'xst-pill' }, activeSchedCount > 0 ? `已开启 ${activeSchedCount} 项定时任务` : '定时任务：全部关闭'));
			} else {
				badges.push(E('span', { class: 'xst-pill' }, [E('span', { class: 'xst-dot' }), '服务已关闭（0 内存 / 0 后台请求）']));
			}

			return E('div', { class: 'xst-card xst-header' }, [
				E('div', { class: 'xst-title-wrap' }, [
					E('h2', { class: 'xst-title' }, '⚡ OpenClash 节点测速与质量观测'),
					E('div', { class: 'xst-meta-row' }, badges)
				]),
				E('div', { class: 'xst-master-box' }, [
					E('div', { class: 'xst-master-label' }, [
						E('strong', {}, '服务总开关'),
						E('span', {}, state.togglingService ? '正在切换...' : (state.service.running ? '关闭即彻底停机归零' : '点击立即拉起服务'))
					]),
					makeSwitch(state.service.running, toggleMasterService, state.togglingService)
				])
			]);
		}

		// --- Tab 1: 实时测速 ---
		function renderLiveTab() {
			const oc = (state.overview && state.overview.openclash) || { groups: [], selector_groups: [], providers: [] };
			const snap = state.viewingRun || state.live || { stage: 'idle', results: [] };
			const isRunning = !!(state.live && state.live.running);

			const toggleTile = (label, key, sub) => E('div', {
				class: 'xst-toggle-tile' + (state.form[key] ? ' on' : '')
			}, [
				E('div', {}, [
					E('div', { style: 'font-weight:600' }, label),
					sub ? E('div', { class: 'xst-muted', style: 'font-size:11px' }, sub) : ''
				]),
				makeSwitch(state.form[key], v => { state.form[key] = v; renderApp(); }, isRunning)
			]);

			const applyPreset = (name) => {
				if (isRunning) return;
				if (name === 'delay') {
					Object.assign(state.form, { enable_delay: true, enable_speed: false, enable_ip: false, enable_openai: false, enable_gemini: false, enable_claude: false, enable_netflix: false, enable_youtube: false });
				} else if (name === 'ai') {
					Object.assign(state.form, { enable_delay: true, skip_dead_nodes: true, enable_speed: false, enable_ip: true, enable_openai: true, enable_gemini: true, enable_claude: true, enable_netflix: false, enable_youtube: false });
				} else if (name === 'unlock') {
					Object.assign(state.form, { enable_delay: true, skip_dead_nodes: true, enable_speed: false, enable_ip: true, enable_openai: true, enable_gemini: true, enable_claude: true, enable_netflix: true, enable_youtube: true });
				} else if (name === 'full') {
					Object.assign(state.form, { enable_delay: true, skip_dead_nodes: true, enable_speed: true, early_stop_enable: true, enable_ip: true, enable_openai: true, enable_gemini: true, enable_claude: true, enable_netflix: true, enable_youtube: true });
				}
				renderApp();
			};

			// 选测来源区域
			const sourceControls = state.form.source_mode === 'openclash'
				? E('div', { class: 'xst-grid', style: 'margin-top:10px' }, [
					E('div', { class: 'xst-field' }, [
						E('label', {}, 'OpenClash 策略组范围'),
						E('select', {
							class: 'xst-select',
							disabled: isRunning ? 'disabled' : null,
							change: ev => { state.form.group = ev.target.value; }
						}, [
							E('option', { value: '', selected: state.form.group === '' ? 'selected' : null }, `全部节点 (${oc.total_nodes || 0})`),
							...(oc.groups || []).map(g => E('option', {
								value: g.name,
								selected: state.form.group === g.name ? 'selected' : null
							}, `${g.name} (${g.node_count})`))
						])
					]),
					E('div', { class: 'xst-field' }, [
						E('label', {}, '按服务商筛选'),
						E('select', {
							class: 'xst-select',
							disabled: isRunning ? 'disabled' : null,
							change: ev => { state.form.provider = ev.target.value; }
						}, [
							E('option', { value: '', selected: state.form.provider === '' ? 'selected' : null }, '全部服务商'),
							...(oc.providers || []).map(p => E('option', {
								value: p,
								selected: state.form.provider === p ? 'selected' : null
							}, p))
						])
					]),
					E('div', { class: 'xst-field' }, [
						E('label', {}, '节点关键词筛选（可选）'),
						E('input', {
							class: 'xst-input',
							placeholder: '如 JP、US、HK、倍率...',
							value: state.form.keyword,
							disabled: isRunning ? 'disabled' : null,
							input: ev => { state.form.keyword = ev.target.value; }
						})
					]),
					E('div', { class: 'xst-field', style: 'justify-content:flex-end' }, [
						E('div', { class: 'xst-toggle-tile', style: 'height:36px;box-sizing:border-box' }, [
							E('span', {}, '排除流量/到期提示节点'),
							makeSwitch(state.form.exclude_info_nodes, v => { state.form.exclude_info_nodes = v; }, isRunning)
						])
					])
				])
				: E('div', { class: 'xst-field', style: 'margin-top:10px' }, [
					E('label', {}, '粘贴外部 Clash YAML 节点片段或 Clash 订阅 URL（仅沙箱内存临时测试，绝不落盘保存）'),
					E('textarea', {
						class: 'xst-textarea',
						placeholder: 'https://... 或直接粘贴 proxies: YAML 节点片段',
						disabled: isRunning ? 'disabled' : null,
						input: ev => { state.form.external_raw = ev.target.value; }
					}, state.form.external_raw)
				]);

			// 高级测速参数
			const sources = (state.config && state.config.defaults && state.config.defaults.speed_sources) || [];
			const advPanel = state.form.show_advanced ? E('div', { class: 'xst-grid', style: 'margin-top:12px;padding-top:12px;border-top:1px dashed var(--xst-border)' }, [
				E('div', { class: 'xst-field' }, [
					E('label', {}, '快捷测速源'),
					E('select', {
						class: 'xst-select',
						change: ev => {
							if (ev.target.value) {
								state.form.speed_url = ev.target.value;
								renderApp();
							}
						}
					}, [
						E('option', { value: '' }, '自定义 URL'),
						...sources.map(s => E('option', {
							value: s.url,
							selected: state.form.speed_url === s.url ? 'selected' : null
						}, s.name))
					])
				]),
				E('div', { class: 'xst-field' }, [
					E('label', {}, '测速文件 URL'),
					E('input', {
						class: 'xst-input',
						value: state.form.speed_url,
						input: ev => { state.form.speed_url = ev.target.value; }
					})
				]),
				E('div', { class: 'xst-field' }, [
					E('label', {}, '单节点测速时长（秒）'),
					E('input', {
						class: 'xst-input',
						type: 'number',
						min: 2,
						max: 25,
						value: state.form.speed_duration_sec,
						input: ev => { state.form.speed_duration_sec = parseInt(ev.target.value, 10) || 6; }
					})
				]),
				E('div', { class: 'xst-field' }, [
					E('label', {}, '单节点流量上限（MB）'),
					E('input', {
						class: 'xst-input',
						type: 'number',
						min: 2,
						max: 300,
						value: state.form.speed_max_bytes_mb,
						input: ev => { state.form.speed_max_bytes_mb = parseInt(ev.target.value, 10) || 30; }
					})
				]),
				E('div', { class: 'xst-field' }, [
					E('label', {}, '低速熔断阈值（KB/s）'),
					E('input', {
						class: 'xst-input',
						type: 'number',
						min: 50,
						max: 20480,
						value: state.form.early_stop_min_kbps,
						input: ev => { state.form.early_stop_min_kbps = parseInt(ev.target.value, 10) || 512; }
					})
				])
			]) : '';

			const sampleModeLabel = (m) => {
				if (m === 'per_provider') return '每服务商抽 1 个可用节点';
				if (m === 'per_region') return '每地区抽 1 个可用节点';
				return '全部节点测试';
			};

			const sampleBtn = (mode, label, desc) => E('button', {
				class: 'xst-chip-btn' + (state.form.sample_mode === mode ? ' active' : ''),
				title: desc,
				disabled: isRunning ? 'disabled' : null,
				click: () => { if (!isRunning) { state.form.sample_mode = mode; renderApp(); } }
			}, label);

			const controlCard = E('div', { class: 'xst-card' }, [
				E('div', { class: 'xst-section-title' }, [
					E('div', { class: 'xst-toolbar-group' }, [
						E('span', {}, '1. 选择测速范围'),
						E('button', {
							class: 'xst-chip-btn' + (state.form.source_mode === 'openclash' ? ' active' : ''),
							click: () => { if (!isRunning) { state.form.source_mode = 'openclash'; renderApp(); } }
						}, '联动 OpenClash 节点'),
						E('button', {
							class: 'xst-chip-btn' + (state.form.source_mode === 'external' ? ' active' : ''),
							click: () => { if (!isRunning) { state.form.source_mode = 'external'; renderApp(); } }
						}, '临时外部订阅')
					]),
					E('div', { class: 'xst-preset-row' }, [
						E('span', { class: 'xst-muted' }, '快捷预设：'),
						E('button', { class: 'xst-btn sm', disabled: isRunning ? 'disabled' : null, click: () => applyPreset('delay') }, '仅测延迟'),
						E('button', { class: 'xst-btn sm', disabled: isRunning ? 'disabled' : null, click: () => applyPreset('ai') }, '延迟 + AI'),
						E('button', { class: 'xst-btn sm', disabled: isRunning ? 'disabled' : null, click: () => applyPreset('unlock') }, '延迟 + 全解锁'),
						E('button', { class: 'xst-btn sm', disabled: isRunning ? 'disabled' : null, click: () => applyPreset('full') }, '全量测速')
					])
				]),
				sourceControls,
				E('div', { class: 'xst-toolbar', style: 'margin-top:12px;margin-bottom:0;padding:10px 12px;background:var(--xst-card);border:1px solid var(--xst-border);border-radius:10px' }, [
					E('div', { class: 'xst-toolbar-group' }, [
						E('strong', { style: 'font-size:12.5px' }, '🎯 抽样测试类型：'),
						sampleBtn('per_region', '每地区抽 1 个可用节点（推荐省流）', '按服务商+地区分组，从第 1 个节点顺序探活，抽到 1 个可用即停'),
						sampleBtn('per_provider', '每服务商只测 1 个可用节点（极速）', '每个机场从第 1 个节点顺序探活，仅抽 1 个可用代表'),
						sampleBtn('all', '全部节点测试', '逐个测试筛选范围内的全部节点')
					]),
					E('span', { class: 'xst-muted' }, state.form.sample_mode === 'all'
						? '全量逐一测试（耗时和流量较多）'
						: '从第 1 个起顺延探活，命中首个可用节点即停止该组探测')
				]),
				E('div', { class: 'xst-section-title', style: 'margin-top:14px' }, [
					E('span', {}, '2. 检测项目精细开关'),
					E('button', {
						class: 'xst-btn sm ghost',
						click: () => { state.form.show_advanced = !state.form.show_advanced; renderApp(); }
					}, state.form.show_advanced ? '收起带宽参数 ▲' : '带宽与测速源参数 ▼')
				]),
				E('div', { class: 'xst-toggle-grid' }, [
					toggleTile('URL-Test 真延迟', 'enable_delay', '高并发筛选'),
					toggleTile('跳过超时/死节点', 'skip_dead_nodes', '大幅提速'),
					toggleTile('真实下载带宽', 'enable_speed', '单线程串行防抢速'),
					toggleTile('低速熔断早停', 'early_stop_enable', '慢节点提前跳过'),
					toggleTile('落地 IP / ASN', 'enable_ip', '地区与运营商'),
					toggleTile('OpenAI / GPT', 'enable_openai', 'API 与地区检测'),
					toggleTile('Google Gemini', 'enable_gemini', '地区可用性'),
					toggleTile('Anthropic Claude', 'enable_claude', '地区与风控检测'),
					toggleTile('Netflix 解锁', 'enable_netflix', '区分完整/自制剧'),
					toggleTile('YouTube 区域', 'enable_youtube', '检测是否送中')
				]),
				advPanel,
				E('div', { class: 'xst-toolbar', style: 'margin-top:14px;margin-bottom:0' }, [
					E('span', { class: 'xst-muted' }, '零干扰沙箱通过 GID=65534 直连 WAN，不会打断全屋上网，也不会改动你的 OpenClash 规则与策略组。'),
					E('div', { class: 'xst-toolbar-group' }, [
						state.viewingRun ? E('button', {
							class: 'xst-btn',
							click: () => { state.viewingRun = null; renderApp(); }
						}, '返回实时视图') : '',
						isRunning
							? E('button', {
								class: 'xst-btn danger',
								click: () => {
									callStopTest().then(() => toast('已发出停止指令，正在清理沙箱...')).catch(() => {});
								}
							}, '⏹ 立即停止测速')
							: E('button', {
								class: 'xst-btn primary',
								click: () => {
									state.viewingRun = null;
									const payload = Object.assign({}, state.form);
									delete payload.show_advanced;
									callStartTest(JSON.stringify(payload)).then(res => {
										if (res && res.ok) {
											toast('测速任务已启动', 'ok');
											startPolling();
											callGetLiveStatus().then(ls => {
												if (ls && ls.snapshot) state.live = ls.snapshot;
												renderApp();
											});
										} else {
											toast((res && res.error) || '启动失败', 'err');
										}
									}).catch(err => toast('启动失败: ' + err, 'err'));
								}
							}, '▶ 开始测速')
					])
				])
			]);

			// 实时进度与速率卡
			let statusCard = '';
			if (snap && (snap.running || (snap.results && snap.results.length > 0) || snap.error)) {
				const total = Math.max(1, snap.total_nodes || 0);
				let pct = 0;
				if (!snap.running && snap.stage === 'done') pct = 100;
				else if (snap.stage === 'delay') pct = Math.round((snap.completed_delay / total) * 35);
				else if (snap.stage === 'unlock') pct = 35 + Math.round((snap.completed_unlock / Math.max(1, snap.alive_nodes || total)) * 25);
				else if (snap.stage === 'speed') pct = 60 + Math.round((snap.completed_speed / Math.max(1, snap.alive_nodes || total)) * 40);

				statusCard = E('div', { class: 'xst-card' }, [
					E('div', { class: 'xst-section-title' }, [
						E('span', {}, state.viewingRun ? `📂 历史回看：${snap.run_id}` : `📡 任务状态：${snap.stage_text || snap.stage}`),
						snap.error ? E('span', { class: 'xst-pill err' }, snap.error) : ''
					]),
					E('div', { class: 'xst-kpi-grid' }, [
						E('div', { class: 'xst-kpi' }, [
							E('span', { class: 'xst-kpi-label' }, '节点存活 / 抽样'),
							E('span', { class: 'xst-kpi-val' }, `${snap.alive_nodes || 0} / ${snap.total_nodes || 0}`),
							E('span', { class: 'xst-kpi-sub' }, `${sampleModeLabel(snap.sample_mode)}${snap.candidate_nodes && snap.candidate_nodes > snap.total_nodes ? ' (候选 ' + snap.candidate_nodes + ')' : ''}`)
						]),
						E('div', { class: 'xst-kpi' }, [
							E('span', { class: 'xst-kpi-label' }, '当前瞬时速率'),
							E('span', { class: 'xst-kpi-val', style: 'color:var(--xst-accent-text)' }, fmtSpeed(snap.current_speed_bps)),
							E('span', { class: 'xst-kpi-sub' }, snap.current_node || (snap.running ? '准备中...' : '测速已结束'))
						]),
						E('div', { class: 'xst-kpi' }, [
							E('span', { class: 'xst-kpi-label' }, '实时速率曲线'),
							renderSparklineSVG(snap.speed_samples)
						]),
						E('div', { class: 'xst-kpi' }, [
							E('span', { class: 'xst-kpi-label' }, '本轮累计流量'),
							E('span', { class: 'xst-kpi-val' }, fmtBytes(snap.total_bytes)),
							E('span', { class: 'xst-kpi-sub' }, snap.started_at ? '开始于 ' + fmtShortTime(snap.started_at) : '')
						])
					]),
					E('div', { class: 'xst-progress-bar' }, [
						E('div', { class: 'xst-progress-fill', style: `width:${Math.min(100, pct)}%` })
					])
				]);
			}

			// 结果表格与一键联动应用
			let resultsCard = '';
			if (snap && snap.results && snap.results.length > 0) {
				const maxSpeed = Math.max(1, ...snap.results.map(r => r.avg_speed_bps || 0));
				let rows = snap.results.slice();

				const ft = state.resultFilter.text.trim().toLowerCase();
				if (ft) rows = rows.filter(r => r.name.toLowerCase().includes(ft) || (r.provider || '').toLowerCase().includes(ft));
				const chip = state.resultFilter.chip;
				if (chip === 'alive') rows = rows.filter(r => r.delay_ms > 0 || r.avg_speed_bps > 0);
				else if (chip === 'speed') rows = rows.filter(r => r.avg_speed_bps > 0);
				else if (chip === 'openai') rows = rows.filter(r => r.unlock && r.unlock.openai && r.unlock.openai.status === 'yes');
				else if (chip === 'gemini') rows = rows.filter(r => r.unlock && r.unlock.gemini && r.unlock.gemini.status === 'yes');
				else if (chip === 'claude') rows = rows.filter(r => r.unlock && r.unlock.claude && r.unlock.claude.status === 'yes');
				else if (chip === 'netflix') rows = rows.filter(r => r.unlock && r.unlock.netflix && r.unlock.netflix.status === 'yes');

				rows.sort((a, b) => {
					if (state.resultFilter.sortBy === 'delay') {
						const da = a.delay_ms > 0 ? a.delay_ms : 99999;
						const db = b.delay_ms > 0 ? b.delay_ms : 99999;
						return da - db;
					}
					if (state.resultFilter.sortBy === 'peak') return (b.peak_speed_bps || 0) - (a.peak_speed_bps || 0);
					if ((b.avg_speed_bps || 0) !== (a.avg_speed_bps || 0)) return (b.avg_speed_bps || 0) - (a.avg_speed_bps || 0);
					const da = a.delay_ms > 0 ? a.delay_ms : 99999;
					const db = b.delay_ms > 0 ? b.delay_ms : 99999;
					return da - db;
				});

				const chipBtn = (id, label) => E('button', {
					class: 'xst-chip-btn' + (state.resultFilter.chip === id ? ' active' : ''),
					click: () => { state.resultFilter.chip = id; renderApp(); }
				}, label);

				const canApply = snap.source_mode !== 'external' && oc.selector_groups && oc.selector_groups.length > 0;
				const topValid = rows.find(r => r.delay_ms > 0 || r.avg_speed_bps > 0);

				resultsCard = E('div', { class: 'xst-card' }, [
					E('div', { class: 'xst-toolbar' }, [
						E('div', { class: 'xst-toolbar-group' }, [
							E('strong', { style: 'font-size:14px' }, `测速结果 (${rows.length}/${snap.results.length})`),
							chipBtn('all', '全部'),
							chipBtn('alive', '仅存活'),
							chipBtn('speed', '有速度'),
							chipBtn('openai', 'OpenAI ✓'),
							chipBtn('gemini', 'Gemini ✓'),
							chipBtn('claude', 'Claude ✓'),
							chipBtn('netflix', 'NF 完整')
						]),
						E('div', { class: 'xst-toolbar-group' }, [
							E('input', {
								class: 'xst-input',
								style: 'width:150px;height:30px',
								placeholder: '筛选结果...',
								value: state.resultFilter.text,
								input: ev => { state.resultFilter.text = ev.target.value; renderApp(); }
							}),
							E('select', {
								class: 'xst-select',
								style: 'width:128px;height:30px',
								change: ev => { state.resultFilter.sortBy = ev.target.value; renderApp(); }
							}, [
								E('option', { value: 'speed', selected: state.resultFilter.sortBy === 'speed' ? 'selected' : null }, '按均速降序'),
								E('option', { value: 'peak', selected: state.resultFilter.sortBy === 'peak' ? 'selected' : null }, '按峰值降序'),
								E('option', { value: 'delay', selected: state.resultFilter.sortBy === 'delay' ? 'selected' : null }, '按延迟升序')
							]),
							E('button', {
								class: 'xst-btn sm',
								click: () => {
									const header = '节点,服务商,类型,延迟ms,均速MB/s,峰值MB/s,落地国家,落地IP,OpenAI,Gemini,Claude,Netflix,YouTube\n';
									const lines = rows.map(r => [
										`"${(r.name || '').replace(/"/g, '""')}"`,
										`"${r.provider || ''}"`,
										r.type || '',
										r.delay_ms || '',
										r.avg_speed_bps ? (r.avg_speed_bps / 1048576).toFixed(2) : '',
										r.peak_speed_bps ? (r.peak_speed_bps / 1048576).toFixed(2) : '',
										(r.ip && r.ip.country_code) || '',
										(r.ip && r.ip.ip) || '',
										(r.unlock && r.unlock.openai && r.unlock.openai.status) || '',
										(r.unlock && r.unlock.gemini && r.unlock.gemini.status) || '',
										(r.unlock && r.unlock.claude && r.unlock.claude.status) || '',
										(r.unlock && r.unlock.netflix && r.unlock.netflix.status) || '',
										(r.unlock && r.unlock.youtube && r.unlock.youtube.status) || ''
									].join(','));
									downloadTextFile(`xos-speedtest-${snap.run_id || 'result'}.csv`, '\uFEFF' + header + lines.join('\n'), 'text/csv;charset=utf-8');
								}
							}, '导出 CSV'),
							!isRunning ? E('button', {
								class: 'xst-btn sm ghost',
								click: () => {
									state.viewingRun = null;
									state.live = { stage: 'idle', stage_text: '空闲', results: [] };
									renderApp();
								}
							}, '清空面板') : ''
						])
					]),
					canApply ? E('div', { class: 'xst-toolbar', style: 'padding:10px 12px;background:var(--xst-card);border-radius:10px;border:1px solid var(--xst-border)' }, [
						E('div', { class: 'xst-toolbar-group' }, [
							E('span', { style: 'font-size:12.5px;font-weight:600' }, '🎯 一键联动目标策略组：'),
							E('select', {
								class: 'xst-select',
								style: 'width:240px;height:30px',
								change: ev => { state.resultFilter.targetGroup = ev.target.value; renderApp(); }
							}, oc.selector_groups.map(g => E('option', {
								value: g.name,
								selected: state.resultFilter.targetGroup === g.name ? 'selected' : null
							}, `${g.name}（当前: ${g.now || '-'}）`)))
						]),
						topValid ? E('button', {
							class: 'xst-btn sm primary',
							click: () => applyNodeToGroup(topValid.name)
						}, `⚡ 一键应用当前榜首`) : ''
					]) : '',
					E('div', { class: 'xst-table-wrap' }, [
						E('table', { class: 'xst-table' }, [
							E('thead', {}, E('tr', {}, [
								E('th', {}, '#'),
								E('th', {}, '节点 / 服务商'),
								E('th', {}, '真延迟'),
								E('th', {}, '稳定均速 / 峰值'),
								E('th', {}, '落地 IP / 地区'),
								E('th', {}, [
									'AI & 流媒体解锁',
									E('span', {
										class: 'xst-help-icon',
										'data-tip': '标签图例说明：\nOA = OpenAI / ChatGPT\nGM = Google Gemini\nCL = Anthropic Claude\nNF = Netflix 奈飞（自制 = 仅自制剧）\nYT = YouTube 区域（防送中）\n绿色=已解锁 · 橙色=仅自制 · 红色=未解锁 · 灰色=超时\n悬停或轻点任意标签查看详细说明'
									}, '?')
								]),
								canApply ? E('th', {}, '联动') : ''
							])),
							E('tbody', {}, rows.map((r, idx) => {
								const pctW = r.avg_speed_bps > 0 ? Math.max(4, Math.round((r.avg_speed_bps / maxSpeed) * 100)) : 0;
								const ulBadges = [];
								if (r.unlock) {
									[
										['OA', r.unlock.openai],
										['GM', r.unlock.gemini],
										['CL', r.unlock.claude],
										['NF', r.unlock.netflix],
										['YT', r.unlock.youtube]
									].forEach(([lbl, item]) => {
										const b = renderUnlockBadge(lbl, item);
										if (b) ulBadges.push(b);
									});
								}
								return E('tr', {}, [
									E('td', { class: 'xst-mono xst-muted' }, String(idx + 1)),
									E('td', {}, [
										E('div', { class: 'xst-node-name' }, r.name),
										E('div', { class: 'xst-node-sub' }, [
											E('span', {}, r.provider || '默认'),
											r.region ? E('span', {}, r.region) : '',
											E('span', {}, r.type || ''),
											r.sample_bucket ? E('span', { style: 'color:var(--xst-accent-text)' }, r.sample_bucket) : '',
											r.status === 'testing' ? E('span', { style: 'color:var(--xst-accent-text);font-weight:600' }, '测试中...') : '',
											r.early_stopped ? E('span', { style: 'color:var(--xst-warn);cursor:help', 'data-tip': '前几秒下载速率低于低速熔断阈值，已自动提前结束以节省时间与流量' }, '低速早停') : ''
										])
									]),
									E('td', { class: 'xst-mono ' + delayClass(r.delay_ms) },
										r.delay_ms > 0 ? (r.delay_ms + ' ms') : (r.delay_ms < 0 ? '超时' : '-')),
									E('td', { class: 'xst-speed-cell' }, [
										E('div', { class: 'xst-mono', style: 'font-weight:700' }, r.avg_speed_bps > 0 ? fmtSpeed(r.avg_speed_bps) : (r.speed_error || '-')),
										r.peak_speed_bps > 0 ? E('div', { class: 'xst-muted xst-mono', style: 'font-size:11px' }, '峰值 ' + fmtSpeed(r.peak_speed_bps)) : '',
										pctW > 0 ? E('div', { class: 'xst-speed-bar' }, E('span', { style: `width:${pctW}%` })) : ''
									]),
									E('td', {}, r.ip ? [
										E('div', { class: 'xst-mono', style: 'font-weight:600;font-size:12px' }, `${r.ip.country_code || ''} ${r.ip.ip || ''}`),
										E('div', { class: 'xst-muted', style: 'font-size:11px;max-width:160px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap', title: `${r.ip.asn || ''} ${r.ip.org || ''}` }, `${r.ip.asn || ''} ${r.ip.org || ''}`.trim())
									] : E('span', { class: 'xst-muted' }, '-')),
									E('td', {}, ulBadges.length ? E('div', { class: 'xst-badges' }, ulBadges) : E('span', { class: 'xst-muted' }, '-')),
									canApply ? E('td', {}, E('button', {
										class: 'xst-btn sm',
										click: () => applyNodeToGroup(r.name)
									}, '应用')) : ''
								]);
							}))
						])
					])
				]);
			}

			return E('div', { style: 'display:flex;flex-direction:column;gap:14px' }, [controlCard, statusCard, resultsCard]);
		}

		// --- 报告展板公共渲染（供 Tab 2 与 Tab 3 共用）---
		function renderReportBoard(rep, isTrend) {
			if (!rep) return '';
			const def = (state.config && state.config.defaults) || { peak_start_hour: 19, peak_end_hour: 24 };
			const oc = (state.overview && state.overview.openclash) || { selector_groups: [] };
			const canApply = oc.selector_groups && oc.selector_groups.length > 0;

			const listMap = {
				overall: rep.top_overall || [],
				openai: rep.top_openai || [],
				gemini: rep.top_gemini || [],
				claude: rep.top_claude || [],
				streaming: rep.top_streaming || [],
				warnings: rep.warnings || []
			};
			const activeList = listMap[state.reportTab] || [];

			const rtabBtn = (id, label, count) => E('button', {
				class: 'xst-chip-btn' + (state.reportTab === id ? ' active' : ''),
				click: () => { state.reportTab = id; renderApp(); }
			}, `${label} (${count})`);

			return E('div', { class: 'xst-card', style: 'display:flex;flex-direction:column;gap:14px' }, [
				E('div', { class: 'xst-toolbar', style: 'margin-bottom:0' }, [
					E('div', {}, [
						E('h3', { style: 'margin:0;font-size:16px' }, '📊 ' + rep.title),
						E('div', { class: 'xst-muted', style: 'margin-top:3px' }, `时段：${fmtTime(rep.window_start)} ~ ${fmtTime(rep.window_end)} · 生成于 ${fmtTime(rep.generated_at)}`)
					]),
					E('div', { class: 'xst-toolbar-group' }, [
						E('button', {
							class: 'xst-btn sm primary',
							click: () => {
								callGetReport(rep.plan_id || '', isTrend ? state.trendDays : 0, true).then(res => {
									if (res && res.ok && res.report && res.report.markdown) {
										downloadTextFile(`xos-report-${rep.plan_id || (state.trendDays + 'd')}.md`, res.report.markdown, 'text/markdown;charset=utf-8');
										toast('已导出 Markdown 综合报告', 'ok');
									}
								});
							}
						}, '⬇ 导出 Markdown 报告'),
						E('button', {
							class: 'xst-btn sm',
							click: () => {
								downloadTextFile(`xos-report-${rep.plan_id || (state.trendDays + 'd')}.json`, JSON.stringify(rep, null, 2), 'application/json;charset=utf-8');
							}
						}, '导出 JSON'),
						!isTrend ? E('button', {
							class: 'xst-btn sm ghost',
							click: () => { state.report = null; renderApp(); }
						}, '收起') : ''
					])
				]),
				E('div', { class: 'xst-kpi-grid' }, [
					E('div', { class: 'xst-kpi' }, [
						E('span', { class: 'xst-kpi-label' }, '🌙 闲时基准（天花板）'),
						E('span', { class: 'xst-kpi-val' }, (rep.offpeak && rep.offpeak.avg_speed_bps > 0) ? fmtSpeed(rep.offpeak.avg_speed_bps) : ((rep.offpeak && rep.offpeak.avg_delay_ms) ? rep.offpeak.avg_delay_ms + ' ms' : '-')),
						E('span', { class: 'xst-kpi-sub' }, `延迟 ${(rep.offpeak && rep.offpeak.avg_delay_ms) || '-'}ms · 可用 ${(rep.offpeak && rep.offpeak.availability) || 0}% · 样本 ${(rep.offpeak && rep.offpeak.samples) || 0}`)
					]),
					E('div', { class: 'xst-kpi' }, [
						E('span', { class: 'xst-kpi-label' }, '☀️ 白天日常（办公主力）'),
						E('span', { class: 'xst-kpi-val' }, (rep.day && rep.day.avg_speed_bps > 0) ? fmtSpeed(rep.day.avg_speed_bps) : ((rep.day && rep.day.avg_delay_ms) ? rep.day.avg_delay_ms + ' ms' : '-')),
						E('span', { class: 'xst-kpi-sub' }, `延迟 ${(rep.day && rep.day.avg_delay_ms) || '-'}ms · 可用 ${(rep.day && rep.day.availability) || 0}% · 样本 ${(rep.day && rep.day.samples) || 0}`)
					]),
					E('div', { class: 'xst-kpi' }, [
						E('span', { class: 'xst-kpi-label' }, '🔥 晚高峰（核心压力）'),
						E('span', { class: 'xst-kpi-val', style: 'color:var(--xst-accent-text)' }, (rep.peak && rep.peak.avg_speed_bps > 0) ? fmtSpeed(rep.peak.avg_speed_bps) : ((rep.peak && rep.peak.avg_delay_ms) ? rep.peak.avg_delay_ms + ' ms' : '-')),
						E('span', { class: 'xst-kpi-sub' }, `延迟 ${(rep.peak && rep.peak.avg_delay_ms) || '-'}ms · 可用 ${(rep.peak && rep.peak.availability) || 0}% · 样本 ${(rep.peak && rep.peak.samples) || 0}`)
					]),
					E('div', { class: 'xst-kpi' }, [
						E('span', { class: 'xst-kpi-label' }, '晚高峰速度保持率 / 综合可用'),
						E('span', { class: 'xst-kpi-val', style: 'color:var(--xst-ok)' }, rep.peak_speed_retention_pct > 0 ? `${rep.peak_speed_retention_pct}%` : `${rep.overall_availability || 0}%`),
						E('span', { class: 'xst-kpi-sub' }, `${rep.total_nodes} 节点 · 总样本 ${rep.total_samples} · 流量 ${fmtBytes(rep.total_bytes)}`)
					])
				]),
				E('div', { class: 'xst-chart-box' }, [
					E('div', { class: 'xst-muted', style: 'margin-bottom:6px;font-weight:600' }, '24 小时平均延迟分布曲线（悬停圆点查看各时段可用率）'),
					renderHourlyChartSVG(rep.hourly || [], def.peak_start_hour, def.peak_end_hour)
				]),
				(rep.providers && rep.providers.length > 0) ? E('div', {}, [
					E('div', { class: 'xst-section-title' }, '服务商三时段横向 PK 榜'),
					E('div', { class: 'xst-table-wrap' }, [
						E('table', { class: 'xst-table' }, [
							E('thead', {}, E('tr', {}, [
								E('th', {}, '服务商'),
								E('th', {}, '节点数'),
								E('th', {}, '可用率'),
								E('th', {}, '🌙 闲时(延迟/均速)'),
								E('th', {}, '☀️ 白天(延迟/均速)'),
								E('th', {}, '🔥 晚高峰(延迟/均速)'),
								E('th', {}, '晚高峰保持率'),
								E('th', {}, '综合得分')
							])),
							E('tbody', {}, rep.providers.map(p => E('tr', {}, [
								E('td', { style: 'font-weight:700' }, p.provider),
								E('td', { class: 'xst-mono' }, String(p.node_count)),
								E('td', { class: 'xst-mono' }, p.availability + '%'),
								E('td', { class: 'xst-mono' }, `${p.offpeak_delay_ms ? p.offpeak_delay_ms + 'ms' : '-'} / ${fmtSpeed(p.offpeak_speed_bps)}`),
								E('td', { class: 'xst-mono' }, `${p.day_delay_ms ? p.day_delay_ms + 'ms' : '-'} / ${fmtSpeed(p.day_speed_bps)}`),
								E('td', { class: 'xst-mono', style: 'font-weight:600' }, `${p.peak_delay_ms ? p.peak_delay_ms + 'ms' : '-'} / ${fmtSpeed(p.peak_speed_bps)}`),
								E('td', { class: 'xst-mono ' + (p.peak_retention_pct > 0 ? (p.peak_retention_pct >= 70 ? 'xst-delay-good' : (p.peak_retention_pct < 45 ? 'xst-delay-dead' : 'xst-delay-slow')) : '') },
									p.peak_retention_pct > 0 ? (p.peak_retention_pct + '%') : '-'),
								E('td', { class: 'xst-mono', style: 'font-weight:700;color:var(--xst-accent-text)' }, String(p.composite_score))
							])))
						])
					])
				]) : '',
				E('div', {}, [
					E('div', { class: 'xst-toolbar' }, [
						E('div', { class: 'xst-toolbar-group' }, [
							rtabBtn('overall', '🏆 黄金主力', (rep.top_overall || []).length),
							rtabBtn('openai', '🤖 OpenAI', (rep.top_openai || []).length),
							rtabBtn('gemini', '♊ Gemini', (rep.top_gemini || []).length),
							rtabBtn('claude', '🧠 Claude', (rep.top_claude || []).length),
							rtabBtn('streaming', '🎬 流媒体', (rep.top_streaming || []).length),
							rtabBtn('warnings', '⚠️ 问题避雷', (rep.warnings || []).length)
						]),
						canApply ? E('select', {
							class: 'xst-select',
							style: 'width:210px;height:30px',
							change: ev => { state.resultFilter.targetGroup = ev.target.value; }
						}, oc.selector_groups.map(g => E('option', {
							value: g.name,
							selected: state.resultFilter.targetGroup === g.name ? 'selected' : null
						}, `目标组: ${g.name}`))) : ''
					]),
					activeList.length === 0
						? E('div', { class: 'xst-muted', style: 'padding:14px;text-align:center' }, '该分类下暂无符合条件的节点样本（请确保已开启相应检测或累积更多采样）')
						: E('div', { class: 'xst-table-wrap' }, [
							E('table', { class: 'xst-table' }, [
								E('thead', {}, E('tr', {}, [
									E('th', {}, '#'),
									E('th', {}, '节点'),
									E('th', {}, '可用率'),
									E('th', {}, '延迟（🌙闲 / ☀️日 / 🔥晚）'),
									E('th', {}, '速度（🌙闲 / ☀️日 / 🔥晚）'),
									E('th', {}, state.reportTab === 'warnings' ? '异常说明' : '保持率 / 评分'),
									canApply && state.reportTab !== 'warnings' ? E('th', {}, '联动') : ''
								])),
								E('tbody', {}, activeList.map((n, idx) => E('tr', {}, [
									E('td', { class: 'xst-mono xst-muted' }, String(idx + 1)),
									E('td', {}, [
										E('div', { class: 'xst-node-name', style: 'display:flex;align-items:center;gap:6px;flex-wrap:wrap' }, [
											E('span', {}, n.name),
											n.tag ? E('span', {
												class: 'xst-badge ' + (n.tag.includes('主力') || n.tag.includes('稳健') ? 'yes' : 'no'),
												'data-tip': n.tag === '抗晚高峰主力'
													? '晚高峰速度保持率 ≥ 75% 且综合可用率 ≥ 90%，适合作为全天主力节点'
													: (n.tag === '白天龙晚上虫'
														? '闲时/白天速度快，但晚高峰掉速严重（保持率 < 40%）'
														: (n.tag === '晚高峰拥堵'
															? '晚高峰延迟相比基准明显暴涨，容易卡顿'
															: '全周期高可用且延迟稳定'))
											}, n.tag) : ''
										]),
										E('div', { class: 'xst-node-sub' }, [n.provider, n.country ? `落地 ${n.country}` : '', `样本 ${n.samples}`].filter(Boolean).join(' · '))
									]),
									E('td', { class: 'xst-mono', style: 'font-weight:600' }, n.availability + '%'),
									E('td', { class: 'xst-mono' }, `${n.offpeak_delay_ms || '-'} / ${n.day_delay_ms || '-'} / ${n.peak_delay_ms || '-'} ms`),
									E('td', { class: 'xst-mono' }, (n.offpeak_speed_bps || n.day_speed_bps || n.peak_speed_bps)
										? `${fmtSpeed(n.offpeak_speed_bps)} / ${fmtSpeed(n.day_speed_bps)} / ${fmtSpeed(n.peak_speed_bps)}`
										: fmtSpeed(n.avg_speed_bps)),
									state.reportTab === 'warnings'
										? E('td', { style: 'color:var(--xst-err);font-weight:600' }, n.warning_reason || '-')
										: E('td', { class: 'xst-mono' }, [
											n.peak_retention_pct > 0 ? E('div', { class: n.peak_retention_pct >= 70 ? 'xst-delay-good' : (n.peak_retention_pct < 45 ? 'xst-delay-dead' : 'xst-delay-slow'), style: 'font-size:11.5px' }, `保持 ${n.peak_retention_pct}%`) : '',
											E('div', { style: 'font-weight:700;color:var(--xst-accent-text)' }, `${n.score} 分`)
										]),
									canApply && state.reportTab !== 'warnings' ? E('td', {}, E('button', {
										class: 'xst-btn sm',
										click: () => applyNodeToGroup(n.name)
									}, '应用')) : ''
								])))
							])
						])
				])
			]);
		}

		// --- Tab 2: 周期观测计划与报告（每日三时段打卡 × 多轮汇总） ---
		function renderPlansTab() {
			const oc = (state.overview && state.overview.openclash) || { groups: [], providers: [] };
			const pf = state.planForm;
			const enabledSlots = [pf.enable_offpeak, pf.enable_day, pf.enable_peak].filter(Boolean).length;
			const expectedRounds = pf.days * enabledSlots * (pf.rounds_per_slot || 1);

			const slotCard = (title, desc, enKey, timeKey) => E('div', { class: 'xst-switch-card' }, [
				E('div', { class: 'xst-switch-card-head' }, [
					E('div', {}, [
						E('strong', { style: 'font-size:13px' }, title),
						E('div', { class: 'xst-muted' }, desc)
					]),
					makeSwitch(pf[enKey], v => { pf[enKey] = v; renderApp(); })
				]),
				pf[enKey] ? E('div', { class: 'xst-field' }, [
					E('label', {}, '每日触发时刻（HH:MM）'),
					E('input', {
						class: 'xst-input',
						type: 'time',
						value: pf[timeKey],
						input: ev => { pf[timeKey] = ev.target.value; }
					})
				]) : ''
			]);

			const createCard = E('div', { class: 'xst-card' }, [
				E('div', { class: 'xst-section-title' }, [
					E('span', {}, '📅 新建每日三时段观测计划（到期自动停采并汇总报告）'),
					E('div', { class: 'xst-toolbar-group' }, [
						E('button', { class: 'xst-chip-btn' + (pf.days === 2 ? ' active' : ''), click: () => { pf.days = 2; renderApp(); } }, '2 天快速评估'),
						E('button', { class: 'xst-chip-btn' + (pf.days === 7 ? ' active' : ''), click: () => { pf.days = 7; renderApp(); } }, '7 天深度评估'),
						E('button', { class: 'xst-chip-btn' + (pf.days === 14 ? ' active' : ''), click: () => { pf.days = 14; renderApp(); } }, '14 天长测')
					])
				]),
				E('div', { class: 'xst-grid' }, [
					E('div', { class: 'xst-field' }, [
						E('label', {}, '计划名称（留空自动命名）'),
						E('input', { class: 'xst-input', placeholder: '例如：双机场 2 天三时段 PK', value: pf.name, input: ev => { pf.name = ev.target.value; } })
					]),
					E('div', { class: 'xst-field' }, [
						E('label', {}, '观测天数（1~30 天）'),
						E('input', { class: 'xst-input', type: 'number', min: 1, max: 30, value: pf.days, input: ev => { pf.days = parseInt(ev.target.value, 10) || 2; renderApp(); } })
					]),
					E('div', { class: 'xst-field' }, [
						E('label', {}, '每时段连测轮次（防偶发抖动）'),
						E('select', {
							class: 'xst-select',
							change: ev => { pf.rounds_per_slot = parseInt(ev.target.value, 10) || 1; renderApp(); }
						}, [
							E('option', { value: '1', selected: pf.rounds_per_slot === 1 ? 'selected' : null }, '每时段 1 轮（推荐省流）'),
							E('option', { value: '2', selected: pf.rounds_per_slot === 2 ? 'selected' : null }, '每时段连测 2 轮取均值'),
							E('option', { value: '3', selected: pf.rounds_per_slot === 3 ? 'selected' : null }, '每时段连测 3 轮取均值')
						])
					]),
					E('div', { class: 'xst-field' }, [
						E('label', {}, '观测策略组范围'),
						E('select', { class: 'xst-select', change: ev => { pf.group = ev.target.value; } }, [
							E('option', { value: '', selected: pf.group === '' ? 'selected' : null }, '全部节点'),
							...(oc.groups || []).map(g => E('option', { value: g.name, selected: pf.group === g.name ? 'selected' : null }, `${g.name} (${g.node_count})`))
						])
					]),
					E('div', { class: 'xst-field' }, [
						E('label', {}, '观测服务商筛选'),
						E('select', { class: 'xst-select', change: ev => { pf.provider = ev.target.value; } }, [
							E('option', { value: '', selected: pf.provider === '' ? 'selected' : null }, '全部服务商（横向 PK）'),
							...(oc.providers || []).map(p => E('option', { value: p, selected: pf.provider === p ? 'selected' : null }, p))
						])
					]),
					E('div', { class: 'xst-field' }, [
						E('label', {}, '抽样测试类型（省流量控制）'),
						E('select', {
							class: 'xst-select',
							change: ev => { pf.sample_mode = ev.target.value; renderApp(); }
						}, [
							E('option', { value: 'per_region', selected: pf.sample_mode === 'per_region' ? 'selected' : null }, '每地区抽 1 个可用节点（推荐）'),
							E('option', { value: 'per_provider', selected: pf.sample_mode === 'per_provider' ? 'selected' : null }, '每服务商只测 1 个可用节点（最省）'),
							E('option', { value: 'all', selected: pf.sample_mode === 'all' ? 'selected' : null }, '全部节点测试（全量）')
						])
					]),
					E('div', { class: 'xst-field' }, [
						E('label', {}, '计划总流量预算上限（MB）'),
						E('input', { class: 'xst-input', type: 'number', min: 50, max: 10000, value: pf.total_budget_mb, input: ev => { pf.total_budget_mb = parseInt(ev.target.value, 10) || 800; } })
					])
				]),
				E('div', { class: 'xst-section-title', style: 'margin-top:14px' }, [
					E('span', {}, '每日 3 个测速时段（均可单独开关与改时间，支持 25 分钟防撞车补跑）'),
					E('span', { class: 'xst-pill info' }, `预计总汇总：${pf.days}天 × ${enabledSlots}时段 × ${pf.rounds_per_slot}轮 = ${expectedRounds} 轮`)
				]),
				E('div', { class: 'xst-grid' }, [
					slotCard('🌙 闲时基准时段', '凌晨国际出口最空，测线路理论天花板', 'enable_offpeak', 'offpeak_time'),
					slotCard('☀️ 白天日常时段', '午后常规办公与 AI 使用稳态表现', 'enable_day', 'day_time'),
					slotCard('🔥 晚高峰时段（必测）', '晚间出口拥堵峰值，衡量抗晚高峰实力', 'enable_peak', 'peak_time')
				]),
				E('div', { class: 'xst-grid', style: 'margin-top:12px' }, [
					E('div', { class: 'xst-switch-card' }, [
						E('div', { class: 'xst-switch-card-head' }, [
							E('div', {}, [
								E('strong', { style: 'font-size:13px' }, '每轮附带小流量下载测速'),
								E('div', { class: 'xst-muted' }, '自动测 Top 节点真实下载速度，计算晚高峰速度保持率')
							]),
							makeSwitch(pf.enable_bandwidth, v => { pf.enable_bandwidth = v; renderApp(); })
						]),
						pf.enable_bandwidth ? E('div', { class: 'xst-grid' }, [
							E('div', { class: 'xst-field' }, [
								E('label', {}, '每轮最多测节点数'),
								E('input', { class: 'xst-input', type: 'number', min: 1, max: 60, value: pf.bandwidth_max_nodes, input: ev => { pf.bandwidth_max_nodes = parseInt(ev.target.value, 10) || 12; } })
							]),
							E('div', { class: 'xst-field' }, [
								E('label', {}, '单节点秒数 / 上限 MB'),
								E('div', { style: 'display:flex;gap:6px' }, [
									E('input', { class: 'xst-input', type: 'number', min: 2, max: 15, value: pf.bandwidth_duration_sec, input: ev => { pf.bandwidth_duration_sec = parseInt(ev.target.value, 10) || 4; } }),
									E('input', { class: 'xst-input', type: 'number', min: 2, max: 100, value: pf.bandwidth_max_mb, input: ev => { pf.bandwidth_max_mb = parseInt(ev.target.value, 10) || 15; } })
								])
							])
						]) : ''
					]),
					E('div', { class: 'xst-switch-card' }, [
						E('div', { class: 'xst-switch-card-head' }, [
							E('div', {}, [
								E('strong', { style: 'font-size:13px' }, '每日晚高峰附带 AI & 流媒体解锁巡检'),
								E('div', { class: 'xst-muted' }, '低流量同步验证 OpenAI / Gemini / Claude / Netflix 解锁')
							]),
							makeSwitch(pf.enable_unlock, v => { pf.enable_unlock = v; renderApp(); })
						]),
						E('div', { class: 'xst-switch-card-head', style: 'padding-top:6px;border-top:1px dashed var(--xst-border)' }, [
							E('div', {}, [
								E('strong', { style: 'font-size:12.5px' }, '额外开启高频连续延迟监控'),
								E('div', { class: 'xst-muted' }, '默认关闭；开启后每 30 分钟额外补采一次 24h 延迟曲线')
							]),
							makeSwitch(pf.enable_continuous_delay, v => { pf.enable_continuous_delay = v; renderApp(); })
						])
					])
				]),
				E('div', { class: 'xst-toolbar', style: 'margin-top:12px;margin-bottom:0' }, [
					E('div', { class: 'xst-toolbar-group' }, [
						makeSwitch(pf.run_immediately, v => { pf.run_immediately = v; }),
						E('span', { style: 'font-size:13px' }, '创建后立即执行首轮当前时段采样')
					]),
					E('button', {
						class: 'xst-btn primary',
						click: () => {
							const payload = {
								name: pf.name.trim(),
								days: pf.days,
								group: pf.group,
								provider: pf.provider,
								sample_mode: pf.sample_mode,
								enable_offpeak: pf.enable_offpeak,
								offpeak_time: pf.offpeak_time,
								enable_day: pf.enable_day,
								day_time: pf.day_time,
								enable_peak: pf.enable_peak,
								peak_time: pf.peak_time,
								rounds_per_slot: pf.rounds_per_slot,
								enable_continuous_delay: pf.enable_continuous_delay,
								delay_interval_min: pf.delay_interval_min,
								enable_bandwidth: pf.enable_bandwidth,
								bandwidth_max_nodes: pf.bandwidth_max_nodes,
								bandwidth_duration_sec: pf.bandwidth_duration_sec,
								bandwidth_max_mb: pf.bandwidth_max_mb,
								enable_unlock: pf.enable_unlock,
								total_budget_mb: pf.total_budget_mb,
								run_immediately: pf.run_immediately
							};
							callCreatePlan(JSON.stringify(payload)).then(res => {
								if (res && res.ok) {
									toast(`已启动 ${pf.days} 天三时段观测计划`, 'ok');
									pf.name = '';
									refreshSecondary();
								} else {
									toast((res && res.error) || '创建失败', 'err');
								}
							}).catch(err => toast('创建失败: ' + err, 'err'));
						}
					}, '🚀 启动三时段观测计划')
				])
			]);

			const statusBadge = st => {
				if (st === 'running') return E('span', { class: 'xst-pill ok' }, '观测进行中');
				if (st === 'paused') return E('span', { class: 'xst-pill warn' }, '已暂停');
				if (st === 'completed') return E('span', { class: 'xst-pill info' }, '已到期完成');
				return E('span', { class: 'xst-pill' }, '已手动结束');
			};

			const finishedCount = (state.plans || []).filter(p => p.status === 'completed' || p.status === 'stopped').length;
			const listCard = E('div', { class: 'xst-card' }, [
				E('div', { class: 'xst-section-title' }, [
					E('span', {}, `观测计划列表 (${(state.plans || []).length})`),
					E('div', { class: 'xst-toolbar-group' }, [
						E('span', { class: 'xst-muted' }, `磁盘占用：${fmtBytes(state.overview && state.overview.disk_bytes)}`),
						finishedCount > 0 ? E('button', {
							class: 'xst-btn sm danger',
							click: () => {
								if (!confirm(`确认清理全部 ${finishedCount} 个已结束的观测计划及关联报告缓存？`)) return;
								callClearPlans().then(r => {
									if (r && r.ok) {
										state.report = null;
										toast(`已清理 ${r.removed || finishedCount} 个已结束计划`, 'ok');
										refreshSecondary();
									} else {
										toast((r && r.error) || '清理失败', 'err');
									}
								});
							}
						}, `🗑 清理已结束计划 (${finishedCount})`) : ''
					])
				]),
				(!state.plans || state.plans.length === 0)
					? E('div', { class: 'xst-muted', style: 'padding:14px;text-align:center' }, '尚未创建多天观测计划。可在上方一键发起 2 天或 7 天观测。')
					: E('div', { class: 'xst-table-wrap' }, [
						E('table', { class: 'xst-table' }, [
							E('thead', {}, E('tr', {}, [
								E('th', {}, '计划名称 / 周期'),
								E('th', {}, '状态'),
								E('th', {}, '采样轮次'),
								E('th', {}, '流量消耗 / 预算'),
								E('th', {}, '操作')
							])),
							E('tbody', {}, state.plans.map(p => E('tr', {}, [
								E('td', {}, [
									E('div', { style: 'font-weight:700' }, p.name),
									E('div', { class: 'xst-muted', style: 'font-size:11.5px' }, `${p.days} 天 · ${p.sample_mode === 'per_provider' ? '每服务商1节点' : (p.sample_mode === 'all' ? '全量节点' : '每地区1节点')} · ${fmtShortTime(p.started_at)} → ${fmtShortTime(p.end_at)}`)
								]),
								E('td', {}, statusBadge(p.status)),
								E('td', { class: 'xst-mono' }, [
									E('div', {}, `🌙 闲 ${p.rounds_offpeak || 0} · ☀️ 日 ${p.rounds_day || 0} · 🔥 晚 ${p.rounds_peak || 0}`),
									E('div', { class: 'xst-muted', style: 'font-size:11px' }, `共 ${p.rounds_delay || 0} 轮 · 带宽 ${p.rounds_bandwidth || 0}`)
								]),
								E('td', { class: 'xst-mono' }, `${fmtBytes(p.used_bytes)} / ${p.total_budget_mb} MB`),
								E('td', {}, E('div', { class: 'xst-toolbar-group' }, [
									E('button', {
										class: 'xst-btn sm primary',
										click: () => {
											callGetReport(p.id, 0, false).then(res => {
												if (res && res.ok) {
													state.report = res.report;
													renderApp();
												} else {
													toast((res && res.error) || '生成报告失败', 'err');
												}
											});
										}
									}, '📊 查看报告'),
									p.status === 'running' ? E('button', {
										class: 'xst-btn sm',
										click: () => callControlPlan(p.id, 'pause').then(() => { toast('计划已暂停'); refreshSecondary(); })
									}, '暂停') : '',
									p.status === 'paused' ? E('button', {
										class: 'xst-btn sm',
										click: () => callControlPlan(p.id, 'resume').then(r => {
											if (r && r.ok) { toast('计划已恢复', 'ok'); refreshSecondary(); }
											else toast((r && r.error) || '恢复失败', 'err');
										})
									}, '恢复') : '',
									(p.status === 'running' || p.status === 'paused') ? E('button', {
										class: 'xst-btn sm',
										click: () => {
											callControlPlan(p.id, 'finish').then(res => {
												if (res && res.ok) {
													state.report = res.report;
													toast('已提前结束并生成最终报告', 'ok');
													refreshSecondary();
												}
											});
										}
									}, '结束并出报告') : '',
									E('button', {
										class: 'xst-btn sm ghost',
										style: 'color:var(--xst-err)',
										click: () => {
											if (!confirm(`确认删除计划「${p.name}」？`)) return;
											callControlPlan(p.id, 'delete').then(() => {
												if (state.report && state.report.plan_id === p.id) state.report = null;
												toast('已删除计划');
												refreshSecondary();
											});
										}
									}, '删除')
								]))
							])))
						])
					])
			]);

			return E('div', { style: 'display:flex;flex-direction:column;gap:14px' }, [
				createCard,
				listCard,
				state.report ? renderReportBoard(state.report, false) : ''
			]);
		}

		// --- Tab 3: 历史记录与趋势 ---
		function loadTrend(days) {
			state.trendDays = days;
			callGetReport('', days, false).then(res => {
				if (res && res.ok) {
					state.trendReport = res.report;
					renderApp();
				}
			}).catch(() => {});
		}

		function renderHistoryTab() {
			const dayBtn = (d, label) => E('button', {
				class: 'xst-chip-btn' + (state.trendDays === d ? ' active' : ''),
				click: () => loadTrend(d)
			}, label);

			const trendBar = E('div', { class: 'xst-card' }, [
				E('div', { class: 'xst-toolbar', style: 'margin-bottom:0' }, [
					E('div', {}, [
						E('strong', { style: 'font-size:14px' }, '📈 全量采样趋势分析（按窗口聚合）'),
						E('div', { class: 'xst-muted', style: 'margin-top:2px' }, `数据目录当前占用：${fmtBytes(state.overview && state.overview.disk_bytes)}（按设置自动滚动清理，默认保留 ${(state.config && state.config.defaults && state.config.defaults.retention_days) || 30} 天）`)
					]),
					E('div', { class: 'xst-toolbar-group' }, [
						dayBtn(1, '近 24 小时'),
						dayBtn(2, '近 2 天'),
						dayBtn(7, '近 7 天'),
						dayBtn(30, '近 30 天'),
						E('button', { class: 'xst-btn sm', click: () => loadTrend(state.trendDays) }, '刷新趋势'),
						E('button', { class: 'xst-btn sm danger', click: confirmClearAllHistory }, '🗑 清空全部历史')
					])
				])
			]);

			const runsCard = E('div', { class: 'xst-card' }, [
				E('div', { class: 'xst-section-title' }, [
					E('span', {}, `历史测速批次 (${(state.runs || []).length})`),
					(state.runs && state.runs.length > 0) ? E('button', {
						class: 'xst-btn sm danger',
						click: confirmClearAllHistory
					}, '🗑 清空历史记录') : ''
				]),
				(!state.runs || state.runs.length === 0)
					? E('div', { class: 'xst-muted', style: 'padding:14px;text-align:center' }, '暂无历史测速记录')
					: E('div', { class: 'xst-table-wrap' }, [
						E('table', { class: 'xst-table' }, [
							E('thead', {}, E('tr', {}, [
								E('th', {}, '时间'),
								E('th', {}, '来源 / 范围'),
								E('th', {}, '存活 / 总数'),
								E('th', {}, '最快节点'),
								E('th', {}, '消耗流量'),
								E('th', {}, '操作')
							])),
							E('tbody', {}, state.runs.map(r => E('tr', {}, [
								E('td', { class: 'xst-mono' }, fmtTime(r.started_at)),
								E('td', {}, `${r.trigger === 'manual' ? '手动' : '定时/计划'} · ${r.group || (r.source_mode === 'external' ? '外部订阅' : '全部节点')}`),
								E('td', { class: 'xst-mono' }, `${r.alive_nodes} / ${r.total_nodes}`),
								E('td', {}, r.top_node ? `${r.top_node} (${fmtSpeed(r.top_speed_bps)})` : '-'),
								E('td', { class: 'xst-mono' }, fmtBytes(r.total_bytes)),
								E('td', {}, E('div', { class: 'xst-toolbar-group' }, [
									E('button', {
										class: 'xst-btn sm',
										click: () => {
											callGetRun(r.run_id).then(res => {
												if (res && res.ok && res.snapshot) {
													state.viewingRun = res.snapshot;
													state.tab = 'live';
													renderApp();
												} else {
													toast('读取批次明细失败', 'err');
												}
											});
										}
									}, '载入回看'),
									E('button', {
										class: 'xst-btn sm ghost',
										style: 'color:var(--xst-err)',
										click: () => {
											if (!confirm('确认删除该条测速记录？')) return;
											callDeleteRun(r.run_id).then(res => {
												if (res && res.ok) {
													state.runs = (state.runs || []).filter(x => x.run_id !== r.run_id);
													if (state.viewingRun && state.viewingRun.run_id === r.run_id) state.viewingRun = null;
													toast('已删除该条记录', 'ok');
													refreshSecondary();
												} else {
													toast((res && res.error) || '删除失败', 'err');
												}
											});
										}
									}, '删除')
								]))
							])))
						])
					])
			]);

			return E('div', { style: 'display:flex;flex-direction:column;gap:14px' }, [
				trendBar,
				state.trendReport ? renderReportBoard(state.trendReport, true) : '',
				runsCard
			]);
		}

		// --- Tab 4: 智能切流（纯 9090 API 零文件修改） ---
		function renderSwitcherTab() {
			const oc = (state.overview && state.overview.openclash) || { selector_groups: [] };
			const managedGroups = (oc.selector_groups || []).filter(g => !String(g.name || '').includes('订阅信息'));
			const sw = state.switcher;
			if (!sw) {
				return E('div', { class: 'xst-card' }, '正在读取智能切流状态...');
			}
			const cfg = sw.config || { enabled: false, dry_run: true, probe_interval_s: 30, rules: [] };
			const rules = cfg.rules || [];
			const statuses = sw.rule_statuses || {};
			const events = sw.events || [];

			const saveSwCfg = (newCfg, msg) => {
				callSaveSwitcherConfig(JSON.stringify(newCfg)).then(res => {
					if (res && res.ok) {
						state.switcher = res.status;
						toast(msg || '智能切流配置已保存', 'ok');
						refreshSecondary();
						renderApp();
					} else {
						toast((res && res.error) || '保存失败', 'err');
					}
				}).catch(err => toast('保存失败: ' + err, 'err'));
			};

			const AUTO_TARGET = '__AUTO__';
			const displayTarget = t => t === AUTO_TARGET ? '✨ 自动选择（最快可用）' : (t || '-');

			const openNewRule = (initMode) => {
				const defG = managedGroups[0] || { name: '', all: [] };
				const opts = defG.all || [];
				const defNormal = defG.now || opts[0] || '';
				const mode = initMode || 'load';
				state.editingRule = {
					id: '',
					name: defG.name ? `${defG.name} ${mode === 'schedule' ? '定时切流' : (mode === 'hybrid' ? '时间+抗卡顿切流' : '按需抗卡顿')}` : '新建智能切流规则',
					enabled: true,
					mode: mode,
					group: defG.name || '',
					normal_target: defNormal,
					boost_target: AUTO_TARGET,
					fallback_target: '',
					schedule_mode: 'simple',
					simple_peak_start: '18:00',
					simple_peak_end: '24:00',
					simple_peak_target: AUTO_TARGET,
					simple_off_target: defNormal,
					// 按需抗卡顿（默认主推：够用绝不切，带宽不足/排队卡顿才切）
					trigger_on_stall: true,
					stall_min_guaranteed_kbps: 1536,
					stall_hold_sec: 16,
					stall_delay_ratio_pct: 250,
					stall_delay_delta_ms: 100,
					stall_verify_probe: true,
					close_stalled_conns_on_boost: true,
					// 固定阈值模式（默认关闭，按需可选）
					trigger_on_high_traffic: false,
					high_traffic_kbps: 2500,
					high_traffic_hold_sec: 15,
					trigger_on_congestion: false,
					congestion_min_kbps: 300,
					congestion_delay_ms: 300,
					congestion_fail_count: 2,
					trigger_on_outage: true,
					trigger_on_peak_hours: false,
					cooldown_min: 5,
					auto_return_enable: true,
					return_below_kbps: 300,
					return_idle_min: 10,
					close_heavy_conns_on_boost: false,
					heavy_conn_min_mb: 10
				};
				renderApp();
			};

			// 顶部总控与安全护栏卡片
			const topCard = E('div', { class: 'xst-card' }, [
				E('div', { class: 'xst-section-title' }, [
					E('span', {}, '🧠 智能切流总控（纯 OpenClash 9090 API · 零文件修改）'),
					E('button', { class: 'xst-btn sm', click: () => loadSwitcherStatus(false) }, '刷新实时状态')
				]),
				E('div', { class: 'xst-grid' }, [
					E('div', { class: 'xst-switch-card' }, [
						E('div', { class: 'xst-switch-card-head' }, [
							E('div', {}, [
								E('strong', {}, '智能切流总开关'),
								E('div', { class: 'xst-muted' }, cfg.enabled ? '正在每 2 秒低开销监控已启用规则' : '已关闭（零轮询、零接口请求、完全不接管）')
							]),
							makeSwitch(cfg.enabled, v => {
								const next = Object.assign({}, cfg, { enabled: v });
								saveSwCfg(next, v ? '智能切流已开启' : '智能切流已关闭');
							})
						])
					]),
					E('div', { class: 'xst-switch-card' }, [
						E('div', { class: 'xst-switch-card-head' }, [
							E('div', {}, [
								E('strong', {}, '演练模式（只观察记录、不真切）'),
								E('div', { class: 'xst-muted' }, cfg.dry_run ? '安全演练中：仅写触发日志，不会切换 OpenClash 节点' : '正式接管模式：满足条件后将通过 API 自动切换')
							]),
							makeSwitch(cfg.dry_run, v => {
								if (!v && !confirm('关闭演练模式后，满足触发条件将通过 OpenClash API 自动切换你配置的托管策略组。确认切入正式模式吗？')) {
									renderApp();
									return;
								}
								const next = Object.assign({}, cfg, { dry_run: v });
								saveSwCfg(next, v ? '已切回安全演练模式' : '已切换为正式自动切流模式');
							})
						])
					]),
					E('div', { class: 'xst-switch-card' }, [
						E('div', { class: 'xst-field' }, [
							E('label', {}, '带载延迟探针间隔（秒）'),
							E('div', { style: 'display:flex;gap:8px;align-items:center' }, [
								E('input', {
									class: 'xst-input',
									type: 'number',
									min: 10,
									max: 300,
									value: cfg.probe_interval_s || 30,
									input: ev => { cfg.probe_interval_s = parseInt(ev.target.value, 10) || 30; }
								}),
								E('button', {
									class: 'xst-btn sm',
									click: () => saveSwCfg(cfg, '探针间隔已更新')
								}, '保存')
							])
						])
					])
				]),
				E('div', { class: 'xst-kpi-grid', style: 'margin-top:12px' }, [
					E('div', { class: 'xst-kpi' }, [
						E('span', { class: 'xst-kpi-label' }, '实时代理总下行'),
						E('span', { class: 'xst-kpi-val', style: 'color:var(--xst-accent-text)' }, fmtSpeed(sw.total_down_bps)),
						E('span', { class: 'xst-kpi-sub' }, `上行 ${fmtSpeed(sw.total_up_bps)}（仅计代理流量，不含直连）`)
					]),
					E('div', { class: 'xst-kpi' }, [
						E('span', { class: 'xst-kpi-label' }, 'OpenClash 活动连接'),
						E('span', { class: 'xst-kpi-val' }, String(sw.total_conns || 0)),
						E('span', { class: 'xst-kpi-sub' }, sw.openclash_running ? '9090 API 连通正常' : 'OpenClash 未连接')
					]),
					E('div', { class: 'xst-kpi' }, [
						E('span', { class: 'xst-kpi-label' }, '托管规则 / 触发记录'),
						E('span', { class: 'xst-kpi-val' }, `${rules.filter(r => r.enabled).length} / ${events.length}`),
						E('span', { class: 'xst-kpi-sub' }, cfg.dry_run ? '演练保护已开启' : '正式接管中')
					])
				]),
				E('div', { class: 'xst-muted', style: 'margin-top:10px;padding:8px 10px;background:var(--xst-card);border-radius:8px;border:1px solid var(--xst-border)' },
					'🔒 零文件修改保障：本模块仅通过本机 9090 API 动态调整你明确添加的 Selector 策略组（与在 Zashboard 手点切换完全等价），绝不改动任何 OpenClash 配置文件，也绝不碰未托管组（如 🧭 Final）。')
			]);

			// 规则编辑表单（按时间简单自定义 / 按负载 / 时间+负载混合，高速档支持「自动选择最快可用」）
			let editorCard = '';
			if (state.editingRule) {
				const er = state.editingRule;
				if (!er.mode) er.mode = 'load';
				er.schedule_mode = 'simple';
				if (!er.stall_min_guaranteed_kbps) er.stall_min_guaranteed_kbps = 1536;
				if (!er.stall_hold_sec) er.stall_hold_sec = 16;
				if (!er.stall_delay_ratio_pct) er.stall_delay_ratio_pct = 250;
				if (!er.stall_delay_delta_ms) er.stall_delay_delta_ms = 100;
				if (er.stall_verify_probe === undefined) er.stall_verify_probe = true;
				if (er.close_stalled_conns_on_boost === undefined) er.close_stalled_conns_on_boost = true;
				const gObj = managedGroups.find(g => g.name === er.group) || { all: [] };
				const targetOpts = gObj.all || [];

				const ruleSwitchTile = (title, key, sub) => E('div', { class: 'xst-toggle-tile' + (er[key] ? ' on' : '') }, [
					E('div', {}, [
						E('div', { style: 'font-weight:600' }, title),
						sub ? E('div', { class: 'xst-muted', style: 'font-size:11px' }, sub) : ''
					]),
					makeSwitch(er[key], v => { er[key] = v; renderApp(); })
				]);

				const modeChip = (m, label) => E('button', {
					class: 'xst-chip-btn' + (er.mode === m ? ' active' : ''),
					click: () => { er.mode = m; renderApp(); }
				}, label);

				const hasSchedule = er.mode === 'schedule' || er.mode === 'hybrid';
				const hasLoad = er.mode === 'load' || er.mode === 'hybrid';

				const renderTargetOptions = (selectedVal, allowAuto, allowEmptyLabel) => {
					const opts = [];
					if (allowEmptyLabel) {
						opts.push(E('option', { value: '', selected: !selectedVal ? 'selected' : null }, allowEmptyLabel));
					}
					if (allowAuto) {
						opts.push(E('option', { value: AUTO_TARGET, selected: selectedVal === AUTO_TARGET ? 'selected' : null }, '✨ 自动选择（按实测速度优先 + 实时探活挑最快）'));
					}
					targetOpts.forEach(t => {
						opts.push(E('option', { value: t, selected: selectedVal === t ? 'selected' : null }, t));
					});
					return opts;
				};

				// 简单自定义时段配置区块（高峰段 + 平时段）
				let scheduleSection = '';
				if (hasSchedule) {
					const peakPreset = (st, ed, label) => E('button', {
						class: 'xst-btn sm',
						click: () => { er.simple_peak_start = st; er.simple_peak_end = ed; renderApp(); }
					}, label);
					scheduleSection = E('div', { class: 'xst-switch-card', style: 'margin-top:12px' }, [
						E('div', { class: 'xst-switch-card-head' }, [
							E('strong', { style: 'font-size:13px' }, '🕒 定时时段设置（高峰段 + 平时段）'),
							E('div', { class: 'xst-toolbar-group' }, [
								peakPreset('18:00', '24:00', '18:00 ~ 24:00'),
								peakPreset('19:00', '23:30', '19:00 ~ 23:30'),
								peakPreset('20:00', '01:00', '20:00 ~ 01:00')
							])
						]),
						E('div', { class: 'xst-grid' }, [
							E('div', { class: 'xst-field' }, [
								E('label', {}, '🔥 高峰段起止时间（支持 24:00 及跨午夜）'),
								E('div', { style: 'display:flex;gap:6px;align-items:center' }, [
									E('input', { class: 'xst-input', placeholder: '18:00', value: er.simple_peak_start || '18:00', input: ev => { er.simple_peak_start = ev.target.value; } }),
									E('span', {}, '~'),
									E('input', { class: 'xst-input', placeholder: '24:00', value: er.simple_peak_end || '24:00', input: ev => { er.simple_peak_end = ev.target.value; } })
								])
							]),
							E('div', { class: 'xst-field' }, [
								E('label', {}, '🔥 高峰段目标（可选自动挑最快或指定节点）'),
								E('select', { class: 'xst-select', change: ev => { er.simple_peak_target = ev.target.value; er.boost_target = ev.target.value; } },
									renderTargetOptions(er.simple_peak_target || er.boost_target || AUTO_TARGET, true, null))
							]),
							E('div', { class: 'xst-field' }, [
								E('label', {}, '☀️ 平时段目标（其余全部时间）'),
								E('select', { class: 'xst-select', change: ev => { er.simple_off_target = ev.target.value; er.normal_target = ev.target.value; } },
									renderTargetOptions(er.simple_off_target || er.normal_target, false, null))
							])
						])
					]);
				}

				editorCard = E('div', { class: 'xst-card', style: 'border-color:var(--xst-accent-line)' }, [
					E('div', { class: 'xst-section-title' }, [
						E('span', {}, er.id ? `✏️ 编辑规则：${er.name}` : '➕ 新建智能切流托管规则'),
						E('button', { class: 'xst-btn sm ghost', click: () => { state.editingRule = null; renderApp(); } }, '取消')
					]),
					E('div', { class: 'xst-toolbar', style: 'padding:9px 12px;background:var(--xst-card);border:1px solid var(--xst-border);border-radius:10px' }, [
						E('div', { class: 'xst-toolbar-group' }, [
							E('strong', { style: 'font-size:12.5px' }, '切换策略模式：'),
							modeChip('load', '🎯 按需抗卡顿'),
							modeChip('hybrid', '🚀 时间 + 抗卡顿混合'),
							modeChip('schedule', '🕒 纯按时间定时')
						]),
						E('span', { class: 'xst-muted' }, er.mode === 'schedule'
							? '高峰段固定走高峰目标，其余时间自动走平时段目标'
							: (er.mode === 'hybrid' ? '高峰段稳走高峰目标；平时段节点够用绝不切，卡顿/带宽不足再升舱' : '够用绝不切！仅在带宽不足、持续饥饿或延迟相对空载基线膨胀时自动换节点'))
					]),
					E('div', { class: 'xst-grid' }, [
						E('div', { class: 'xst-field' }, [
							E('label', {}, '规则名称'),
							E('input', { class: 'xst-input', value: er.name, input: ev => { er.name = ev.target.value; } })
						]),
						E('div', { class: 'xst-field' }, [
							E('label', {}, '托管的 OpenClash Selector 策略组'),
							E('select', {
								class: 'xst-select',
								change: ev => {
									er.group = ev.target.value;
									const ng = managedGroups.find(g => g.name === er.group) || { all: [] };
									const opts = ng.all || [];
									const defN = ng.now || opts[0] || '';
									er.normal_target = defN;
									er.boost_target = AUTO_TARGET;
									er.simple_off_target = defN;
									er.simple_peak_target = AUTO_TARGET;
									er.fallback_target = '';
									renderApp();
								}
							}, managedGroups.map(g => E('option', { value: g.name, selected: er.group === g.name ? 'selected' : null }, `${g.name}（当前: ${g.now || '-'}）`)))
						]),
						er.mode === 'load' ? E('div', { class: 'xst-field' }, [
							E('label', {}, '① 日常省流档（平时默认停留）'),
							E('select', { class: 'xst-select', change: ev => { er.normal_target = ev.target.value; } }, renderTargetOptions(er.normal_target, false, null))
						]) : '',
						er.mode === 'load' ? E('div', { class: 'xst-field' }, [
							E('label', {}, '② 高速主力档（拥堵/高负载切换目标）'),
							E('select', { class: 'xst-select', change: ev => { er.boost_target = ev.target.value; } }, renderTargetOptions(er.boost_target || AUTO_TARGET, true, null))
						]) : '',
						E('div', { class: 'xst-field' }, [
							E('label', {}, '兜底备用档（可选，故障/拥堵时急救）'),
							E('select', { class: 'xst-select', change: ev => { er.fallback_target = ev.target.value; } }, renderTargetOptions(er.fallback_target, true, '不设置兜底档'))
						])
					]),
					scheduleSection,
					hasLoad ? E('div', { style: 'margin-top:12px' }, [
						E('div', { class: 'xst-section-title', style: 'margin-bottom:4px' }, '🎯 按需抗卡顿与负载触发开关（推荐开启按需抗卡顿，关闭固定高流量切）'),
						E('div', { class: 'xst-toggle-grid' }, [
							ruleSwitchTile('🎯 按需抗卡顿（推荐）', 'trigger_on_stall', '够用绝不切，带宽不足/延迟膨胀才切'),
							er.trigger_on_stall ? ruleSwitchTile('🔬 微探针防误切', 'stall_verify_probe', '1秒验真区分节点慢还是网站慢') : '',
							er.trigger_on_stall ? ruleSwitchTile('🎬 仅断开卡顿视频流', 'close_stalled_conns_on_boost', '让 4K 播放器 1 秒接新节点，不动其他连接') : '',
							ruleSwitchTile('🚨 断流超时急救', 'trigger_on_outage', '连续超时穿透冷却立即切换'),
							ruleSwitchTile('💤 闲时自动回切平时档', 'auto_return_enable', '低流量持续闲置自动切回'),
							ruleSwitchTile('⚡ 固定高流量强制切（省流用）', 'trigger_on_high_traffic', '达到指定 KB/s 即切（不看是否卡顿）'),
							ruleSwitchTile('📊 固定绝对延迟拥堵（可选）', 'trigger_on_congestion', '超过写死的绝对毫秒阈值触发'),
							er.mode === 'load' ? ruleSwitchTile('🌙 晚高峰驻留高速档', 'trigger_on_peak_hours', '19:00~24:00 优先高速') : '',
							ruleSwitchTile('✂️ 升舱断开全部大连接', 'close_heavy_conns_on_boost', '暴力断开超过 MB 阈值的旧连接')
						]),
						E('div', { class: 'xst-grid', style: 'margin-top:12px' }, [
							er.trigger_on_stall ? E('div', { class: 'xst-field' }, [
								E('label', {}, '最低流畅保障速率 (KB/s) / 持续饥饿秒数'),
								E('div', { style: 'display:flex;gap:6px' }, [
									E('input', { class: 'xst-input', type: 'number', min: 256, max: 51200, title: '4K 推荐 1536~2500 KB/s', value: er.stall_min_guaranteed_kbps, input: ev => { er.stall_min_guaranteed_kbps = parseInt(ev.target.value, 10) || 1536; } }),
									E('input', { class: 'xst-input', type: 'number', min: 6, max: 120, title: '连续拉流低于底线的秒数，默认 16s', value: er.stall_hold_sec, input: ev => { er.stall_hold_sec = parseInt(ev.target.value, 10) || 16; } })
								])
							]) : '',
							er.trigger_on_stall ? E('div', { class: 'xst-field' }, [
								E('label', {}, '带载延迟膨胀阈值：基线倍数(%) / 最小增量(ms)'),
								E('div', { style: 'display:flex;gap:6px' }, [
									E('input', { class: 'xst-input', type: 'number', min: 150, max: 600, title: '默认 250 表示相对空载基线涨至 2.5 倍', value: er.stall_delay_ratio_pct, input: ev => { er.stall_delay_ratio_pct = parseInt(ev.target.value, 10) || 250; } }),
									E('input', { class: 'xst-input', type: 'number', min: 40, max: 2000, title: '同时至少比空载基线多涨多少 ms，默认 100', value: er.stall_delay_delta_ms, input: ev => { er.stall_delay_delta_ms = parseInt(ev.target.value, 10) || 100; } })
								])
							]) : '',
							er.trigger_on_high_traffic ? E('div', { class: 'xst-field' }, [
								E('label', {}, '固定高流量阈值（KB/s） / 持续秒数'),
								E('div', { style: 'display:flex;gap:6px' }, [
									E('input', { class: 'xst-input', type: 'number', value: er.high_traffic_kbps, input: ev => { er.high_traffic_kbps = parseInt(ev.target.value, 10) || 2500; } }),
									E('input', { class: 'xst-input', type: 'number', value: er.high_traffic_hold_sec, input: ev => { er.high_traffic_hold_sec = parseInt(ev.target.value, 10) || 15; } })
								])
							]) : '',
							er.trigger_on_congestion ? E('div', { class: 'xst-field' }, [
								E('label', {}, '绝对拥堵：流量(KB/s) / 延迟(ms) / 次数'),
								E('div', { style: 'display:flex;gap:6px' }, [
									E('input', { class: 'xst-input', type: 'number', value: er.congestion_min_kbps, input: ev => { er.congestion_min_kbps = parseInt(ev.target.value, 10) || 300; } }),
									E('input', { class: 'xst-input', type: 'number', value: er.congestion_delay_ms, input: ev => { er.congestion_delay_ms = parseInt(ev.target.value, 10) || 300; } }),
									E('input', { class: 'xst-input', type: 'number', value: er.congestion_fail_count, input: ev => { er.congestion_fail_count = parseInt(ev.target.value, 10) || 2; } })
								])
							]) : '',
							E('div', { class: 'xst-field' }, [
								E('label', {}, '防抖切换冷却时间（分钟）'),
								E('input', { class: 'xst-input', type: 'number', min: 1, max: 120, value: er.cooldown_min, input: ev => { er.cooldown_min = parseInt(ev.target.value, 10) || 5; } })
							]),
							er.auto_return_enable ? E('div', { class: 'xst-field' }, [
								E('label', {}, '回切条件：低于(KB/s) / 持续(分钟)'),
								E('div', { style: 'display:flex;gap:6px' }, [
									E('input', { class: 'xst-input', type: 'number', value: er.return_below_kbps, input: ev => { er.return_below_kbps = parseInt(ev.target.value, 10) || 300; } }),
									E('input', { class: 'xst-input', type: 'number', value: er.return_idle_min, input: ev => { er.return_idle_min = parseInt(ev.target.value, 10) || 10; } })
								])
							]) : '',
							er.close_heavy_conns_on_boost ? E('div', { class: 'xst-field' }, [
								E('label', {}, '大流量连接判定阈值（MB）'),
								E('input', { class: 'xst-input', type: 'number', min: 1, max: 1024, value: er.heavy_conn_min_mb, input: ev => { er.heavy_conn_min_mb = parseInt(ev.target.value, 10) || 10; } })
							]) : ''
						])
					]) : E('div', { class: 'xst-toggle-grid', style: 'margin-top:12px' }, [
						ruleSwitchTile('定时节点断流超时急救', 'trigger_on_outage', '连续超时自动切兜底档')
					]),
					E('div', { class: 'xst-toolbar', style: 'margin-top:14px;margin-bottom:0;justify-content:flex-end' }, [
						E('button', { class: 'xst-btn', click: () => { state.editingRule = null; renderApp(); } }, '取消'),
						E('button', {
							class: 'xst-btn primary',
							click: () => {
								if (!er.group) {
									toast('请选择托管策略组', 'err');
									return;
								}
								if (er.mode === 'load' && (!er.normal_target || !er.boost_target)) {
									toast('请选择日常档和高速档目标', 'err');
									return;
								}
								if ((er.mode === 'schedule' || er.mode === 'hybrid') && er.schedule_mode === 'simple') {
									er.normal_target = er.simple_off_target || er.normal_target;
									er.boost_target = er.simple_peak_target || er.boost_target;
									if (!er.simple_peak_target || !er.simple_off_target) {
										toast('请选择高峰段与平时段目标节点', 'err');
										return;
									}
								}
								const nextRules = rules.slice();
								const idx = er.id ? nextRules.findIndex(x => x.id === er.id) : -1;
								if (idx >= 0) nextRules[idx] = Object.assign({}, er);
								else nextRules.push(Object.assign({}, er));
								state.editingRule = null;
								saveSwCfg(Object.assign({}, cfg, { rules: nextRules }), '规则已保存');
							}
						}, '💾 保存此规则')
					])
				]);
			}

			// 规则列表卡片
			const modeTagText = m => m === 'schedule' ? '🕒 定时切流' : (m === 'hybrid' ? '🚀 时间+抗卡顿' : '🎯 按需抗卡顿');
			const rulesCard = E('div', { class: 'xst-card' }, [
				E('div', { class: 'xst-section-title' }, [
					E('span', {}, `托管策略组规则 (${rules.length})`),
					E('div', { class: 'xst-toolbar-group' }, [
						E('button', { class: 'xst-btn sm primary', click: () => openNewRule('load') }, '🎯 新增抗卡顿切流'),
						E('button', { class: 'xst-btn sm', click: () => openNewRule('hybrid') }, '🚀 新增时间+抗卡顿'),
						E('button', { class: 'xst-btn sm', click: () => openNewRule('schedule') }, '🕒 新增定时切流')
					])
				]),
				rules.length === 0
					? E('div', { class: 'xst-muted', style: 'padding:18px;text-align:center' }, '尚未配置托管规则。推荐点击右上角「新增抗卡顿切流」（够用绝不切，带宽不足/卡顿才切）或「新增时间+抗卡顿」。')
					: E('div', { style: 'display:flex;flex-direction:column;gap:10px' }, rules.map(r => {
						const st = statuses[r.id] || {};
						const rMode = r.mode || 'load';
						const doManual = mode => {
							callSwitcherManualAction(r.id, mode).then(res => {
								if (res && res.ok && res.event) {
									toast(`已切换「${r.group}」至：${res.event.to}`, 'ok');
									loadSwitcherStatus(false);
								} else {
									toast((res && res.error) || '切换失败', 'err');
								}
							}).catch(err => toast('切换失败: ' + err, 'err'));
						};

						const stallDesc = r.trigger_on_stall
							? `🎯 抗卡顿(底线 ${fmtSpeed((r.stall_min_guaranteed_kbps || 1536) * 1024)} · 持续${r.stall_hold_sec || 16}s · 延迟>${((r.stall_delay_ratio_pct || 250) / 100).toFixed(1)}x基线${r.stall_verify_probe ? ' · 微探针验真' : ''})`
							: '';
						let summaryLine = '';
						if (rMode === 'schedule' || rMode === 'hybrid') {
							summaryLine = `时段：🔥 高峰(${r.simple_peak_start || '18:00'}~${r.simple_peak_end || '24:00'})→「${displayTarget(r.simple_peak_target || r.boost_target)}」 ｜ ☀️ 平时→「${displayTarget(r.simple_off_target || r.normal_target)}」`;
							if (r.fallback_target) summaryLine += ` ｜ 兜底→「${displayTarget(r.fallback_target)}」`;
							if (rMode === 'hybrid') {
								if (stallDesc) summaryLine += ` ｜ ${stallDesc}`;
								else summaryLine += ` ｜ 平时段叠加负载升舱`;
							}
						} else {
							summaryLine = [
								`阶梯：日常「${displayTarget(r.normal_target)}」 → 高速「${displayTarget(r.boost_target)}」`,
								r.fallback_target ? ` → 兜底「${displayTarget(r.fallback_target)}」` : '',
								` ｜ 触发：`,
								stallDesc ? stallDesc + ' ' : '',
								r.trigger_on_high_traffic ? `固定高流量>${r.high_traffic_kbps}KB/s持续${r.high_traffic_hold_sec}s ` : '',
								r.trigger_on_congestion ? `固定延迟>${r.congestion_delay_ms}ms ` : '',
								r.trigger_on_outage ? `断流急救 ` : '',
								r.auto_return_enable ? `｜ 闲置${r.return_idle_min}分自动回切` : '｜ 不自动回切'
							].join('');
						}

						return E('div', { class: 'xst-switch-card' }, [
							E('div', { class: 'xst-switch-card-head' }, [
								E('div', { class: 'xst-toolbar-group' }, [
									E('strong', { style: 'font-size:14px' }, r.name || r.group),
									E('span', { class: 'xst-pill' }, modeTagText(rMode)),
									E('span', { class: 'xst-pill info' }, r.group),
									E('span', { class: 'xst-pill ' + (r.enabled && cfg.enabled ? 'ok' : '') }, st.state_label || (r.enabled ? '待机' : '已停用'))
								]),
								E('div', { class: 'xst-toolbar-group' }, [
									makeSwitch(r.enabled, v => {
										const nextRules = rules.map(x => x.id === r.id ? Object.assign({}, x, { enabled: v }) : x);
										saveSwCfg(Object.assign({}, cfg, { rules: nextRules }), v ? '规则已启用' : '规则已暂停');
									}),
									E('button', { class: 'xst-btn sm', click: () => doManual('normal') }, '切平时'),
									E('button', { class: 'xst-btn sm primary', click: () => doManual('boost') }, '切高峰/高速'),
									r.fallback_target ? E('button', { class: 'xst-btn sm', click: () => doManual('fallback') }, '切兜底') : '',
									E('button', { class: 'xst-btn sm', click: () => { state.editingRule = JSON.parse(JSON.stringify(r)); renderApp(); } }, '编辑'),
									E('button', {
										class: 'xst-btn sm ghost',
										style: 'color:var(--xst-err)',
										click: () => {
											if (!confirm(`确认删除规则「${r.name}」？`)) return;
											const nextRules = rules.filter(x => x.id !== r.id);
											saveSwCfg(Object.assign({}, cfg, { rules: nextRules }), '规则已删除');
										}
									}, '删除')
								])
							]),
							E('div', { class: 'xst-meta-row' }, [
								E('span', {}, `当前选中：`),
								E('strong', { style: 'color:var(--xst-text)' }, st.current_target || '-'),
								st.current_leaf && st.current_leaf !== st.current_target ? E('span', {}, `→ 落地 ${st.current_leaf}`) : '',
								st.active_slot_label ? E('span', { style: 'color:var(--xst-accent-text);font-weight:600' }, `· 命中时段：${st.active_slot_label}`) : '',
								E('span', { class: 'xst-mono' }, `· 本组速率 ${fmtSpeed(st.group_down_bps)} (${st.active_conns || 0} 连接)`),
								st.baseline_delay_ms > 0 ? E('span', { class: 'xst-mono xst-muted' }, `· 空载基线 ${st.baseline_delay_ms}ms`) : '',
								st.last_delay_ms ? E('span', { class: 'xst-mono ' + delayClass(st.last_delay_ms) }, `· 探针 ${st.last_delay_ms > 0 ? st.last_delay_ms + 'ms' : '超时'}`) : ''
							]),
							st.last_verify_note ? E('div', { class: 'xst-muted', style: 'font-size:11.5px;color:var(--xst-accent-text)' }, `🔬 最近微探针验真：${st.last_verify_note}`) : '',
							E('div', { class: 'xst-muted', style: 'font-size:12px' }, summaryLine)
						]);
					}))
			]);

			// 切换与演练事件日志卡
			const actionBadge = (ev) => {
				if (ev.dry_run) return E('span', { class: 'xst-badge originals' }, '演练模拟');
				if (ev.action === 'schedule') return E('span', { class: 'xst-badge yes' }, '定时切换');
				if (ev.action === 'boost') return E('span', { class: 'xst-badge yes' }, '自动升舱');
				if (ev.action === 'fallback') return E('span', { class: 'xst-badge no' }, '故障兜底');
				if (ev.action === 'return') return E('span', { class: 'xst-badge err' }, '闲时回切');
				return E('span', { class: 'xst-badge yes' }, '手动切换');
			};

			const eventsCard = E('div', { class: 'xst-card' }, [
				E('div', { class: 'xst-section-title' }, [
					E('span', {}, `📋 智能切流与演练日志 (${events.length})`),
					events.length > 0 ? E('button', {
						class: 'xst-btn sm danger',
						click: () => {
							if (!confirm('确认清空全部智能切流与演练日志？')) return;
							callClearSwitcherEvents().then(() => {
								toast('切流日志已清空', 'ok');
								loadSwitcherStatus(false);
							});
						}
					}, '🗑 清空日志') : ''
				]),
				events.length === 0
					? E('div', { class: 'xst-muted', style: 'padding:14px;text-align:center' }, '暂无切流事件记录。建议先开启总开关 + 演练模式观察 1~2 天验证触发准确性。')
					: E('div', { class: 'xst-table-wrap' }, [
						E('table', { class: 'xst-table' }, [
							E('thead', {}, E('tr', {}, [
								E('th', {}, '时间'),
								E('th', {}, '类型'),
								E('th', {}, '策略组'),
								E('th', {}, '切换路径'),
								E('th', {}, '触发原因与现场数据')
							])),
							E('tbody', {}, events.slice(0, 60).map(ev => E('tr', {}, [
								E('td', { class: 'xst-mono', style: 'white-space:nowrap' }, fmtShortTime(ev.ts)),
								E('td', {}, actionBadge(ev)),
								E('td', { style: 'font-weight:600;white-space:nowrap' }, ev.group),
								E('td', {}, `${ev.from || '-'} → ${ev.to}`),
								E('td', {}, [
									E('div', {}, ev.reason),
									(ev.down_bps > 0 || ev.delay_ms !== 0 || ev.closed_conns > 0) ? E('div', { class: 'xst-muted xst-mono', style: 'font-size:11px' }, [
										ev.down_bps > 0 ? `速率 ${fmtSpeed(ev.down_bps)}` : '',
										ev.delay_ms > 0 ? `延迟 ${ev.delay_ms}ms` : (ev.delay_ms < 0 ? '探针超时' : ''),
										ev.closed_conns > 0 ? `精准重连卡顿流 ${ev.closed_conns} 条` : ''
									].filter(Boolean).join(' · ')) : ''
								])
							])))
						])
					])
			]);

			return E('div', { style: 'display:flex;flex-direction:column;gap:14px' }, [topCard, editorCard, rulesCard, eventsCard]);
		}

		// --- Tab 5: 详细开关与参数设置 ---
		function renderSettingsTab() {
			if (!state.config) return E('div', { class: 'xst-card' }, '正在加载配置...');
			const cfg = state.config;
			const oc = (state.overview && state.overview.openclash) || { groups: [], providers: [] };
			const s = cfg.schedules;
			const d = cfg.defaults;

			const saveAll = () => {
				callSaveConfig(JSON.stringify(cfg)).then(res => {
					if (res && res.ok) {
						state.config = res.config;
						toast('所有开关与参数已保存生效', 'ok');
						refreshSecondary();
					} else {
						toast((res && res.error) || '保存失败', 'err');
					}
				}).catch(err => toast('保存失败: ' + err, 'err'));
			};

			const ulSubToggle = (label, key) => E('div', { class: 'xst-toggle-tile' + (s.unlock[key] ? ' on' : '') }, [
				E('span', {}, label),
				makeSwitch(s.unlock[key], v => { s.unlock[key] = v; renderApp(); })
			]);

			return E('div', { style: 'display:flex;flex-direction:column;gap:14px' }, [
				E('div', { class: 'xst-card' }, [
					E('div', { class: 'xst-section-title' }, [
						E('span', {}, '🕒 常规定时任务精细开关（全部默认关闭，按需开启）'),
						E('button', { class: 'xst-btn primary sm', click: saveAll }, '💾 保存全部设置')
					]),
					E('div', { style: 'display:flex;flex-direction:column;gap:12px' }, [
						// 1. 定时延迟抽样开关
						E('div', { class: 'xst-switch-card' }, [
							E('div', { class: 'xst-switch-card-head' }, [
								E('div', {}, [
									E('strong', {}, '1. 定时轻量延迟抽样'),
									E('div', { class: 'xst-muted' }, '仅通过 OpenClash 9090 API 测 URL-Test 延迟，几乎 0 流量，用于记录全天可用率与晚高峰波动')
								]),
								makeSwitch(s.delay.enabled, v => { s.delay.enabled = v; renderApp(); })
							]),
							s.delay.enabled ? E('div', { class: 'xst-grid' }, [
								E('div', { class: 'xst-field' }, [
									E('label', {}, '采样间隔（分钟）'),
									E('input', { class: 'xst-input', type: 'number', min: 5, max: 1440, value: s.delay.interval_min, input: ev => { s.delay.interval_min = parseInt(ev.target.value, 10) || 30; } })
								]),
								E('div', { class: 'xst-field' }, [
									E('label', {}, '策略组范围'),
									E('select', { class: 'xst-select', change: ev => { s.delay.group = ev.target.value; } }, [
										E('option', { value: '', selected: s.delay.group === '' ? 'selected' : null }, '全部节点'),
										...(oc.groups || []).map(g => E('option', { value: g.name, selected: s.delay.group === g.name ? 'selected' : null }, g.name))
									])
								]),
								E('div', { class: 'xst-field' }, [
									E('label', {}, '服务商范围'),
									E('select', { class: 'xst-select', change: ev => { s.delay.provider = ev.target.value; } }, [
										E('option', { value: '', selected: s.delay.provider === '' ? 'selected' : null }, '全部服务商'),
										...(oc.providers || []).map(p => E('option', { value: p, selected: s.delay.provider === p ? 'selected' : null }, p))
									])
								]),
								E('div', { class: 'xst-field' }, [
									E('label', {}, '抽样测试类型'),
									E('select', { class: 'xst-select', change: ev => { s.delay.sample_mode = ev.target.value; } }, [
										E('option', { value: 'all', selected: (s.delay.sample_mode || 'all') === 'all' ? 'selected' : null }, '全部节点测试'),
										E('option', { value: 'per_region', selected: s.delay.sample_mode === 'per_region' ? 'selected' : null }, '每地区抽 1 个可用节点'),
										E('option', { value: 'per_provider', selected: s.delay.sample_mode === 'per_provider' ? 'selected' : null }, '每服务商只测 1 个可用节点')
									])
								])
							]) : ''
						]),

						// 2. 定时带宽抽样开关
						E('div', { class: 'xst-switch-card' }, [
							E('div', { class: 'xst-switch-card-head' }, [
								E('div', {}, [
									E('strong', {}, '2. 定时白天 / 晚高峰带宽抽样'),
									E('div', { class: 'xst-muted' }, '按设定时刻自动按抽样策略做小流量串行带宽测试，带每日流量预算硬上限')
								]),
								makeSwitch(s.bandwidth.enabled, v => { s.bandwidth.enabled = v; renderApp(); })
							]),
							s.bandwidth.enabled ? E('div', { class: 'xst-grid' }, [
								E('div', { class: 'xst-field' }, [
									E('label', {}, '触发时刻（HH:MM 逗号分隔）'),
									E('input', {
										class: 'xst-input',
										value: (s.bandwidth.times || []).join(','),
										input: ev => { s.bandwidth.times = ev.target.value.split(',').map(x => x.trim()).filter(Boolean); }
									})
								]),
								E('div', { class: 'xst-field' }, [
									E('label', {}, '抽样测试类型'),
									E('select', { class: 'xst-select', change: ev => { s.bandwidth.sample_mode = ev.target.value; } }, [
										E('option', { value: 'per_region', selected: (s.bandwidth.sample_mode || 'per_region') === 'per_region' ? 'selected' : null }, '每地区抽 1 个可用节点'),
										E('option', { value: 'per_provider', selected: s.bandwidth.sample_mode === 'per_provider' ? 'selected' : null }, '每服务商只测 1 个可用节点'),
										E('option', { value: 'all', selected: s.bandwidth.sample_mode === 'all' ? 'selected' : null }, '全部节点测试')
									])
								]),
								E('div', { class: 'xst-field' }, [
									E('label', {}, '每轮最多测节点数'),
									E('input', { class: 'xst-input', type: 'number', min: 1, max: 100, value: s.bandwidth.max_nodes, input: ev => { s.bandwidth.max_nodes = parseInt(ev.target.value, 10) || 12; } })
								]),
								E('div', { class: 'xst-field' }, [
									E('label', {}, '单节点时长（秒）'),
									E('input', { class: 'xst-input', type: 'number', min: 2, max: 15, value: s.bandwidth.speed_duration_sec, input: ev => { s.bandwidth.speed_duration_sec = parseInt(ev.target.value, 10) || 4; } })
								]),
								E('div', { class: 'xst-field' }, [
									E('label', {}, '单节点上限（MB）'),
									E('input', { class: 'xst-input', type: 'number', min: 2, max: 100, value: s.bandwidth.speed_max_bytes_mb, input: ev => { s.bandwidth.speed_max_bytes_mb = parseInt(ev.target.value, 10) || 15; } })
								]),
								E('div', { class: 'xst-field' }, [
									E('label', {}, '每日流量硬上限（MB）'),
									E('input', { class: 'xst-input', type: 'number', min: 20, max: 20000, value: s.bandwidth.daily_budget_mb, input: ev => { s.bandwidth.daily_budget_mb = parseInt(ev.target.value, 10) || 400; } })
								])
							]) : ''
						]),

						// 3. 定时解锁巡检开关
						E('div', { class: 'xst-switch-card' }, [
							E('div', { class: 'xst-switch-card-head' }, [
								E('div', {}, [
									E('strong', {}, '3. 定时 AI / 流媒体解锁巡检'),
									E('div', { class: 'xst-muted' }, '低流量巡检落地 IP 与 AI/流媒体可用性变化')
								]),
								makeSwitch(s.unlock.enabled, v => { s.unlock.enabled = v; renderApp(); })
							]),
							s.unlock.enabled ? E('div', {}, [
								E('div', { class: 'xst-grid' }, [
									E('div', { class: 'xst-field' }, [
										E('label', {}, '触发时刻（HH:MM 逗号分隔）'),
										E('input', {
											class: 'xst-input',
											value: (s.unlock.times || []).join(','),
											input: ev => { s.unlock.times = ev.target.value.split(',').map(x => x.trim()).filter(Boolean); }
										})
									]),
									E('div', { class: 'xst-field' }, [
										E('label', {}, '策略组范围'),
										E('select', { class: 'xst-select', change: ev => { s.unlock.group = ev.target.value; } }, [
											E('option', { value: '', selected: s.unlock.group === '' ? 'selected' : null }, '全部节点'),
											...(oc.groups || []).map(g => E('option', { value: g.name, selected: s.unlock.group === g.name ? 'selected' : null }, g.name))
										])
									]),
									E('div', { class: 'xst-field' }, [
										E('label', {}, '抽样测试类型'),
										E('select', { class: 'xst-select', change: ev => { s.unlock.sample_mode = ev.target.value; } }, [
											E('option', { value: 'per_region', selected: (s.unlock.sample_mode || 'per_region') === 'per_region' ? 'selected' : null }, '每地区抽 1 个可用节点'),
											E('option', { value: 'per_provider', selected: s.unlock.sample_mode === 'per_provider' ? 'selected' : null }, '每服务商只测 1 个可用节点'),
											E('option', { value: 'all', selected: s.unlock.sample_mode === 'all' ? 'selected' : null }, '全部节点测试')
										])
									])
								]),
								E('div', { class: 'xst-toggle-grid' }, [
									ulSubToggle('落地 IP', 'check_ip'),
									ulSubToggle('OpenAI', 'openai'),
									ulSubToggle('Gemini', 'gemini'),
									ulSubToggle('Claude', 'claude'),
									ulSubToggle('Netflix', 'netflix'),
									ulSubToggle('YouTube', 'youtube')
								])
							]) : ''
						])
					])
				]),

				E('div', { class: 'xst-card' }, [
					E('div', { class: 'xst-section-title' }, '⚙️ 默认测速与时段参数'),
					E('div', { class: 'xst-grid' }, [
						E('div', { class: 'xst-field' }, [
							E('label', {}, '默认抽样测试类型'),
							E('select', { class: 'xst-select', change: ev => { d.sample_mode = ev.target.value; } }, [
								E('option', { value: 'per_region', selected: (d.sample_mode || 'per_region') === 'per_region' ? 'selected' : null }, '每地区抽 1 个可用节点（推荐）'),
								E('option', { value: 'per_provider', selected: d.sample_mode === 'per_provider' ? 'selected' : null }, '每服务商只测 1 个可用节点'),
								E('option', { value: 'all', selected: d.sample_mode === 'all' ? 'selected' : null }, '全部节点测试')
							])
						]),
						E('div', { class: 'xst-field' }, [
							E('label', {}, '默认测速文件 URL'),
							E('input', { class: 'xst-input', value: d.speed_url, input: ev => { d.speed_url = ev.target.value; } })
						]),
						E('div', { class: 'xst-field' }, [
							E('label', {}, 'URL-Test 延迟地址'),
							E('input', { class: 'xst-input', value: d.delay_url, input: ev => { d.delay_url = ev.target.value; } })
						]),
						E('div', { class: 'xst-field' }, [
							E('label', {}, '延迟超时（ms）'),
							E('input', { class: 'xst-input', type: 'number', value: d.delay_timeout_ms, input: ev => { d.delay_timeout_ms = parseInt(ev.target.value, 10) || 3500; } })
						]),
						E('div', { class: 'xst-field' }, [
							E('label', {}, '默认单节点时长（秒）'),
							E('input', { class: 'xst-input', type: 'number', value: d.speed_duration_sec, input: ev => { d.speed_duration_sec = parseInt(ev.target.value, 10) || 6; } })
						]),
						E('div', { class: 'xst-field' }, [
							E('label', {}, '默认单节点流量上限（MB）'),
							E('input', { class: 'xst-input', type: 'number', value: d.speed_max_bytes_mb, input: ev => { d.speed_max_bytes_mb = parseInt(ev.target.value, 10) || 30; } })
						]),
						E('div', { class: 'xst-field' }, [
							E('label', {}, '🌙 闲时基准时段（起~止点）'),
							E('div', { style: 'display:flex;gap:6px;align-items:center' }, [
								E('input', { class: 'xst-input', type: 'number', min: 0, max: 23, value: d.offpeak_start_hour || 0, input: ev => { d.offpeak_start_hour = parseInt(ev.target.value, 10) || 0; } }),
								E('span', {}, '~'),
								E('input', { class: 'xst-input', type: 'number', min: 1, max: 24, value: d.offpeak_end_hour || 8, input: ev => { d.offpeak_end_hour = parseInt(ev.target.value, 10) || 8; } })
							])
						]),
						E('div', { class: 'xst-field' }, [
							E('label', {}, '☀️ 白天日常时段（起~止点）'),
							E('div', { style: 'display:flex;gap:6px;align-items:center' }, [
								E('input', { class: 'xst-input', type: 'number', min: 0, max: 23, value: d.day_start_hour, input: ev => { d.day_start_hour = parseInt(ev.target.value, 10) || 9; } }),
								E('span', {}, '~'),
								E('input', { class: 'xst-input', type: 'number', min: 1, max: 24, value: d.day_end_hour, input: ev => { d.day_end_hour = parseInt(ev.target.value, 10) || 18; } })
							])
						]),
						E('div', { class: 'xst-field' }, [
							E('label', {}, '🔥 晚高峰时段（起~止点）'),
							E('div', { style: 'display:flex;gap:6px;align-items:center' }, [
								E('input', { class: 'xst-input', type: 'number', min: 0, max: 23, value: d.peak_start_hour, input: ev => { d.peak_start_hour = parseInt(ev.target.value, 10) || 19; } }),
								E('span', {}, '~'),
								E('input', { class: 'xst-input', type: 'number', min: 1, max: 24, value: d.peak_end_hour, input: ev => { d.peak_end_hour = parseInt(ev.target.value, 10) || 24; } })
							])
						]),
						E('div', { class: 'xst-field' }, [
							E('label', {}, '历史数据保留天数'),
							E('input', { class: 'xst-input', type: 'number', min: 3, max: 365, value: d.retention_days, input: ev => { d.retention_days = parseInt(ev.target.value, 10) || 30; } })
						])
					]),
					E('div', { class: 'xst-toolbar', style: 'margin-top:14px;margin-bottom:0' }, [
						E('span', { class: 'xst-muted' }, `持久化占用：${fmtBytes(state.overview && state.overview.disk_bytes)} · 今日累计测速流量：${fmtBytes(state.overview && state.overview.today_bw_bytes)}`),
						E('div', { class: 'xst-toolbar-group' }, [
							E('button', {
								class: 'xst-btn danger sm',
								click: confirmClearAllHistory
							}, '🗑 清空历史数据'),
							E('button', { class: 'xst-btn primary', click: saveAll }, '💾 保存全部设置')
						])
					])
				])
			]);
		}

		function renderApp() {
			const children = [renderHeader()];

			if (!state.service.running) {
				children.push(E('div', { class: 'xst-card xst-stopped-hero' }, [
					E('h3', {}, '节点测速服务当前已关闭'),
					E('p', {}, '关闭总开关后，后台守护进程已彻底退出（零内存、零 CPU、零后台请求），对现有 OpenClash 与局域网网络无任何影响。需要测速或周期观测时，点击下方按钮即可 1 秒拉起。'),
					E('button', {
						class: 'xst-btn primary',
						disabled: state.togglingService ? 'disabled' : null,
						click: () => toggleMasterService(true)
					}, state.togglingService ? '正在启动...' : '▶ 立即开启节点测速服务')
				]));
			} else {
				const tabBtn = (id, label) => E('button', {
					class: 'xst-tab-btn' + (state.tab === id ? ' active' : ''),
					click: () => {
						state.tab = id;
						if (id === 'history' && !state.trendReport) loadTrend(state.trendDays);
						if (id === 'plans') refreshSecondary();
						if (id === 'switcher') {
							loadSwitcherStatus(false);
							startSwitcherPolling();
						} else {
							stopSwitcherPolling();
						}
						renderApp();
					}
				}, label);

				children.push(E('div', { class: 'xst-tabs' }, [
					tabBtn('live', '⚡ 实时测速'),
					tabBtn('plans', '📅 周期观测与报告'),
					tabBtn('switcher', '🧠 智能切流'),
					tabBtn('history', '📈 历史与晚高峰趋势'),
					tabBtn('settings', '⚙️ 开关与参数设置')
				]));

				if (state.tab === 'live') children.push(renderLiveTab());
				else if (state.tab === 'plans') children.push(renderPlansTab());
				else if (state.tab === 'switcher') children.push(renderSwitcherTab());
				else if (state.tab === 'history') children.push(renderHistoryTab());
				else if (state.tab === 'settings') children.push(renderSettingsTab());
			}

			root.innerHTML = '';
			children.forEach(c => {
				if (c) root.appendChild(c);
			});
		}

		renderApp();
		if (state.service.running && state.live && state.live.running) {
			startPolling();
		}
		return root;
	}
});
