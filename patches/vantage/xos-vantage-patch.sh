#!/bin/sh
# XOS 专属 Vantage 主题与概览页独立补丁脚本（幂等、支持一键还原）
# 用法：
#   xos-vantage-patch.sh            应用全部 XOS UI 定制补丁（重复执行安全）
#   xos-vantage-patch.sh --reapply  还原为原版后重新应用全部补丁
#   xos-vantage-patch.sh --restore  一键还原回 Vantage 原版文件

set -e

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
CSS_PATCH="${SCRIPT_DIR}/mobile-overrides.css"
DOCK_CSS_PATCH="${SCRIPT_DIR}/pwa-dock.css"
DOCK_JS_SRC="${SCRIPT_DIR}/xos-pwa-dock.js"
COLOR_JS_SRC="${SCRIPT_DIR}/xos-theme-color.js"

OVERVIEW_JS="/www/luci-static/resources/view/vantage/overview.js"
APP_CSS="/www/luci-static/resources/vantage/app.css"
VANTAGE_CSS="/www/luci-static/vantage/vantage.css"
DOCK_JS_DST="/www/luci-static/vantage/xos-pwa-dock.js"
COLOR_JS_DST="/www/luci-static/vantage/xos-theme-color.js"
LOGO_SVG="/www/luci-static/vantage/logo.svg"
VANTAGE_TPLS="/usr/share/ucode/luci/template/themes/vantage/header.ut /usr/share/ucode/luci/template/themes/vantage/sysauth.ut"
GLASS_TPLS="/usr/share/ucode/luci/template/themes/glass/header.ut /usr/share/ucode/luci/template/themes/glass/sysauth.ut"

backup_once() {
	file="$1"
	[ -f "$file" ] || return 0
	if [ ! -f "${file}.xos-orig" ]; then
		if [ -f "${file}.bak" ]; then
			cp -p "${file}.bak" "${file}.xos-orig"
		else
			cp -p "$file" "${file}.xos-orig"
		fi
	fi
}

restore_one() {
	file="$1"
	if [ -f "${file}.xos-orig" ]; then
		cp -p "${file}.xos-orig" "$file"
	elif [ -f "${file}.bak" ]; then
		cp -p "${file}.bak" "$file"
	fi
}

do_restore() {
	restore_one "$OVERVIEW_JS"
	restore_one "$APP_CSS"
	restore_one "$VANTAGE_CSS"
	restore_one "$LOGO_SVG"
	rm -f "$DOCK_JS_DST" "$COLOR_JS_DST"
	for f in $VANTAGE_TPLS $GLASS_TPLS; do
		restore_one "$f"
	done
	echo "[XOS-Vantage] 已还原为原版 Vantage 文件。"
}

do_apply() {
	# 1. XOS 品牌 X 图标与 iOS 主屏幕高清白底图标
	if [ -f "$LOGO_SVG" ]; then
		backup_once "$LOGO_SVG"
		cat <<'EOF' > "$LOGO_SVG"
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32" width="32" height="32"><rect x="1" y="1" width="30" height="30" rx="7" fill="#16181b" stroke="#3a3e44"/><path d="M10 10 22 22" fill="none" stroke="#e7e9ec" stroke-width="2.6" stroke-linecap="round"/><path d="M10 22 22 10" fill="none" stroke="#c8f031" stroke-width="2.6" stroke-linecap="round"/><circle cx="22" cy="10" r="1.9" fill="#c8f031"/></svg>
EOF
	fi

	for f in $VANTAGE_TPLS; do
		if [ -f "$f" ]; then
			backup_once "$f"
			sed -i \
				-e 's|d="M9 10.5 16 22"|d="M10 10 22 22"|g' \
				-e 's|d="M16 22 23 10.5"|d="M10 22 22 10"|g' \
				-e 's|cx="23" cy="10.5"|cx="22" cy="10"|g' \
				-e 's|<link rel="icon" href="{{ media }}/logo.svg" type="image/svg+xml">|<link rel="icon" href="{{ media }}/logo.svg?v=xos" type="image/svg+xml"><link rel="icon" type="image/png" sizes="180x180" href="{{ media }}/xos-icon.png?v=xos2"><link rel="apple-touch-icon" sizes="180x180" href="{{ media }}/apple-touch-icon-xos.png?v=xos2">|g' \
				"$f"
			if ! grep -q "apple-mobile-web-app-capable" "$f"; then
				sed -i 's@<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">@<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover"><meta name="apple-mobile-web-app-capable" content="yes"><meta name="mobile-web-app-capable" content="yes"><meta name="apple-mobile-web-app-title" content="XOS"><meta name="apple-mobile-web-app-status-bar-style" content="default"><meta name="theme-color" media="(prefers-color-scheme: light)" content="#eef2f8"><meta name="theme-color" media="(prefers-color-scheme: dark)" content="#0d1016"><link rel="manifest" href="{{ media }}/manifest-xos.json?v=xos2">@g' "$f"
			fi
		fi
	done

	# 在 header.ut 与 sysauth.ut 注入自定义配色 UCI 读取与首帧零闪烁脚本，并升级缓存尾标
	if [ -f /usr/share/ucode/luci/template/themes/vantage/header.ut ] && ! grep -q "xos-theme-color.js" /usr/share/ucode/luci/template/themes/vantage/header.ut; then
		sed -i \
			-e "s@const look_brand = look('brand', \[ 'none', 'hostname', 'model' \]);@const look_brand = look('brand', [ 'none', 'hostname', 'model' ]); const look_hex = opt => { const v = authed ? uci.get('vantage_theme', 'appearance', opt) : null; return (type(v) == 'string' \&\& match(v, /^#[0-9a-fA-F]{6}$/)) ? v : ''; }; const look_bg_light = look_hex('bg_light'), look_bg_dark = look_hex('bg_dark'), look_accent = look_hex('accent');@g" \
			-e 's@data-vt-look-save="{{ look_save }}">@data-vt-look-save="{{ look_save }}" data-vt-look-bg-light="{{ look_bg_light }}" data-vt-look-bg-dark="{{ look_bg_dark }}" data-vt-look-accent="{{ look_accent }}">@g' \
			-e 's@<link rel="stylesheet" href="{{ media }}/vantage\.css@<script src="{{ media }}/xos-theme-color.js?v=xos1"></script><script defer src="{{ media }}/xos-pwa-dock.js?v=xos5"></script><link rel="stylesheet" href="{{ media }}/vantage.css@g' \
			-e 's@vantage\.css?v=\([^"&]*\)"@vantage.css?v=\1\&xos=6"@g' \
			/usr/share/ucode/luci/template/themes/vantage/header.ut
	fi
	if [ -f /usr/share/ucode/luci/template/themes/vantage/sysauth.ut ] && ! grep -q "xos-theme-color.js" /usr/share/ucode/luci/template/themes/vantage/sysauth.ut; then
		sed -i \
			-e "s@const look_unfocused = look('unfocused', \[ 'still', 'moving' \]);@const look_unfocused = look('unfocused', [ 'still', 'moving' ]); const look_hex = opt => { const v = uci.get('vantage_theme', 'appearance', opt); return (type(v) == 'string' \&\& match(v, /^#[0-9a-fA-F]{6}$/)) ? v : ''; }; const look_bg_light = look_hex('bg_light'), look_bg_dark = look_hex('bg_dark'), look_accent = look_hex('accent');@g" \
			-e 's@data-vt-look-unfocused="{{ look_unfocused }}">@data-vt-look-unfocused="{{ look_unfocused }}" data-vt-look-bg-light="{{ look_bg_light }}" data-vt-look-bg-dark="{{ look_bg_dark }}" data-vt-look-accent="{{ look_accent }}">@g' \
			-e 's@<link rel="stylesheet" href="{{ media }}/vantage\.css@<script src="{{ media }}/xos-theme-color.js?v=xos1"></script><link rel="stylesheet" href="{{ media }}/vantage.css@g' \
			-e 's@vantage\.css?v=\([^"&]*\)"@vantage.css?v=\1\&xos=6"@g' \
			/usr/share/ucode/luci/template/themes/vantage/sysauth.ut
	fi

	for f in $GLASS_TPLS; do
		if [ -f "$f" ] && ! grep -q "apple-touch-icon" "$f"; then
			backup_once "$f"
			sed -i 's|<link rel="icon" href="{{ media }}/img/glass-logo.svg" type="image/svg+xml">|<link rel="icon" href="{{ media }}/img/glass-logo.svg" type="image/svg+xml">\n  <link rel="apple-touch-icon" sizes="180x180" href="/apple-touch-icon.png?v=xos2">|g' "$f"
		fi
	done

	# 2. overview.js 增量功能补丁
	if [ -f "$OVERVIEW_JS" ]; then
		backup_once "$OVERVIEW_JS"

		# 2.0 刷新仪表盘 app.css 拉取缓存尾标
		if ! grep -q "xos=4" "$OVERVIEW_JS"; then
			sed -i "s#L\.resource('vantage/app\.css')+'?v='+L\.env\.resource_version#L.resource('vantage/app.css')+'?v='+L.env.resource_version+'\&xos=4'#g" "$OVERVIEW_JS"
		fi

		# 2a. 移动端客户端一键按实时网速排序（无边框纯文字加箭头，默认按实时网速降序）
		if ! grep -q "sortQuick" "$OVERVIEW_JS"; then
			sed -i -f - "$OVERVIEW_JS" <<'EOF'
s#var SORT_KEY='vantage\.sort\.v1';var SORT_COLS={wifi:\['name','signal','ssid','rate','live','exp','time'\],wired:\['name','link','net','live','seen'\]};function readSorts(){var out={wifi:{key:'name',dir:1},wired:{key:'name',dir:1}},#var SORT_KEY='vantage.sort.v2';var SORT_COLS={wifi:['name','signal','ssid','rate','live','exp','time'],wired:['name','link','net','live','seen']};function readSorts(){var out={wifi:{key:'live',dir:-1},wired:{key:'live',dir:-1}},#g
s#el\.count=E('span',{'class':'vt-count vt-tn'});#el.sortQuick=E('button',{'type':'button','class':'vt-sort','style':'height:auto;padding:2px 4px;margin:0;border:0;background:transparent;box-shadow:none;min-width:0;font-size:12px;letter-spacing:0;text-transform:none;white-space:nowrap;cursor:pointer;','title':_('Sort by live speed or name'),'click':function(){var so=self.ui.sorts[self.ui.kind];self.setSort(so.key==='live'?'name':'live');}});el.count=E('span',{'class':'vt-count vt-tn'});#g
s#tileHead('users',_('Clients'),\[el\.kinds,el\.count\])#tileHead('users',_('Clients'),[el.kinds,el.sortQuick,el.count])#g
s#var headSig=off?'offline':ui\.kind+' '+so\.key+' '+so\.dir;#if(el.sortQuick){el.sortQuick.hidden=off;if(!off){var sl=so.key==='live'?_('Live'):so.key==='name'?_('Device'):so.key;txt(el.sortQuick,sl+' '+(so.dir>0?'↑':'↓'));el.sortQuick.style.color=so.key==='live'?'var(--vt-accent-text)':'var(--vt-text-2)';}}var headSig=off?'offline':ui.kind+' '+so.key+' '+so.dir;#g
EOF
		fi

		# 2b. 移动端「网络路径」三段从左到右横向精简拓扑与分叉连线适配
		if ! grep -q "vt-branch-wired" "$OVERVIEW_JS"; then
			sed -i -f - "$OVERVIEW_JS" <<'EOF'
s#h\.gwTitle=span('vt-node-title');h\.gwSub=span('vt-node-sub');#h.gwTitle=span('vt-node-title');h.gwSub=span('vt-node-sub');h.gwMob=span('vt-mob-sub');#g
s#\[h\.gwTag?E('span',{'class':'vt-node-kicker vt-node-kicker-tag'},\[h\.gwKicker,h\.gwTag\]):h\.gwKicker,h\.gwTitle,h\.gwSub\]#[h.gwTag?E('span',{'class':'vt-node-kicker vt-node-kicker-tag'},[h.gwKicker,h.gwTag]):h.gwKicker,h.gwTitle,h.gwSub,h.gwMob]#g
s#h\.dnVal=E('b');h\.dnUnit=E('small');h\.upVal=E('b');h\.upUnit=E('small');#h.dnVal=E('b');h.dnUnit=E('small');h.dnMob=span('vt-mob-rate vt-tn');h.upVal=E('b');h.upUnit=E('small');h.upMob=span('vt-mob-rate vt-tn');#g
s#\[icon('down'),h\.dnVal,h\.dnUnit\]),E('span',{'class':'vt-link-below'},\[E('span',{'class':'vt-link-rate vt-link-up'},\[icon('up'),h\.upVal,h\.upUnit\])#[icon('down'),h.dnVal,h.dnUnit,h.dnMob]),E('span',{'class':'vt-link-below'},[E('span',{'class':'vt-link-rate vt-link-up'},[icon('up'),h.upVal,h.upUnit,h.upMob])#g
s#h\.apTitle=span('vt-node-title');h\.apAddr=span('vt-node-sub vt-mono');h\.apUp=span('vt-node-sub');#h.apTitle=span('vt-node-title');h.apMob=span('vt-mob-title');h.apAddr=span('vt-node-sub vt-mono');h.apUp=span('vt-node-sub');#g
s#\[h\.apKicker,h\.apTitle,h\.apAddr,h\.apUp\]#[h.apKicker,h.apTitle,h.apMob,h.apAddr,h.apUp]#g
s#var b={id:n\.name,ssids:\[\],kicker:span('vt-node-kicker'),title:span('vt-node-title'),addr:span('vt-node-sub vt-mono'),sub:span('vt-node-sub vt-tn')};#var b={id:n.name,ssids:[],kicker:span('vt-node-kicker'),title:span('vt-node-title'),addr:span('vt-node-sub vt-mono'),sub:span('vt-node-sub vt-tn'),mob:span('vt-mob-sub vt-mono')};#g
s#\[b\.kicker,b\.title,b\.addr,b\.sub\]#[b.kicker,b.title,b.addr,b.sub,b.mob]#g
s#var sn={id:'port:'+p,port:p,name:E('span'),count:span('vt-tn'),rate:span('vt-node-sub vt-tn')};sn\.el=E('button',{'type':'button','class':'vt-node vt-node-ssid','click':function(){self\.showWired(p);}},\[E('span',{'class':'vt-node-body'},\[E('span',{'class':'vt-node-title vt-ssid-name'},\[sn\.name\]),E('span',{'class':'vt-node-sub'},\[sn\.count\]),sn\.rate\])\]);wb\.ssids\.push(sn);wcol\.appendChild(sn\.el);});wb\.wrap=E('div',{'class':'vt-branch'},\[wb\.el,wcol\]);#var sn={id:'port:'+p,port:p,name:E('span'),count:span('vt-tn'),rate:span('vt-node-sub vt-tn'),mobPort:span('vt-mob-port'),mobCnt:span('vt-mob-cnt vt-tn')};sn.el=E('button',{'type':'button','class':'vt-node vt-node-ssid','click':function(){self.showWired(p);}},[E('span',{'class':'vt-node-body'},[E('span',{'class':'vt-node-title vt-ssid-name'},[sn.name]),E('span',{'class':'vt-node-sub'},[sn.count]),sn.rate,sn.mobPort,sn.mobCnt])]);wb.ssids.push(sn);wcol.appendChild(sn.el);});wb.wrap=E('div',{'class':'vt-branch vt-branch-wired'},[wb.el,wcol]);#g
s#txt(h\.gwSub,own?gwName||probe:gwName?up\.gateway:probe);#txt(h.gwSub,own?gwName||probe:gwName?up.gateway:probe);txt(h.gwMob,up\&\&up.proto?(up.proto==='pppoe'?'PPPoE':up.proto.toUpperCase()):(up\&\&up.defaultRoute?'Online':fmt.DASH));#g
s#txt(h\.upUnit,upR?fmt\.bitsParts(upR\.tx)\.u:'');#txt(h.upUnit,upR?fmt.bitsParts(upR.tx).u:'');txt(h.dnMob,upR?shortBits(upR.rx):fmt.DASH);txt(h.upMob,upR?shortBits(upR.tx):fmt.DASH);#g
s#txt(h\.apTitle,d\.model);#txt(h.apTitle,d.model);txt(h.apMob,d.hostname||d.model);#g
s#txt(b\.sub,r?fmt\.rates(r\.tx,r\.rx):fmt\.DASH);#txt(b.sub,r?fmt.rates(r.tx,r.rx):fmt.DASH);txt(b.mob,n.dev||n.proto||'');#g
s#txt(sn\.rate,r?fmt\.rates(r\.tx,r\.rx):fmt\.DASH);sn\.active=!!(r&&r\.rx+r\.tx>50e3);#txt(sn.rate,r?fmt.rates(r.tx,r.rx):fmt.DASH);txt(sn.mobPort,sn.port);txt(sn.mobCnt,on.length+(L.env\&\&/^zh/i.test(L.env.lang||'')?' 台':''));sn.rateVal=r?r.rx+r.tx:0;sn.active=!!(r\&\&r.rx+r.tx>50e3);#g
s#out\.push({key:'r:'+b\.id,from:h\.ap,to:b\.el,active:b\.active,speed:wires\.speed(b\.rate)});b\.ssids\.forEach(function(sn){out\.push({key:'s:'+b\.id+':'+sn\.id,from:b\.el,to:sn\.el,active:sn\.active,speed:1});});#if(!(b.ssids.length\&\&b.el.offsetWidth===0\&\&b.el.offsetHeight===0))out.push({key:'r:'+b.id,from:h.ap,to:b.el,active:b.active,speed:wires.speed(b.rate)});b.ssids.forEach(function(sn){var flat=b.el.offsetWidth===0\&\&b.el.offsetHeight===0;out.push({key:'s:'+b.id+':'+sn.id,from:flat?h.ap:b.el,to:sn.el,active:sn.active,speed:flat?wires.speed(sn.rateVal||b.rate):1});});#g
EOF
		fi

		# 2c. 移动端首页顶部 4 个状态模块（A1：上行链路双速率 + 四卡三行对齐）
		if ! grep -q "vt-chip-mhead" "$OVERVIEW_JS"; then
			sed -i -f - "$OVERVIEW_JS" <<'EOF'
s#var cell={title:E('span',{'class':'vt-chip-title'}),value:E('span',{'class':'vt-chip-value vt-tn'}),reason:E('span',{'class':'vt-chip-reason'}),viz:E('span',{'class':'vt-chip-viz','aria-hidden':'true'})};var body=\[E('span',{'class':'vt-chip-ico'},\[icon(CHECK_ICONS\[c\.id\]||'info')\]),E('span',{'class':'vt-chip-main'},\[E('span',{'class':'vt-chip-top'},\[c\.level==='err'||c\.level==='warn'?E('span',{'class':'vt-sr'},\[c\.level==='err'?_('Error'):_('Warning')\]):'',cell\.title,cell\.value\]),cell\.reason,cell\.viz\])\];#var cell={title:E('span',{'class':'vt-chip-title'}),value:E('span',{'class':'vt-chip-value vt-tn'}),mobTitle:E('span'),mobVal:E('span',{'class':'vt-chip-mval vt-tn'}),mobSub:E('span',{'class':'vt-chip-msub vt-tn'}),reason:E('span',{'class':'vt-chip-reason'}),viz:E('span',{'class':'vt-chip-viz','aria-hidden':'true'})};var body=[E('span',{'class':'vt-chip-ico'},[icon(CHECK_ICONS[c.id]||'info')]),E('span',{'class':'vt-chip-main'},[E('span',{'class':'vt-chip-top'},[c.level==='err'||c.level==='warn'?E('span',{'class':'vt-sr'},[c.level==='err'?_('Error'):_('Warning')]):'',cell.title,cell.value]),E('span',{'class':'vt-chip-mhead'},[icon(CHECK_ICONS[c.id]||'info'),cell.mobTitle]),cell.mobVal,cell.mobSub,cell.reason,cell.viz])];#g
s#setTitle(cell\.el,c\.detail||c\.reason);patch(cell\.viz,self\.checkPicture(c));#setTitle(cell.el,c.detail||c.reason);patch(cell.viz,self.checkPicture(c));var zh=!!(L.env\&\&/^zh/i.test(L.env.lang||'')),dm=(self.m\&\&self.m.device)||{},upR=self.st\&\&self.st.uplinkRate,up=self.m\&\&self.m.uplink;txt(cell.mobTitle,c.id==='uplink'\&\&zh?'上行链路':c.title);if(c.id==='uplink'){if(c.level==='ok'\&\&upR){dom.content(cell.mobVal,[E('span',{'class':'vt-chip-dn'},['↓']),shortBits(upR.rx)]);txt(cell.mobSub,'↑'+shortBits(upR.tx));}else{txt(cell.mobVal,c.value);txt(cell.mobSub,up\&\&up.dev?up.dev:'');}}else if(c.id==='cpu'){txt(cell.mobVal,c.value);txt(cell.mobSub,dm.load\&\&dm.load.length?fmt.load(dm.load[0]):c.reason);}else if(c.id==='memory'){var av=dm.memory?(isFinite(dm.memory.availPct)?dm.memory.availPct:100-dm.memory.usedPct):null;txt(cell.mobVal,av!=null?fmt.pct(av):c.value);txt(cell.mobSub,zh?'可用':'avail');}else if(c.id==='storage'){var rt=(dm.storage||[]).filter(function(s){return s\&\&s.key==='root';})[0];txt(cell.mobVal,rt?fmt.pct(rt.usedPct):c.value);txt(cell.mobSub,zh?'已用':'used');}else{txt(cell.mobVal,c.value);txt(cell.mobSub,c.reason);}#g
EOF
		fi
	fi

	# 3. app.css 移动端样式追加（支持清理旧版标记并覆盖最新样式表）
	if [ -f "$APP_CSS" ] && [ -f "$CSS_PATCH" ]; then
		backup_once "$APP_CSS"
		if grep -q "xos-vantage-mobile-v1" "$APP_CSS"; then
			sed -i '/\/\* xos-vantage-mobile-v1 \*\//,/\/\* xos-vantage-mobile-v1-end \*\//d' "$APP_CSS"
		elif grep -q "xos-mobile-path-v1" "$APP_CSS"; then
			sed -i '/\/\* xos-mobile-path-v1 \*\//,$d' "$APP_CSS"
		fi
		printf '\n' >> "$APP_CSS"
		cat "$CSS_PATCH" >> "$APP_CSS"
	fi

	# 4. vantage.css 选色盘样式 + 移动端液态玻璃底栏样式与控制器
	if [ -f "$DOCK_JS_SRC" ] && [ -d /www/luci-static/vantage ]; then
		cp -f "$DOCK_JS_SRC" "$DOCK_JS_DST"
		chmod 644 "$DOCK_JS_DST"
	fi
	if [ -f "$COLOR_JS_SRC" ] && [ -d /www/luci-static/vantage ]; then
		cp -f "$COLOR_JS_SRC" "$COLOR_JS_DST"
		chmod 644 "$COLOR_JS_DST"
	fi
	if [ -f "$VANTAGE_CSS" ] && [ -f "$DOCK_CSS_PATCH" ]; then
		backup_once "$VANTAGE_CSS"
		if grep -q "xos-vantage-pwa-dock-v1" "$VANTAGE_CSS"; then
			sed -i '/\/\* xos-vantage-pwa-dock-v1 \*\//,/\/\* xos-vantage-pwa-dock-v1-end \*\//d' "$VANTAGE_CSS"
		fi
		printf '\n' >> "$VANTAGE_CSS"
		cat "$DOCK_CSS_PATCH" >> "$VANTAGE_CSS"
	fi

	echo "[XOS-Vantage] 补丁应用完成。"

	# 若安装了保持登录独立补丁，确保登录页复选框在重新应用模板后依然保留
	if [ -x /usr/libexec/xos/luci-remember/xos-luci-remember.sh ]; then
		/usr/libexec/xos/luci-remember/xos-luci-remember.sh >/dev/null 2>&1 || true
	fi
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
