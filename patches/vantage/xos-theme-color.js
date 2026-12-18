'use strict';
/* XOS 专属 Vantage 主题可视化选色盘与智能配色引擎
 * 支持：页面背景色（浅色/深色独立记忆）+ 主题强调色（全站自动派生高对比色阶）
 * 持久化：同步写入 /etc/config/vantage_theme（全设备生效）并缓存 localStorage（首帧零闪烁）
 */
(function () {
	var root = document.documentElement;
	var HEX_RE = /^#[0-9a-fA-F]{6}$/;
	var LS_KEYS = {
		bg_light: 'xos.vantage.bg_light',
		bg_dark: 'xos.vantage.bg_dark',
		accent: 'xos.vantage.accent'
	};
	var ATTR_KEYS = {
		bg_light: 'data-vt-look-bg-light',
		bg_dark: 'data-vt-look-bg-dark',
		accent: 'data-vt-look-accent'
	};

	var PRESETS = {
		bg_light: [
			{ val: '',        swatch: '#e9ecef', label: '默认灰' },
			{ val: '#eef2f8', swatch: '#eef2f8', label: '冰雾蓝' },
			{ val: '#f6f7f9', swatch: '#f6f7f9', label: '纯净白' },
			{ val: '#f4f1ea', swatch: '#f4f1ea', label: '暖米纸' },
			{ val: '#f1eff7', swatch: '#f1eff7', label: '淡雅紫' }
		],
		bg_dark: [
			{ val: '',        swatch: '#0d0e10', label: '默认炭' },
			{ val: '#0d1016', swatch: '#0d1016', label: '深邃蓝' },
			{ val: '#000000', swatch: '#000000', label: '纯粹黑' },
			{ val: '#151412', swatch: '#151412', label: '暖岩灰' },
			{ val: '#101220', swatch: '#101220', label: '午夜靛' }
		],
		accent: [
			{ val: '',        swatch: '#c8f031', label: '原版绿' },
			{ val: '#007aff', swatch: '#007aff', label: '苹果蓝' },
			{ val: '#5856d6', swatch: '#5856d6', label: '靛青紫' },
			{ val: '#0ea5a4', swatch: '#0ea5a4', label: '翡翠青' },
			{ val: '#f97316', swatch: '#f97316', label: '落日橙' }
		]
	};

	function normHex(v) {
		if (typeof v !== 'string') return '';
		v = v.trim().toLowerCase();
		return HEX_RE.test(v) ? v : '';
	}

	function lsGet(k) {
		try { return normHex(localStorage.getItem(k) || ''); } catch (e) { return ''; }
	}

	function lsSet(k, v) {
		try {
			if (v) localStorage.setItem(k, v);
			else localStorage.removeItem(k);
		} catch (e) {}
	}

	function hexToRgb(hex) {
		return [
			parseInt(hex.slice(1, 3), 16),
			parseInt(hex.slice(3, 5), 16),
			parseInt(hex.slice(5, 7), 16)
		];
	}

	function rgbToHex(r, g, b) {
		function h(n) {
			var s = Math.max(0, Math.min(255, Math.round(n))).toString(16);
			return s.length < 2 ? '0' + s : s;
		}
		return '#' + h(r) + h(g) + h(b);
	}

	function mixRgb(a, b, t) {
		return [
			a[0] + (b[0] - a[0]) * t,
			a[1] + (b[1] - a[1]) * t,
			a[2] + (b[2] - a[2]) * t
		];
	}

	function relLum(rgb) {
		function ch(v) {
			v /= 255;
			return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
		}
		return 0.2126 * ch(rgb[0]) + 0.7152 * ch(rgb[1]) + 0.0722 * ch(rgb[2]);
	}

	function contrast(rgb1, rgb2) {
		var l1 = relLum(rgb1), l2 = relLum(rgb2);
		var hi = Math.max(l1, l2), lo = Math.min(l1, l2);
		return (hi + 0.05) / (lo + 0.05);
	}

	/* 根据底色亮度自动调整文字版强调色，确保浅色/深色模式下都清晰易读 */
	function readableAccentText(rgb, dark) {
		var bg = dark ? [21, 23, 26] : [248, 249, 250];
		var target = dark ? [255, 255, 255] : [16, 20, 24];
		var minRatio = dark ? 4.8 : 4.6;
		var cur = rgb.slice();
		for (var i = 0; i < 16 && contrast(cur, bg) < minRatio; i++) {
			cur = mixRgb(cur, target, 0.14);
		}
		return rgbToHex(cur[0], cur[1], cur[2]);
	}

	function readInitial(name) {
		var attr = root.getAttribute(ATTR_KEYS[name]);
		var hasAttr = root.hasAttribute(ATTR_KEYS[name]);
		var serverVal = normHex(attr || '');
		var canSave = root.getAttribute('data-vt-look-save') === 'yes';
		if (hasAttr && (serverVal || canSave)) {
			lsSet(LS_KEYS[name], serverVal);
			return serverVal;
		}
		return serverVal || lsGet(LS_KEYS[name]);
	}

	var state = {
		bg_light: readInitial('bg_light'),
		bg_dark: readInitial('bg_dark'),
		accent: readInitial('accent')
	};

	function isDark() {
		return root.getAttribute('data-darkmode') === 'true';
	}

	function setVar(name, val) {
		if (val) root.style.setProperty(name, val);
		else root.style.removeProperty(name);
	}

	var bgVer = 0;
	function applyColors() {
		var dark = isDark();
		var bg = dark ? state.bg_dark : state.bg_light;
		var acc = state.accent;

		/* 1. 页面背景色（浅色/深色独立生效） */
		if (bg) {
			var brgb = hexToRgb(bg);
			var railRgb = dark ? mixRgb(brgb, [255, 255, 255], 0.04) : mixRgb(brgb, [255, 255, 255], 0.45);
			var railHex = rgbToHex(railRgb[0], railRgb[1], railRgb[2]);
			setVar('--bg', bg);
			setVar('--bg-rail', railHex);
			setVar('--xos-mob-bg', bg);
			setVar('--xos-mob-bg-rgb', brgb[0] + ', ' + brgb[1] + ', ' + brgb[2]);
			root.setAttribute('data-xos-custom-bg', 'true');
		} else {
			setVar('--bg', '');
			setVar('--bg-rail', '');
			setVar('--xos-mob-bg', '');
			setVar('--xos-mob-bg-rgb', '');
			root.removeAttribute('data-xos-custom-bg');
		}

		/* 2. 主题强调色（全站按钮、菜单高亮、Logo、曲线图联动） */
		if (acc) {
			var argb = hexToRgb(acc);
			var hoverRgb = dark ? mixRgb(argb, [255, 255, 255], 0.14) : mixRgb(argb, [0, 0, 0], 0.10);
			var lineRgb = dark ? mixRgb(argb, [255, 255, 255], 0.08) : mixRgb(argb, [0, 0, 0], 0.12);
			var ink = relLum(argb) > 0.42 ? '#14171a' : '#ffffff';
			var textHex = readableAccentText(argb, dark);

			setVar('--accent', acc);
			setVar('--accent-hover', rgbToHex(hoverRgb[0], hoverRgb[1], hoverRgb[2]));
			setVar('--accent-ink', ink);
			setVar('--accent-text', textHex);
			setVar('--accent-soft', 'rgba(' + argb[0] + ', ' + argb[1] + ', ' + argb[2] + ', ' + (dark ? '.16' : '.12') + ')');
			setVar('--accent-line', dark
				? 'rgba(' + lineRgb[0] + ', ' + lineRgb[1] + ', ' + lineRgb[2] + ', .56)'
				: rgbToHex(lineRgb[0], lineRgb[1], lineRgb[2]));
			setVar('--focus', textHex);
			setVar('--v-chart-1', textHex);
			setVar('--xos-accent-rgb', argb[0] + ', ' + argb[1] + ', ' + argb[2]);
		} else {
			setVar('--accent', '');
			setVar('--accent-hover', '');
			setVar('--accent-ink', '');
			setVar('--accent-text', '');
			setVar('--accent-soft', '');
			setVar('--accent-line', '');
			setVar('--focus', '');
			setVar('--v-chart-1', '');
			setVar('--xos-accent-rgb', '');
		}

		/* 通知状态栏 theme-color 同步模块 */
		root.setAttribute('data-xos-bg-ver', String(++bgVer));
		try { window.dispatchEvent(new CustomEvent('xos:colors')); } catch (e) {}
	}

	/* 首帧立即生效，零闪烁 */
	applyColors();

	/* 监听明暗模式切换 */
	if (typeof MutationObserver === 'function') {
		new MutationObserver(function () {
			applyColors();
			syncUI();
		}).observe(root, { attributes: true, attributeFilter: ['data-darkmode'] });
	}

	/* 跨标签页即时同步 */
	window.addEventListener('storage', function (ev) {
		if (!ev || !ev.key) return;
		var hit = false;
		Object.keys(LS_KEYS).forEach(function (k) {
			if (ev.key === LS_KEYS[k]) {
				state[k] = normHex(ev.newValue || '');
				hit = true;
			}
		});
		if (hit) {
			applyColors();
			syncUI();
		}
	});

	/* =====================================================================
	 * UCI 持久化（复用 Vantage 原生 luci-theme-vantage ACL 写入 vantage_theme）
	 * ===================================================================== */
	var saveTimer = null;
	var rpcReady = null;
	var saveNoteEl = null;

	function getUciRpc() {
		if (rpcReady) return rpcReady;
		if (!window.L || typeof L.require !== 'function') return Promise.resolve(null);
		rpcReady = L.require('rpc').then(function (rpc) {
			return {
				set: rpc.declare({ object: 'uci', method: 'set', params: ['config', 'section', 'values'], reject: true }),
				commit: rpc.declare({ object: 'uci', method: 'commit', params: ['config'], reject: true }),
				revert: rpc.declare({ object: 'uci', method: 'revert', params: ['config'], reject: true })
			};
		}).catch(function () { return null; });
		return rpcReady;
	}

	function flashStatus(msg) {
		if (!saveNoteEl) return;
		saveNoteEl.textContent = msg || '';
		saveNoteEl.hidden = !msg;
	}

	function schedulePersist() {
		Object.keys(LS_KEYS).forEach(function (k) {
			lsSet(LS_KEYS[k], state[k]);
			root.setAttribute(ATTR_KEYS[k], state[k]);
		});

		if (root.getAttribute('data-vt-look-save') !== 'yes') return;

		if (saveTimer) window.clearTimeout(saveTimer);
		saveTimer = window.setTimeout(function () {
			saveTimer = null;
			getUciRpc().then(function (api) {
				if (!api) return;
				var values = {
					bg_light: state.bg_light || 'default',
					bg_dark: state.bg_dark || 'default',
					accent: state.accent || 'default'
				};
				api.revert('vantage_theme')
					.catch(function () {})
					.then(function () { return api.set('vantage_theme', 'appearance', values); })
					.then(function () { return api.commit('vantage_theme'); })
					.then(function () {
						flashStatus(isZh() ? '配色已保存，全设备同步生效' : 'Colors saved for all devices');
						window.setTimeout(function () { flashStatus(''); }, 2200);
					})
					.catch(function () {
						flashStatus(isZh() ? '已保存在当前浏览器' : 'Saved in this browser');
					});
			});
		}, 260);
	}

	function isZh() {
		var lang = root.getAttribute('lang') || '';
		return /^zh/i.test(lang);
	}

	/* =====================================================================
	 * 无缝注入选色盘 UI 到 Vantage 右上角「外观」弹窗（#vt-appearance）
	 * ===================================================================== */
	var uiRefs = null;

	function currentBgKey() {
		return isDark() ? 'bg_dark' : 'bg_light';
	}

	function makeColorFieldset(kind) {
		var fs = document.createElement('fieldset');
		fs.className = 'vt-appear-set xos-color-set';
		fs.setAttribute('data-xos-kind', kind);

		var legend = document.createElement('legend');
		legend.className = 'xos-color-legend';
		var legendTitle = document.createElement('span');
		var legendRight = document.createElement('span');
		legendRight.className = 'xos-color-meta';

		var hexLabel = document.createElement('code');
		hexLabel.className = 'xos-color-hex';

		var resetBtn = document.createElement('button');
		resetBtn.type = 'button';
		resetBtn.className = 'xos-color-reset';
		resetBtn.textContent = isZh() ? '重置' : 'Reset';
		resetBtn.addEventListener('click', function () {
			var key = kind === 'bg' ? currentBgKey() : 'accent';
			state[key] = '';
			applyColors();
			syncUI();
			schedulePersist();
		});

		legendRight.appendChild(hexLabel);
		legendRight.appendChild(resetBtn);
		legend.appendChild(legendTitle);
		legend.appendChild(legendRight);

		var row = document.createElement('div');
		row.className = 'xos-color-row';

		var swatchesBox = document.createElement('div');
		swatchesBox.className = 'xos-swatches';

		/* 原生可视化选色盘按钮（全色谱自由取色） */
		var pickerWrap = document.createElement('label');
		pickerWrap.className = 'xos-picker-btn';
		pickerWrap.title = isZh() ? '打开选色盘自由取色' : 'Open color picker';

		var pickerInput = document.createElement('input');
		pickerInput.type = 'color';
		pickerInput.className = 'xos-picker-input';
		pickerInput.setAttribute('aria-label', pickerWrap.title);

		var pickerDot = document.createElement('span');
		pickerDot.className = 'xos-picker-dot';

		pickerInput.addEventListener('input', function () {
			var key = kind === 'bg' ? currentBgKey() : 'accent';
			var hex = normHex(pickerInput.value);
			if (!hex) return;
			state[key] = hex;
			applyColors();
			syncUI();
		});
		pickerInput.addEventListener('change', function () {
			var key = kind === 'bg' ? currentBgKey() : 'accent';
			var hex = normHex(pickerInput.value);
			if (!hex) return;
			state[key] = hex;
			applyColors();
			syncUI();
			schedulePersist();
		});

		pickerWrap.appendChild(pickerInput);
		pickerWrap.appendChild(pickerDot);

		row.appendChild(swatchesBox);
		row.appendChild(pickerWrap);

		fs.appendChild(legend);
		fs.appendChild(row);

		return {
			el: fs,
			legendTitle: legendTitle,
			hexLabel: hexLabel,
			resetBtn: resetBtn,
			swatchesBox: swatchesBox,
			pickerWrap: pickerWrap,
			pickerInput: pickerInput,
			pickerDot: pickerDot,
			lastPresetKey: null
		};
	}

	function renderSwatches(ref, key) {
		if (ref.lastPresetKey === key) return;
		ref.lastPresetKey = key;
		ref.swatchesBox.textContent = '';
		var list = PRESETS[key] || [];
		list.forEach(function (item) {
			var btn = document.createElement('button');
			btn.type = 'button';
			btn.className = 'xos-swatch' + (item.val === '' ? ' is-default' : '');
			btn.setAttribute('data-val', item.val);
			btn.setAttribute('title', item.label + (item.val ? ' (' + item.val.toUpperCase() + ')' : ''));
			btn.setAttribute('aria-label', btn.title);
			btn.style.setProperty('--sw', item.swatch);
			btn.addEventListener('click', function () {
				state[key] = item.val;
				applyColors();
				syncUI();
				schedulePersist();
			});
			ref.swatchesBox.appendChild(btn);
		});
	}

	function syncOne(ref, kind) {
		var zh = isZh();
		var dark = isDark();
		var key = kind === 'bg' ? currentBgKey() : 'accent';
		var cur = state[key];
		var defHex = kind === 'bg' ? (dark ? '#0d0e10' : '#e9ecef') : '#c8f031';

		ref.legendTitle.textContent = kind === 'bg'
			? (zh ? (dark ? '页面背景（深色）' : '页面背景（浅色）') : (dark ? 'Background (Dark)' : 'Background (Light)'))
			: (zh ? '主题强调色' : 'Accent Color');

		renderSwatches(ref, key);

		var matchedPreset = false;
		var btns = ref.swatchesBox.querySelectorAll('.xos-swatch');
		for (var i = 0; i < btns.length; i++) {
			var v = btns[i].getAttribute('data-val') || '';
			var act = (v === cur);
			if (act) matchedPreset = true;
			btns[i].classList.toggle('is-active', act);
			btns[i].setAttribute('aria-pressed', act ? 'true' : 'false');
		}

		ref.pickerInput.value = cur || defHex;
		ref.pickerWrap.classList.toggle('is-custom', !!cur && !matchedPreset);
		if (cur && !matchedPreset) {
			ref.pickerDot.style.background = cur;
		} else {
			ref.pickerDot.style.background = '';
		}

		ref.hexLabel.textContent = cur ? cur.toUpperCase() : (zh ? '默认' : 'Default');
		ref.resetBtn.hidden = !cur;
	}

	function syncUI() {
		if (!uiRefs) return;
		syncOne(uiRefs.bg, 'bg');
		syncOne(uiRefs.accent, 'accent');
	}

	function adjustDialogHeight(box) {
		if (!box || box.hidden) return;
		window.requestAnimationFrame(function () {
			var top = parseFloat(box.style.top) || box.getBoundingClientRect().top || 56;
			var mobile = window.innerWidth <= 720;
			var rail = mobile ? document.querySelector('.vt-rail') : null;
			var floor = rail ? rail.getBoundingClientRect().top : window.innerHeight;
			var avail = Math.max(220, floor - 8 - top);
			if (box.scrollHeight > avail) {
				box.style.maxHeight = Math.floor(avail) + 'px';
			}
		});
	}

	function injectIntoAppearance(box) {
		if (!box || box.querySelector('.xos-color-set')) {
			if (box && !box.hidden) {
				syncUI();
				adjustDialogHeight(box);
			}
			return;
		}

		var bgRef = makeColorFieldset('bg');
		var accRef = makeColorFieldset('accent');
		saveNoteEl = document.createElement('p');
		saveNoteEl.className = 'xos-color-status';
		saveNoteEl.hidden = true;

		uiRefs = { bg: bgRef, accent: accRef };

		/* 插入在第一组「颜色主题（自动/浅色/深色）」正下方 */
		var firstSet = box.querySelector('.vt-appear-set');
		if (firstSet && firstSet.nextSibling) {
			box.insertBefore(bgRef.el, firstSet.nextSibling);
			box.insertBefore(accRef.el, bgRef.el.nextSibling);
			box.insertBefore(saveNoteEl, accRef.el.nextSibling);
		} else {
			box.appendChild(bgRef.el);
			box.appendChild(accRef.el);
			box.appendChild(saveNoteEl);
		}

		syncUI();
		adjustDialogHeight(box);

		/* 每次重新打开外观弹窗时同步状态并修正最大高度 */
		if (typeof MutationObserver === 'function') {
			new MutationObserver(function () {
				if (!box.hidden) {
					syncUI();
					adjustDialogHeight(box);
				}
			}).observe(box, { attributes: true, attributeFilter: ['hidden'] });
		}
	}

	function watchAppearance() {
		var existing = document.getElementById('vt-appearance');
		if (existing) {
			injectIntoAppearance(existing);
			return;
		}
		if (!document.body || typeof MutationObserver !== 'function') return;
		var mo = new MutationObserver(function () {
			var box = document.getElementById('vt-appearance');
			if (box) {
				injectIntoAppearance(box);
				mo.disconnect();
			}
		});
		mo.observe(document.body, { childList: true, subtree: true });
	}

	if (document.readyState === 'loading') {
		document.addEventListener('DOMContentLoaded', watchAppearance);
	} else {
		watchAppearance();
	}
})();
