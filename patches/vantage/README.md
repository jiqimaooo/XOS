# XOS 专属 Vantage 主题与移动端 UI 定制补丁

本目录将所有对上游 [luci-theme-vantage / luci-app-vantage](https://github.com/anothaDev/luci-theme-vantage) 的视觉与移动端体验增强完全**隔离存放**，不侵入系统网络与固件核心配置，支持开机自动应用、手动重打以及一键无损还原。

---

## 目录说明

| 文件 | 作用 |
|---|---|
| `xos-vantage-patch.sh` | 独立可执行补丁主脚本（纯 POSIX `sh` + BusyBox `sed`，支持幂等重跑与 `--restore` 还原） |
| `mobile-overrides.css` | 概览页移动端响应式 CSS（横向网络路径 + 顶部四列毛玻璃状态卡，**PC 端保持原貌**） |
| `pwa-dock.css` | 独立主屏幕 App（PWA Standalone）液态玻璃悬浮底栏样式（浅色/暗黑双适配） |
| `xos-pwa-dock.js` | 独立主屏幕 App 底栏滚动自动隐藏/弹簧浮现控制器（带弹层锁定与橡皮筋防抖） |

构建固件时，`.github/workflows/build-immortalwrt.yml` 会自动把本目录全部文件打包进固件的 `/usr/libexec/xos/vantage/`，并由 `/etc/uci-defaults/zzz-xos-vantage-patch` 在每次全新刷机或升级固件后首次开机时自动应用。

---

## 包含的 5 项定制内容

1. **XOS 专属品牌图标、iOS 高清图标与 PWA 全屏配置**
   - 将 Vantage 导航栏 Logo 替换为 XOS `X` 图标；
   - 注入 180×180 纯白底高清 `apple-touch-icon`、`manifest-xos.json` 及 iOS 全屏 PWA `meta` 标签（添加到主屏幕后以无地址栏独立 App 运行）。
2. **移动端客户端一键网速排序**
   - 在概览页「客户端」标题栏右上角增加无边框纯文字+箭头排序切换按钮（如 `实时 ↓` / `设备 ↑`），并将默认排序改为按**实时网速降序**。
3. **移动端「网络路径」横向三段精简拓扑（`≤ 700px`）**
   - 将原版移动端竖排阶梯图改为从左到右的精简三段流：`互联网 (PPPoE)` → 居中双行短速率与流动粒子主线 → `XOS (IP)` → 右侧平滑贝塞尔分叉胶囊（`lan` / `eth0` / `eth2`）；
   - 点击任意节点照常滑出原版完整信息抽屉或按端口筛选终端。
4. **移动端首页顶部 4 模块一行四列（`≤ 699px`，纯有线模式）**
   - 将原版 `2 × 2` 两行卡片压缩为一行四列（`1.24fr : 0.92fr × 3`），顶部高度缩减约 70%；
   - 首卡标题明确为**「上行链路」**，同时展示下载 `↓` 与上传 `↑` 双速率；「上行链路」与「CPU」卡片背景均铺设占卡高 80% 的实时毛玻璃曲线图（曲线 70% / 雾度 50% / 模糊 0.5px）；内存与存储保留 3px 贴底进度条。
5. **独立主屏幕 App 液态玻璃悬浮底栏与同源玻璃弹层（风格 1 + 方案 1）**
   - 仅在添加到主屏幕（PWA Standalone）且 `≤ 720px` 时启用液态玻璃视觉，普通 Safari 浏览器保持原版底栏；
   - 悬浮全圆角液态玻璃胶囊 + 顶边 1px 高光描边 + 液态高光选中药丸，向下浏览微缩隐藏、回滑弹簧弹回；
   - 二级菜单弹层升级为同源液态玻璃悬浮卡片 + 轻雾景深蒙版，并全移动端修复背景穿透滑动与长菜单内部滚动 Bug（`min-height: 0` + `overscroll-behavior: contain` + iOS 触摸边界拦截）。

---

## 路由器常用运维命令

所有改动首次执行前均会自动生成 `.xos-orig` 原版备份文件。

```sh
# 1. 手动在线升级 Vantage 插件后，一键重新打上全部 XOS 定制
/usr/libexec/xos/vantage/xos-vantage-patch.sh

# 2. 先还原再重新应用（修改了 mobile-overrides.css 后刷新用）
/usr/libexec/xos/vantage/xos-vantage-patch.sh --reapply

# 3. 一键还原回上游 Vantage 原版界面
/usr/libexec/xos/vantage/xos-vantage-patch.sh --restore
```

---

## 上游插件更新兼容机制

- **小版本升级**：因采用精准增量补丁 + 独立 CSS 末尾追加，不覆盖上游完整源码，正常兼容新版本特性。
- **大版本重构**：如果上游重写了相关前端代码导致个别 `sed` 规则未命中，脚本会安全跳过对应片段，自动回退到上游新版默认样式，**不会导致页面白屏或报错**。
