#!/bin/sh
# XOS 专属 LuCI「30 天滑动保持登录」独立补丁脚本（幂等、带语法自检与一键还原）
#
# 机制说明：
#   - 登录页新增默认勾选的「保持登录（30天内访问自动续期）」复选框；
#   - 勾选后：rpcd 创建会话并写入 xos_remember/xos_ttl(2592000s)/xos_last，
#     向浏览器下发带 Max-Age=2592000; SameSite=strict; HttpOnly 的持久化 Cookie；
#   - 30 天内任意一次打开/刷新页面：服务端与客户端 Cookie 同步自动续满新的 30 天；
#   - 超过 30 天未访问：服务端自动销毁会话并强制退回登录页；
#   - 不勾选或点击退出登录：完全保持 OpenWrt 原版临时会话与立即注销行为。
#
# 用法：
#   xos-luci-remember.sh            应用补丁（重复执行安全）
#   xos-luci-remember.sh --reapply  还原后重新应用
#   xos-luci-remember.sh --restore  一键还原回 LuCI 原版登录行为

set -e

DISPATCHER="/usr/share/ucode/luci/dispatcher.uc"
VANTAGE_LOGIN="/usr/share/ucode/luci/template/themes/vantage/sysauth.ut"
GLASS_LOGIN="/usr/share/ucode/luci/template/themes/glass/sysauth.ut"
DEFAULT_TTL="${XOS_REMEMBER_TTL:-2592000}"

patch_dispatcher() {
	[ -f "$DISPATCHER" ] || return 0
	[ -f "${DISPATCHER}.xos-orig" ] || cp -p "$DISPATCHER" "${DISPATCHER}.xos-orig"

	if grep -q "xos_remember" "$DISPATCHER"; then
		return 0
	fi

	ucode - "$DISPATCHER" "$DEFAULT_TTL" <<'EOF'
import * as fs from 'fs';

const path = ARGV[0];
const ttl = +ARGV[1] || 2592000;
let src = fs.readfile(path);
if (!src) {
	warn(`Cannot read ${path}\n`);
	exit(1);
}

const steps = [
	// 1. session_retrieve: 校验 30 天滑动过期 + 自动双端续期（服务端 xos_last + 客户端 Set-Cookie，5 分钟节流）
	[
		`\t\t// uci:set_session_id(sid)\n\t\treturn {\n\t\t\tsid,\n\t\t\tdata: sdat.values,\n\t\t\tacls: length(sacl) ? sacl : {}\n\t\t};`,
		`\t\tif (sdat.values.xos_remember) {\n` +
		`\t\t\tlet now = time(), rttl = +sdat.values.xos_ttl || ${ttl}, last = +sdat.values.xos_last || 0;\n` +
		`\t\t\tif (last > 0 && (now - last) > rttl) {\n` +
		`\t\t\t\tubus.call("session", "destroy", { ubus_rpc_session: sid });\n` +
		`\t\t\t\treturn null;\n` +
		`\t\t\t}\n` +
		`\t\t\tif (now - last >= 300) {\n` +
		`\t\t\t\tubus.call("session", "set", { ubus_rpc_session: sid, values: { xos_last: now } });\n` +
		`\t\t\t\tsdat.values.xos_last = now;\n` +
		`\t\t\t\tlet cname = (http.getenv('HTTPS') == 'on') ? 'sysauth_https' : 'sysauth_http',\n` +
		`\t\t\t\t    csec = (http.getenv('HTTPS') == 'on') ? '; secure' : '',\n` +
		`\t\t\t\t    cpath = (http.getenv('SCRIPT_NAME') ?? '') + '/';\n` +
		`\t\t\t\thttp.header('Set-Cookie', \`\${cname}=\${sid}; path=\${cpath}; Max-Age=\${rttl}; SameSite=strict; HttpOnly\${csec}\`);\n` +
		`\t\t\t}\n` +
		`\t\t}\n` +
		`\t\t// uci:set_session_id(sid)\n\t\treturn {\n\t\t\tsid,\n\t\t\tdata: sdat.values,\n\t\t\tacls: length(sacl) ? sacl : {}\n\t\t};`
	],
	// 2. session_setup: 读取 luci_remember，勾选时建长效会话并记录 xos_remember/xos_ttl/xos_last
	[
		`\tlet timeout = uci.get('luci', 'sauth', 'sessiontime');\n\tlet login = ubus.call("session", "login", {\n\t\tusername: user,\n\t\tpassword: pass,\n\t\ttimeout:  timeout ? +timeout : null\n\t});\n\n\topenlog('dispatcher.uc');\n\tif (type(login?.ubus_rpc_session) == 'string') {\n\t\tubus.call("session", "set", {\n\t\t\tubus_rpc_session: login.ubus_rpc_session,\n\t\t\tvalues: { token: randomid(16) }\n\t\t});`,
		`\tlet remember = (http.formvalue('luci_remember') == '1');\n` +
		`\tlet timeout = uci.get('luci', 'sauth', 'sessiontime');\n` +
		`\tlet login = ubus.call("session", "login", {\n` +
		`\t\tusername: user,\n` +
		`\t\tpassword: pass,\n` +
		`\t\ttimeout:  remember ? 0 : (timeout ? +timeout : null)\n` +
		`\t});\n\n` +
		`\topenlog('dispatcher.uc');\n` +
		`\tif (type(login?.ubus_rpc_session) == 'string') {\n` +
		`\t\tlet vals = { token: randomid(16) };\n` +
		`\t\tif (remember) {\n` +
		`\t\t\tvals.xos_remember = 1;\n` +
		`\t\t\tvals.xos_ttl = ${ttl};\n` +
		`\t\t\tvals.xos_last = time();\n` +
		`\t\t}\n` +
		`\t\tubus.call("session", "set", {\n` +
		`\t\t\tubus_rpc_session: login.ubus_rpc_session,\n` +
		`\t\t\tvalues: vals\n` +
		`\t\t});`
	],
	// 3. 登录成功下发 Cookie：勾选时附带 Max-Age，未勾选保持原版临时会话 Cookie
	[
		`\t\t\t\tlet cookie_name = (http.getenv('HTTPS') == 'on') ? 'sysauth_https' : 'sysauth_http',\n\t\t\t\t    cookie_secure = (http.getenv('HTTPS') == 'on') ? '; secure' : '';\n\n\t\t\t\thttp.header('Set-Cookie', \`\${cookie_name}=\${session.sid}; path=\${build_url()}; SameSite=strict; HttpOnly\${cookie_secure}\`);`,
		`\t\t\t\tlet cookie_name = (http.getenv('HTTPS') == 'on') ? 'sysauth_https' : 'sysauth_http',\n` +
		`\t\t\t\t    cookie_secure = (http.getenv('HTTPS') == 'on') ? '; secure' : '',\n` +
		`\t\t\t\t    cookie_age = session.data?.xos_remember ? \`; Max-Age=\${+session.data.xos_ttl || ${ttl}}\` : '';\n\n` +
		`\t\t\t\thttp.header('Set-Cookie', \`\${cookie_name}=\${session.sid}; path=\${build_url()}\${cookie_age}; SameSite=strict; HttpOnly\${cookie_secure}\`);`
	]
];

for (let i = 0; i < length(steps); i++) {
	let target = steps[i][0], repl = steps[i][1];
	if (index(src, target) < 0) {
		warn(`[XOS-Remember] dispatcher.uc anchor #${i + 1} not found, skipping.\n`);
		exit(2);
	}
	src = replace(src, target, repl, 1);
}

fs.writefile(path, src);
EOF

	# 语法自检：编译加载不通过立刻回滚，确保绝不阻断后台登录
	if ! ucode -L /usr/share/ucode -e 'import * as d from "luci.dispatcher";' >/dev/null 2>&1; then
		echo "[XOS-Remember] dispatcher.uc 语法校验失败，已自动回滚原版！" >&2
		cp -p "${DISPATCHER}.xos-orig" "$DISPATCHER"
		exit 1
	fi
}

patch_templates() {
	# Vantage 登录页添加「保持登录（30天内访问自动续期）」复选框（默认勾选）
	if [ -f "$VANTAGE_LOGIN" ] && ! grep -q "xos-remember-field" "$VANTAGE_LOGIN"; then
		ucode - "$VANTAGE_LOGIN" <<'EOF'
import * as fs from 'fs';
const p = ARGV[0];
let s = fs.readfile(p);
const anchor = '\t\t\t<button type="submit" class="btn cbi-button cbi-button-apply vt-login-submit">';
const snippet =
	'\t\t\t<!-- xos-remember-field -->\n' +
	'\t\t\t<label class="vt-remember" style="display:flex;align-items:center;gap:8px;font-size:var(--fs-sm);color:var(--text-2);cursor:pointer;user-select:none;margin:-4px 0 -2px;">\n' +
	'\t\t\t\t<input type="checkbox" name="luci_remember" value="1" checked style="width:15px;height:15px;margin:0;accent-color:var(--accent);cursor:pointer;">\n' +
	'\t\t\t\t<span>{{ entityencode((dispatcher.lang && index(dispatcher.lang, \'zh\') == 0) ? \'保持登录（30天内访问自动续期）\' : \'Keep me logged in (30-day sliding)\', true) }}</span>\n' +
	'\t\t\t</label>\n' +
	'\t\t\t<!-- xos-remember-field-end -->\n';
if (s && index(s, anchor) >= 0) {
	fs.writefile(p, replace(s, anchor, snippet + anchor, 1));
}
EOF
	fi

	# Glass 备用登录页同步兼容
	if [ -f "$GLASS_LOGIN" ] && ! grep -q "xos-remember-field" "$GLASS_LOGIN"; then
		ucode - "$GLASS_LOGIN" <<'EOF'
import * as fs from 'fs';
const p = ARGV[0];
let s = fs.readfile(p);
const anchor = '      <input type="submit" class="login-btn"';
const snippet =
	'      <!-- xos-remember-field -->\n' +
	'      <label style="display:flex;align-items:center;gap:8px;font-size:13px;opacity:.85;margin:4px 0 12px;cursor:pointer;user-select:none;">\n' +
	'        <input type="checkbox" name="luci_remember" value="1" checked style="width:15px;height:15px;margin:0;cursor:pointer;">\n' +
	'        <span>{{ (dispatcher.lang && index(dispatcher.lang, \'zh\') == 0) ? \'保持登录（30天内访问自动续期）\' : \'Keep me logged in (30-day sliding)\' }}</span>\n' +
	'      </label>\n' +
	'      <!-- xos-remember-field-end -->\n';
if (s && index(s, anchor) >= 0) {
	fs.writefile(p, replace(s, anchor, snippet + anchor, 1));
}
EOF
	fi
}

do_restore() {
	if [ -f "${DISPATCHER}.xos-orig" ]; then
		cp -p "${DISPATCHER}.xos-orig" "$DISPATCHER"
	fi
	for f in "$VANTAGE_LOGIN" "$GLASS_LOGIN"; do
		if [ -f "$f" ] && grep -q "xos-remember-field" "$f"; then
			sed -i '/<!-- xos-remember-field -->/,/<!-- xos-remember-field-end -->/d' "$f"
		fi
	done
	echo "[XOS-Remember] 已还原为 LuCI 原版登录会话机制。"
}

do_apply() {
	patch_dispatcher
	patch_templates
	echo "[XOS-Remember] 30 天滑动保持登录补丁应用完成。"
}

case "${1:-}" in
	--restore)
		do_restore
		;;
	--reapply)
		do_restore
		do_apply
		;;
	"")
		do_apply
		;;
	*)
		echo "用法: $0 [--reapply | --restore]" >&2
		exit 1
		;;
esac
