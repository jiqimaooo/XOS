'use strict';
/* XOS 移动端状态栏同色同步 + 顶栏羽化切换 + 弹层防穿透锁滚 + 液态玻璃悬浮底栏控制器 */
(function () {
	var root = document.documentElement;

	/* =====================================================================
	 * 0. 同步 iOS/浏览器状态栏 theme-color 与当前深浅色画布起手色（0 色差融合）
	 * ===================================================================== */
	function syncThemeColor() {
		var dark = root.getAttribute('data-darkmode') === 'true';
		var customBg = root.style.getPropertyValue('--xos-mob-bg').trim();
		var col = customBg || (dark ? '#0d1016' : '#eef2f8');
		var metas = document.querySelectorAll('meta[name="theme-color"]');
		if (metas.length) {
			metas[0].removeAttribute('media');
			metas[0].setAttribute('content', col);
			for (var i = 1; i < metas.length; i++) metas[i].remove();
		} else if (document.head) {
			var m = document.createElement('meta');
			m.name = 'theme-color';
			m.content = col;
			document.head.appendChild(m);
		}
	}
	syncThemeColor();
	if (typeof MutationObserver === 'function') {
		new MutationObserver(syncThemeColor).observe(root, { attributes: true, attributeFilter: ['data-darkmode', 'data-xos-bg-ver'] });
	}
	window.addEventListener('xos:colors', syncThemeColor);

	/* 顶栏滚动态切换：顶部全透明融合，滚动超过 8px 时浮现向下羽化渐隐毛玻璃 */
	var topScrolled = false;
	function syncTopbar() {
		var s = (window.scrollY || 0) > 8;
		if (s === topScrolled) return;
		topScrolled = s;
		if (s) root.setAttribute('data-xos-scrolled', 'true');
		else root.removeAttribute('data-xos-scrolled');
	}
	syncTopbar();

	/* =====================================================================
	 * 1. 二级菜单弹层（#vt-flyout）背景锁滚与 iOS 触摸防穿透拦截（全移动端生效）
	 * ===================================================================== */
	var flyOpen = false;
	var touchX = 0;
	var touchY = 0;
	var touchList = null;
	var touchRail = false;

	function syncFlyoutState() {
		var fly = document.getElementById('vt-flyout');
		var open = !!(fly && !fly.hidden && window.innerWidth <= 720);
		if (open === flyOpen) return;
		flyOpen = open;
		if (open) {
			root.setAttribute('data-xos-flyout', 'open');
			root.removeAttribute('data-xos-dock');
			/* 打开时若当前选中项在长列表中靠下，自动滚入可视区；否则回到顶部 */
			window.requestAnimationFrame(function () {
				var list = fly.querySelector('.vt-fly-list');
				if (!list) return;
				var cur = list.querySelector('[aria-current]');
				if (cur && typeof cur.scrollIntoView === 'function') {
					try { cur.scrollIntoView({ block: 'nearest' }); } catch (e) {}
				} else {
					list.scrollTop = 0;
				}
			});
		} else {
			root.removeAttribute('data-xos-flyout');
		}
	}

	function attachFlyoutObserver() {
		var fly = document.getElementById('vt-flyout');
		if (!fly || typeof MutationObserver !== 'function') return;
		var obs = new MutationObserver(syncFlyoutState);
		obs.observe(fly, { attributes: true, attributeFilter: ['hidden', 'class'] });
		syncFlyoutState();
	}

	document.addEventListener('touchstart', function (ev) {
		if (!flyOpen || !ev.touches || ev.touches.length !== 1) return;
		touchX = ev.touches[0].clientX;
		touchY = ev.touches[0].clientY;
		var target = ev.target;
		touchList = target && target.closest ? target.closest('#vt-flyout .vt-fly-list') : null;
		touchRail = !!(target && target.closest && target.closest('#vt-rail-list'));
	}, { passive: true });

	document.addEventListener('touchmove', function (ev) {
		if (!flyOpen || !ev.touches || ev.touches.length !== 1) return;
		var curX = ev.touches[0].clientX;
		var curY = ev.touches[0].clientY;
		var dx = curX - touchX;
		var dy = curY - touchY;

		/* 允许底栏在弹层打开时横向滑动切换其他分类 */
		if (touchRail && Math.abs(dx) >= Math.abs(dy)) {
			touchX = curX;
			touchY = curY;
			return;
		}

		/* 手指不在弹层可滚动列表内：直接阻断，禁止背景页面穿透滚动 */
		if (!touchList) {
			ev.preventDefault();
			return;
		}

		/* 内容未超出高度：无需滚动，直接阻断防穿透 */
		var scrollable = touchList.scrollHeight > touchList.clientHeight + 1;
		if (!scrollable) {
			ev.preventDefault();
			return;
		}

		/* 到顶继续下拉或到底继续上推时阻断，防止 iOS 橡皮筋穿透到背景页面 */
		var atTop = touchList.scrollTop <= 0;
		var atBottom = touchList.scrollTop + touchList.clientHeight >= touchList.scrollHeight - 1;
		if ((atTop && dy > 0) || (atBottom && dy < 0)) {
			ev.preventDefault();
			return;
		}

		touchX = curX;
		touchY = curY;
	}, { passive: false });

	document.addEventListener('touchend', function () {
		touchList = null;
		touchRail = false;
	}, { passive: true });

	if (document.readyState === 'loading') {
		document.addEventListener('DOMContentLoaded', attachFlyoutObserver);
	} else {
		attachFlyoutObserver();
	}

	/* =====================================================================
	 * 2. 全移动端（≤ 720px）液态玻璃底栏滚动自动隐藏/浮现
	 * ===================================================================== */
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
		if (flyOpen) return true;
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
		syncTopbar();
		if (window.innerWidth > 720 || overlayOpen()) {
			accum = 0;
			setHidden(false);
			lastY = window.scrollY || 0;
			return;
		}
		var y = window.scrollY || 0;
		var maxY = Math.max(0, (root.scrollHeight || 0) - window.innerHeight);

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
		syncFlyoutState();
		if (window.innerWidth > 720) setHidden(false);
	}, { passive: true });

	document.addEventListener('click', function (ev) {
		if (ev.target && ev.target.closest && ev.target.closest('#vt-rail')) {
			accum = 0;
			setHidden(false);
		}
	}, true);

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
