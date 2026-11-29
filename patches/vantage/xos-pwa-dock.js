'use strict';
/* XOS PWA Standalone 液态玻璃底栏滚动自动隐藏/浮现控制器 */
(function () {
	var root = document.documentElement;
	var isStandalone = (window.navigator && window.navigator.standalone === true) ||
		(window.matchMedia && window.matchMedia('(display-mode: standalone)').matches);
	if (!isStandalone) return;

	root.setAttribute('data-xos-standalone', 'true');

	var hidden = false;
	var lastY = window.scrollY || 0;
	var accum = 0;

	function setHidden(v) {
		if (hidden === v) return;
		hidden = v;
		if (v) root.setAttribute('data-xos-dock', 'hidden');
		else root.removeAttribute('data-xos-dock');
	}

	function overlayOpen() {
		var fly = document.getElementById('vt-flyout');
		if (fly && !fly.hidden) return true;
		var scrim = document.getElementById('vt-scrim');
		if (scrim && !scrim.hidden) return true;
		if (document.querySelector('.vt-drawer-open')) return true;
		var modal = document.getElementById('modal_overlay');
		if (modal && modal.classList.contains('active')) return true;
		return false;
	}

	function onScroll() {
		if (window.innerWidth > 720 || overlayOpen()) {
			accum = 0;
			setHidden(false);
			lastY = window.scrollY || 0;
			return;
		}
		var y = window.scrollY || 0;
		var doc = document.documentElement;
		var maxY = Math.max(0, (doc.scrollHeight || 0) - window.innerHeight);

		/* 顶部区间常驻显示，同时过滤 iOS 顶/底橡皮筋回弹 */
		if (y <= 16) {
			accum = 0;
			setHidden(false);
			lastY = y;
			return;
		}
		if (maxY > 0 && y >= maxY - 8) {
			lastY = y;
			return;
		}

		var dy = y - lastY;
		if (Math.abs(dy) < 1) return;
		if ((dy > 0 && accum < 0) || (dy < 0 && accum > 0)) accum = 0;
		accum += dy;

		if (accum > 18 && !hidden) {
			setHidden(true);
			accum = 0;
		} else if (accum < -12 && hidden) {
			setHidden(false);
			accum = 0;
		}
		lastY = y;
	}

	window.addEventListener('scroll', onScroll, { passive: true });
	window.addEventListener('resize', function () {
		if (window.innerWidth > 720) setHidden(false);
	}, { passive: true });

	/* 点击底栏或菜单打开时立刻保持可见 */
	document.addEventListener('click', function (ev) {
		if (ev.target && ev.target.closest && ev.target.closest('#vt-rail')) {
			accum = 0;
			setHidden(false);
		}
	}, true);

	/* 菜单渲染完成后，把当前激活项平滑滚动到胶囊可见区 */
	function centerActive() {
		var act = document.querySelector('#vt-rail-list .vt-rail-item.is-active');
		if (act && typeof act.scrollIntoView === 'function') {
			try { act.scrollIntoView({ inline: 'center', block: 'nearest', behavior: 'instant' }); } catch (e) {}
		}
	}
	var list = document.getElementById('vt-rail-list');
	if (list && typeof MutationObserver === 'function') {
		var mo = new MutationObserver(function () {
			if (list.children.length) {
				centerActive();
				mo.disconnect();
			}
		});
		mo.observe(list, { childList: true });
	}
	window.addEventListener('load', centerActive);
})();
