# XOS — ImmortalWrt 25.12.x x86/64 专属自编译固件

**XOS** 是专为个人家庭 **Proxmox VE (PVE) x86/64 主路由** 打造的精简、纯净内核、高颜值固件构建仓库。基于 **ImmortalWrt 官方稳定 Release**（`25.12.2`，Linux `6.12`，`apk` 包管理器），通过 **GitHub Actions** 约 7 分钟即可自动完成云编译并发布到 Releases。

## 核心特色

1. **100% 纯净官方内核（SDK + ImageBuilder）**：
   - 仅用官方 SDK 编译必要外部组件，内核 `vermagic` 与官方源完全一致；
   - 后续在 **iStore** 或通过 `apk` 安装任何内核模块（`kmod-*`）零冲突；
   - 原生支持 **FullCone NAT（`kmod-nft-fullcone`）+ BBR（`kmod-tcp-bbr`）+ 软件流量分载（`kmod-nft-offload`）**，无需第三方魔改内核补丁。
2. **现代高颜值界面与实时仪表盘**：
   - 默认搭载 **[Vantage](https://github.com/anothaDev/luci-theme-vantage)** 全站现代主题 + 实时网络拓扑/健康体检/网速曲线/单设备流量仪表盘（完整简体中文）；
   - 所有自定义增强补丁均采用独立文件夹隔离管理，不侵入系统核心配置，支持在线升级后一键重打与 `--restore` 无损还原：
     - [`patches/vantage/`](./patches/vantage/README.md)：XOS 品牌图标、外观可视化选色盘（背景色/强调色）、移动端网速排序、横向网络路径、顶部一行四列毛玻璃状态卡、全移动端液态玻璃悬浮底栏；
     - [`patches/luci-remember/`](./patches/luci-remember/README.md)：LuCI「30 天滑动保持登录」补丁（解决 iOS 主屏幕 / macOS 程序坞反复重输密码问题）；
     - [`patches/speedtest/`](./patches/speedtest/README.md)：**OpenClash 节点测速、三时段质量观测与智能切流模块**（零干扰沙箱测速、三抽样省流模式、AI/流媒体解锁、定时/负载/混合自动切流，支持热安装与无损卸载）。
   - 同时保留 **Glass / Argon 主题**（随时可在系统设置切换风格）。
3. **无隐私、安全防冲突**：
   - 本仓库公开托管，**绝不包含任何密码、PPPoE 账密、订阅链接或证书**；
   - 全新启动默认管理 IP 为 `192.168.100.254` 且默认关闭 LAN DHCP，天然支持 PVE 双 VM 蓝绿测试与零断网回滚。

---

## 内置插件与核心组件

| 分类 | 组件 | 说明 |
|---|---|---|
| 界面与实时仪表盘 | `luci-theme-vantage`、`luci-app-vantage`、`luci-app-vantage-traffic` | 默认高颜值现代 UI、实时拓扑、连接与设备流量监控（支持 `Ctrl+K` 全局搜索、暗黑/浅色、自由拖拽） |
| 备用换肤主题 | `luci-theme-glass`、`luci-theme-argon`、`luci-app-argon-config` | Apple visionOS/macOS 风格毛玻璃主题（Glass）及自定义登录背景图/壁纸主题（Argon） |
| 核心代理与 DNS | `luci-app-openclash`、`mosdns`（含 `sbwml` 全套补丁）+ `luci-app-mosdns` | 透明代理与 DNS 分流（内置 `ruby` / `ruby-yaml` / `curl` / `bash` 支持三服务商自动合并脚本） |
| 穿透与反代 | `lucky` + `luci-app-lucky` | STUN / DDNS / SSL / 反向代理 / 端口转发 |
| 流量与带宽监控 | `bandix` + `luci-app-bandix`、`luci-app-nlbwmon` | eBPF 实时网速与连接数排行 + 按设备累计流量统计 |
| 应用商店 | `luci-app-store`（iStore） | 已适配 25.12 `apk` 的图形化软件中心 |
| 运维工具 | `luci-app-autoreboot`、`luci-app-ttyd`、`luci-app-filemanager`、`luci-app-diskman`、`luci-app-wol`、`luci-app-upnp`、`qemu-ga` | 定时重启、网页终端、文件管理、磁盘管理、网络唤醒、UPnP、PVE Guest Agent |
| 原生加速 | `kmod-nft-fullcone`、`kmod-tcp-bbr`、`kmod-nft-offload` | 官方原生全锥形 NAT、BBR、软件流分载 |

---

## 特色开源模块：OpenClash 节点测速与智能切流（`xos-speedtest`）

位于独立目录 **[`patches/speedtest/`](./patches/speedtest/README.md)**，是面向 OpenClash（Mihomo Meta 内核）打造的路由器原生测速、多天质量观测与智能切流工具，原生融入 LuCI **服务 → 节点测速**，支持独立热安装与一键无损卸载。

### 核心能力

- **零干扰防套娃沙箱测速**：不修改 OpenClash 配置文件、不重启 OpenClash、不断全屋网络；带宽与解锁检测按需复用本机 `clash_meta` 内核，以 `UID/GID=65534 (nobody)` 命中 `fw4` 放行规则直连 WAN，测完即销毁，零残留。
- **三种抽样模式 + 精细分项开关**：支持 **每地区抽 1 个可用节点（推荐省流）**、**每服务商只测 1 个（极速）** 与 **全部节点测试**；支持 URL-Test 真延迟、串行真实下载带宽（预热 + 低速熔断早停）、落地 IP / 国家 / ASN / 运营商识别，以及 OpenAI / Gemini / Claude / Netflix / YouTube 解锁探测（支持中文悬停说明气泡），也支持临时外部订阅独立测试。
- **每日三时段多天观测 & 综合报告**：支持创建 2 天 / 7 天 / 自定义周期的观测计划，按 **闲时基准 / 白天日常 / 晚高峰** 每日三时段自动打卡（内置防撞车补跑与流量预算上限），到期自动停采并生成三时段对比、晚高峰速度保持率、服务商横向 PK 与 24 小时延迟曲线，支持导出 **Markdown / JSON / CSV**。
- **零文件修改智能切流（按需抗卡顿 + 定时）**：纯通过本机 OpenClash `9090` API 动态切换托管的 `Selector` 策略组（内置**演练模式**，绝不改动任何 YAML 文件，绝不触碰未托管组如 `🧭 Final`）；核心支持 **🎯 按需抗卡顿引擎（够用绝不切，仅在带宽不足/单流持续饥饿或相对空载基线延迟膨胀时才切，内置 1 秒零干扰微探针区分节点瓶颈与对端网站限速，支持精准重连卡顿视频流）**，同时支持 **按时间（高峰段 + 平时段）**、**时间 + 抗卡顿混合** 与 **`✨ 自动选择`**（历史实测速度优先 + 分批实时探活挑最快）。
- **彻底可停机 & 零端口暴露**：页顶提供服务总开关，关闭即停掉守护进程归零内存/CPU 占用；后端仅监听 `0600` 权限本机 Unix Socket，通过标准 LuCI `/ubus` + `rpcd` 通信。

### 界面预览

| 实时测速（三抽样模式 & 精细开关） | 周期观测与三时段计划 |
| :---: | :---: |
| ![实时测速](./patches/speedtest/docs/images/01-realtime.jpg) | ![周期观测与报告](./patches/speedtest/docs/images/02-schedule-plan.jpg) |

| 智能切流（纯 9090 API · 零文件修改） | 历史记录与晚高峰 24h 趋势 |
| :---: | :---: |
| ![智能切流](./patches/speedtest/docs/images/03-smart-switcher.jpg) | ![历史与晚高峰趋势](./patches/speedtest/docs/images/04-history-trends.png) |

> 完整架构说明、交叉编译方式与热装 / 热卸运维命令请查阅 **[`patches/speedtest/README.md`](./patches/speedtest/README.md)**。

---

## 如何一键触发云编译

1. 进入仓库 **Actions → `Build XOS (ImmortalWrt x86_64)` → `Run workflow`**。
2. 默认参数直接点运行即可（升级官方新版本时，只需修改 `immortalwrt_version` 输入框，例如改为 `25.12.3`）。
3. 约 **7～8 分钟** 后，在 **Releases** 页面下载：
   - 传统 SeaBIOS 虚拟机：`XOS-*-squashfs-combined.img.gz`
   - UEFI / OVMF 虚拟机：`XOS-*-squashfs-combined-efi.img.gz`
4. 后续常规升级可直接在 XOS 后台 **系统 → 备份与升级** 上传 `.img.gz` 并勾选“保留配置”无缝升级。
