# ImmortalWrt x86/64 专属自编译固件仓库

本仓库用于通过 **GitHub Actions** 自动构建适用于 **Proxmox VE (PVE) x86/64 虚拟机主路由** 的精简、稳定、纯净内核版 **ImmortalWrt** 固件，替代已停止维护的第三方大杂烩固件。

## 仓库作用与设计原则

1. **摆脱第三方固件停更风险**：直接基于 **ImmortalWrt 官方稳定 Release**（当前默认 `25.12.2`，内核 `6.12.x`，`apk` 包管理器）构建，未来只需点击一次 GitHub Actions 即可产出新版固件，继续支持在 OpenWrt 后台上传镜像无缝升级。
2. **100% 纯净官方内核（SDK + ImageBuilder 方案）**：
   - 使用 ImmortalWrt 官方预编译的 **SDK** 仅编译少数官方源未收录的第三方插件（MosDNS、Lucky、iStore），并拉取 Bandix 官方 `.apk`；
   - 再通过官方 **ImageBuilder** 将官方软件包与自编译插件打包为完整固件镜像（单次云构建仅需约 10～20 分钟）；
   - **内核校验哈希（`vermagic`）与官方软件源 100% 一致**，后续通过 **iStore** 或 `apk` 安装任何内核模块（`kmod-*`）零冲突。
3. **无隐私、无敏感信息**：本仓库公开托管，**不包含任何密码、PPPoE 宽带账密、机场订阅链接、证书或个人业务配置**。所有个性化配置仅在部署到内网路由器后单独导入。
4. **安全防冲突默认值**：全新启动时默认管理 IP 为 `192.168.100.254` 且默认关闭 LAN DHCP（可通过 Workflow 参数自定义），方便在 PVE 中以“双 VM 蓝绿冷备”方式安全调试，避免接入局域网时与现役主路由（`192.168.100.1`）发生 IP 或 DHCP 冲突。

---

## 内置功能与插件清单

### 底层网络与原生加速（纯净内核，无第三方魔改补丁）
- **FullCone NAT（全锥形 NAT）**：`kmod-nft-fullcone`（配合 ImmortalWrt 原生 `firewall4` 默认开启，兼容 Lucky STUN 穿透）
- **BBR 拥塞控制**：`kmod-tcp-bbr`（默认写入 `/etc/sysctl.d/99-bbr.conf` 启用）
- **软件流量分载**：`kmod-nft-offload`（防火墙常规设置按需开关）
- **PVE 虚拟化适配**：内置 `virtio` / `e1000` 网卡驱动及 `qemu-ga`（QEMU Guest Agent）

### 核心业务与界面插件
| 分类 | 插件 | 说明 |
|---|---|---|
| 核心代理与 DNS | `luci-app-openclash`、`luci-app-mosdns`（含 `mosdns` + `geo2txt`） | 透明代理与 DNS 分流（内置 `ruby` / `ruby-yaml` / `curl` / `bash` 以支持自定义订阅合并脚本） |
| 穿透与反代 | `luci-app-lucky`（含 `lucky`） | STUN / DDNS / SSL / 反向代理 / 端口转发 |
| 主题与换肤 | `luci-theme-argon` + `luci-app-argon-config` | 支持登录页自定义图片、在线壁纸、毛玻璃与暗黑模式 |
| 首页与流量监控 | `luci-mod-dashboard`、`luci-app-nlbwmon`、`luci-app-bandix`（含 `bandix`） | 现代首页卡片 + 设备累计下载量统计 + 实时网速与每设备 TCP/UDP 连接数排行 |
| 应用商店 | `luci-app-store`（iStore） | 已适配 25.12 `apk` 的图形化软件中心 |
| 运维与工具 | `luci-app-autoreboot`、`luci-app-ttyd`、`luci-app-filemanager`、`luci-app-diskman`、`luci-app-wol`、`luci-app-upnp` | 定时重启、网页终端、文件管理、磁盘管理、网络唤醒、UPnP |

---

## 目录结构

```text
.
├── .github/workflows/build-immortalwrt.yml   # GitHub Actions 云构建流水线
├── files/
│   ├── etc/sysctl.d/99-bbr.conf              # 默认开启 BBR
│   └── etc/uci-defaults/zzz-custom-defaults   # 首次启动默认配置（中文、时区、Argon、FullCone、防冲突 IP）
├── packages.txt                              # 官方源软件包清单（增删官方插件只需改此文件）
└── README.md                                 # 本说明文档
```

---

## 如何触发云编译

1. 打开本仓库的 **Actions** 页面，选择 **`Build ImmortalWrt x86_64`**。
2. 点击 **`Run workflow`**，可按需调整以下参数（默认即可直接运行）：
   - `immortalwrt_version`：目标官方版本（默认 `25.12.2`）
   - `rootfs_size_mb`：根文件系统大小 MB（默认 `1024`）
   - `default_lan_ip`：全新刷入首次启动的管理 IP（默认 `192.168.100.254`；保留配置升级时不会覆盖已有网络配置）
   - `disable_initial_dhcp`：首次启动是否默认关闭 LAN DHCP 防冲突（默认 `true`）
3. 等待构建完成后，在仓库 **Releases** 页面下载对应镜像：
   - 传统 SeaBIOS 虚拟机（如 PVE 默认 SeaBIOS）：`immortalwrt-*-squashfs-combined.img.gz`
   - UEFI / OVMF 虚拟机：`immortalwrt-*-squashfs-combined-efi.img.gz`

---

## PVE 零断网蓝绿升级建议

1. **保留老路由 VM100 不动**，继续保持其 `开机自启（onboot=1, startup order=1, up=30）` 作为物理级回滚保险。
2. 在 PVE 新建 **VM104**（`onboot=0` 暂不开机自启），参考 VM100 硬件参数，先挂载 `vmbr0` 启动并访问临时 IP `192.168.100.254` 导入配置（OpenWrt 基础网络/DHCP/防火墙 + OpenClash + MosDNS + Lucky）。
3. 核验无误后，将 VM104 IP 改回 `192.168.100.1` 并开启 DHCP 与 WAN 拨号 → **关停老 VM100 → 启动新 VM104**。
4. 若有任何异常，只需关停 VM104、重新启动老 VM100（或优雅重启 PVE 宿主机），即可自动恢复老网络。
5. 稳定运行一周后，再将开机自启权与 `order=1, up=30` 交接给新虚拟机。
