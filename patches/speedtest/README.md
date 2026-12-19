# XOS 专属 OpenClash 节点测速、质量观测与智能切流模块（`xos-speedtest`）

面向 **XOS（ImmortalWrt 25.12.x `x86_64`）** 与 **OpenClash（Mihomo Meta 内核）** 打造的**零干扰、零文件修改、可热装热卸**的路由器原生节点测速与智能切流插件，深度融入 LuCI / Vantage 后台 **服务 → 节点测速**。

---

## 界面预览

| 实时测速（抽样模式与分项开关） | 周期观测与每日三时段计划 |
| :---: | :---: |
| ![实时测速](./docs/images/01-realtime.jpg) | ![周期观测与报告](./docs/images/02-schedule-plan.jpg) |

| 智能切流（纯 9090 API · 零文件修改） | 历史记录与晚高峰 24h 趋势 |
| :---: | :---: |
| ![智能切流](./docs/images/03-smart-switcher.jpg) | ![历史与晚高峰趋势](./docs/images/04-history-trends.png) |

---

## 核心特性

### 1. 零配置入侵 & 零套娃防断网沙箱
- 不修改 OpenClash 核心源码、YAML 配置文件或防火墙规则，安装、更新与卸载全程无需重启 OpenClash 或路由器；
- 真实下载带宽与解锁探测按需复用本机 `/etc/openclash/core/clash_meta`，以 `UID=65534 / GID=65534 (nobody:nogroup)` 启动隔离沙箱并关闭 Fake-IP，精准命中 `fw4` 中 OpenClash 放行规则（`meta skgid 65534 return`）直连 WAN，绝不套娃，测完即销毁；
- 测速全程不改动日常上网策略组，不中断全屋网络连接。

### 2. 三种抽样测试类型 + 三层精细开关
- **抽样测试类型**：
  - **每地区抽 1 个可用节点（推荐省流）**：按服务商 + 地区自动分桶，桶内小批次顺延探活，命中首个可用节点立即停止该桶剩余探测；
  - **每服务商只测 1 个可用节点（极速）**：每家机场快速抽验 1 个代表活节点；
  - **全部节点测试**：支持按策略组、服务商、关键词及数量上限精细过滤，并自动排除流量/到期提示伪节点。
- **三层精细开关**：
  - **服务总开关**：页顶一键开关，关闭即停掉 `xos-speedtestd` 守护进程（0 内存 / 0 CPU / 0 后台请求），网页随时一键拉起；
  - **定时任务开关（默认全关）**：支持延迟、带宽、解锁独立定时巡检及每日流量上限；
  - **单次测速分项开关**：URL-Test 真延迟、跳过死节点、串行真实下载带宽（预热 + 低速熔断早停）、落地 IP / 国家 / ASN / 运营商、OpenAI、Gemini、Claude、Netflix、YouTube 全部独立可控，支持运行中急停与中文悬停气泡解读。
- **临时外部订阅支持**：支持粘贴临时 Clash YAML / 订阅地址在独立沙箱中测速，仅存内存，绝不落盘持久化。

### 3. 每日三时段多天观测计划 & 综合评估报告
- 支持创建 **2 天 / 7 天 / 自定义周期（1~30 天）** 观测计划，每日按 **🌙 闲时基准（04:00）/ ☀️ 白天日常（14:00）/ 🔥 晚高峰（21:30）** 自动打卡（支持每时段 1~3 轮连测、25 分钟防撞车补跑与总流量预算控制）；
- 到期自动停采并生成综合评估报告：三时段汇总、**晚高峰速度保持率**、服务商三时段横向 PK、24 小时延迟分布曲线、黄金主力 / AI / 流媒体推荐榜与异常避雷警示，支持导出 **Markdown / JSON / CSV**；
- 内置磁盘占用统计、单条记录删除、已结束计划清理与一键清空历史（自动保护仍在运行中的观测计划样本）。

### 4. 纯 API 零文件修改智能切流
- 仅通过本机 OpenClash `9090` Controller API 动态调整你明确托管的 `Selector` 策略组（与在 Zashboard 手点切换完全等价），**绝不修改任何 OpenClash 配置文件，绝不触碰未托管组（如 `🧭 Final`）**；
- **内置演练模式（默认开启）**：只观测记录模拟动作、不执行真实切换，验证策略符合预期后再一键切换为正式接管；
- **三大调度引擎**：
  - **🎯 按需抗卡顿（默认推荐：够用绝不切，不够用才切）**：
    - **动态空载延迟基线 + 相对膨胀检测（Bufferbloat）**：自动学习当前节点空载基线延迟，仅在带载队列塞车/相对基线大幅飙升（默认 `≥ 2.5x 且 +100ms`）或假死断流时触发，高速满载顺畅跑流量绝不误切；
    - **持续饥饿低速识别 + 1 秒微探针防误切**：精准区分“4K 脉冲式流畅缓冲”与“带宽不足持续拉流转圈”，疑似卡顿时通过单节点 `nobody` 沙箱执行 1 秒/≤3MB 微探针，实锤节点瓶颈才切换，遇到对端网站自身限速自动跳过并进入冷静期；
    - **精准重连卡顿视频流**：仅断开当前触发卡顿的那条持续拉流连接，让 4K 播放器 1 秒内无感切入新高速节点，不影响聊天、网页、SSH 等其他连接；
  - **按时间切换（简单自定义）**：清晰划分「高峰段（如 `18:00~24:00`，支持跨午夜）」与「平时段」，到点自动切换；
  - **时间 + 抗卡顿混合**：高峰段稳定驻留高速目标（若高峰节点卡顿也可自动换道），平时段叠加按需抗卡顿与闲置自动回切（同时保留可选的固定高流量省流升舱开关）；
- **智能 `✨ 自动选择` 目标**：高峰/高速/兜底档均可选 `✨ 自动选择`，切换时自动结合近 7 天实测速度与分批并发实时探活，从策略组可选项中自动挑出最快可用项。

### 5. 安全架构与原生 LuCI 集成
- 后端仅监听 `0600` 权限的 `/var/run/xos-speedtest.sock`，**不暴露任何 TCP/UDP 监听端口**；
- 通过标准 LuCI `/ubus` + `rpcd` + ACL 权限校验，天然复用 LuCI 登录态与 Vantage 浅色/暗黑主题，支持外网反代与移动端浏览器访问。

---

## 目录结构

```text
patches/speedtest/
├── cmd/xos-speedtestd/          # Go 守护进程入口
├── internal/
│   ├── config/                  # 配置管理、服务商/地区严格词边界识别、三时段归类
│   ├── openclash/               # 本机 OpenClash 9090 API 客户端与配置只读解析
│   ├── sandbox/                 # UID/GID=65534 零干扰 Mihomo 临时沙箱与 SOCKS5 拨号
│   ├── tester/                  # 三抽样并发探活、IP/ASN 与 5 项解锁探测、串行带宽引擎
│   ├── storage/                 # 原子落盘、单条/批量清理、三时段综合评估与 Markdown 报告
│   ├── scheduler/               # 常规计划任务与三时段多天观测调度器
│   ├── switcher/                # 按负载/按时间/混合智能切流与自动选优引擎
│   └── server/                  # 本机 Unix Socket RPC 服务端
├── luci/                        # LuCI 菜单、RPCD 桥接、ACL 权限、Vantage 适配前端视图
├── procd/                       # OpenWrt procd 启动脚本
├── docs/images/                 # 脱敏界面预览截图
└── xos-speedtest-install.sh     # 路由器热安装 / 重打 / 无损卸载脚本
```

---

## 编译与热装部署

### 1. 本机交叉编译（macOS / Linux）

```sh
cd patches/speedtest
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o build/xos-speedtestd ./cmd/xos-speedtestd
```

### 2. 上传并热装到 XOS 路由器（零断网）

将本目录（含编译后的 `build/xos-speedtestd` 放置为 `/usr/libexec/xos/speedtest/xos-speedtestd`）同步至路由器 `/usr/libexec/xos/speedtest/` 后执行：

```sh
chmod +x /usr/libexec/xos/speedtest/xos-speedtestd /usr/libexec/xos/speedtest/xos-speedtest-install.sh
/usr/libexec/xos/speedtest/xos-speedtest-install.sh
```

### 3. 路由器常用运维命令

```sh
# 查看运行与安装状态
/usr/libexec/xos/speedtest/xos-speedtest-install.sh --status

# 更新前端或二进制后刷新应用
/usr/libexec/xos/speedtest/xos-speedtest-install.sh --reapply

# 热卸载（停止服务并移除菜单，保留 /etc/xos-speedtest 历史数据）
/usr/libexec/xos/speedtest/xos-speedtest-install.sh --restore

# 彻底卸载（同时清空全部历史与配置文件）
/usr/libexec/xos/speedtest/xos-speedtest-install.sh --purge
```
