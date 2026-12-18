#!/bin/sh
# XOS 节点测速（xos-speedtest）独立热安装 / 热卸载管理脚本
# 用法：
#   xos-speedtest-install.sh              安装并启动（幂等）
#   xos-speedtest-install.sh --reapply    重新部署文件并重启服务
#   xos-speedtest-install.sh --restore    无损卸载（保留 /etc/xos-speedtest 历史数据）
#   xos-speedtest-install.sh --purge      彻底卸载并删除历史数据
#   xos-speedtest-install.sh --status     查看运行与安装状态

set -eu

BASE_DIR="/usr/libexec/xos/speedtest"
BIN_PATH="$BASE_DIR/xos-speedtestd"
DATA_DIR="/etc/xos-speedtest"
RUN_DIR="/tmp/xos-speedtest"
INIT_DST="/etc/init.d/xos-speedtest"
MENU_DST="/usr/share/luci/menu.d/luci-app-xos-speedtest.json"
ACL_DST="/usr/share/rpcd/acl.d/luci-app-xos-speedtest.json"
RPCD_DST="/usr/libexec/rpcd/luci.xos_speedtest"
VIEW_DIR="/www/luci-static/resources/view/xos-speedtest"
SYSUPGRADE_CONF="/etc/sysupgrade.conf"

log() {
	printf '[xos-speedtest] %s\n' "$*"
}

refresh_luci() {
	rm -rf /tmp/luci-indexcache* /tmp/luci-modulecache/* 2>/dev/null || true
	/etc/init.d/rpcd restart >/dev/null 2>&1 || true
}

register_sysupgrade() {
	if [ -f "$SYSUPGRADE_CONF" ]; then
		grep -qxF "$DATA_DIR" "$SYSUPGRADE_CONF" || printf '\n%s\n' "$DATA_DIR" >> "$SYSUPGRADE_CONF"
		grep -qxF "$BASE_DIR" "$SYSUPGRADE_CONF" || printf '%s\n' "$BASE_DIR" >> "$SYSUPGRADE_CONF"
	fi
}

unregister_sysupgrade() {
	if [ -f "$SYSUPGRADE_CONF" ]; then
		sed -i "\|^${DATA_DIR}\$|d" "$SYSUPGRADE_CONF" 2>/dev/null || true
		sed -i "\|^${BASE_DIR}\$|d" "$SYSUPGRADE_CONF" 2>/dev/null || true
	fi
}

do_install() {
	if [ ! -x "$BIN_PATH" ]; then
		log "ERROR: 未找到可执行二进制 $BIN_PATH"
		exit 1
	fi

	mkdir -p "$DATA_DIR" "$RUN_DIR" "$VIEW_DIR" \
		/usr/share/luci/menu.d \
		/usr/share/rpcd/acl.d \
		/usr/libexec/rpcd

	chmod 700 "$DATA_DIR"
	chmod 755 "$RUN_DIR"

	cp -f "$BASE_DIR/procd/xos-speedtest.init" "$INIT_DST"
	chmod 755 "$INIT_DST"

	cp -f "$BASE_DIR/luci/menu.d/luci-app-xos-speedtest.json" "$MENU_DST"
	chmod 644 "$MENU_DST"

	cp -f "$BASE_DIR/luci/rpcd/acl.d/luci-app-xos-speedtest.json" "$ACL_DST"
	chmod 644 "$ACL_DST"

	cp -f "$BASE_DIR/luci/rpcd/luci.xos_speedtest" "$RPCD_DST"
	chmod 755 "$RPCD_DST"

	cp -f "$BASE_DIR/luci/view/xos-speedtest/index.js" "$VIEW_DIR/index.js"
	cp -f "$BASE_DIR/luci/view/xos-speedtest/style.css" "$VIEW_DIR/style.css"
	chmod 644 "$VIEW_DIR/index.js" "$VIEW_DIR/style.css"

	register_sysupgrade

	if [ ! -f "$DATA_DIR/disabled" ]; then
		"$INIT_DST" enable >/dev/null 2>&1 || true
		"$INIT_DST" restart >/dev/null 2>&1 || true
	else
		log "检测到总开关处于关闭状态，保持服务停用（可在网页中随时开启）"
	fi

	refresh_luci
	log "安装/更新完成！请在 LuCI「服务 → 节点测速」查看。"
}

do_restore() {
	purge="${1:-0}"
	if [ -x "$INIT_DST" ]; then
		"$INIT_DST" stop >/dev/null 2>&1 || true
		"$INIT_DST" disable >/dev/null 2>&1 || true
	fi
	rm -f "$INIT_DST" "$MENU_DST" "$ACL_DST" "$RPCD_DST" /var/run/xos-speedtest.sock
	rm -rf "$VIEW_DIR" "$RUN_DIR"
	if [ "$purge" = "1" ]; then
		rm -rf "$DATA_DIR"
		unregister_sysupgrade
		log "已彻底卸载并清理所有历史数据。"
	else
		log "已无损卸载菜单与后台服务（保留历史数据于 $DATA_DIR，如需清空请加 --purge）。"
	fi
	refresh_luci
}

do_status() {
	printf '二进制存在: %s\n' "$([ -x "$BIN_PATH" ] && echo yes || echo no)"
	printf '服务总开关: %s\n' "$([ -f "$DATA_DIR/disabled" ] && echo OFF || echo ON)"
	printf '守护进程PID: %s\n' "$(pidof xos-speedtestd 2>/dev/null || echo stopped)"
	printf 'Unix Socket: %s\n' "$([ -S /var/run/xos-speedtest.sock ] && echo ready || echo absent)"
	printf 'LuCI 菜单: %s\n' "$([ -f "$MENU_DST" ] && echo installed || echo absent)"
}

case "${1:-}" in
	""|--install)
		do_install
		;;
	--reapply)
		do_restore 0
		do_install
		;;
	--restore|--uninstall)
		do_restore 0
		;;
	--purge)
		do_restore 1
		;;
	--status)
		do_status
		;;
	*)
		printf '用法: %s [--reapply|--restore|--purge|--status]\n' "$0"
		exit 1
		;;
esac
