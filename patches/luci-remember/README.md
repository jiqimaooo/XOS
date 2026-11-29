# XOS 专属 LuCI「30 天滑动保持登录」独立补丁

解决 OpenWrt / ImmortalWrt 后台添加到 **iPhone 主屏幕（PWA）** 或 **macOS 程序坞（Web App）** 后，因临时 Session Cookie 随进程回收丢失、以及默认 1 小时超时导致频繁重输密码的问题。

---

## 工作原理（双端 30 天滑动续期）

1. **登录页开关**：在 Vantage（及备用 Glass）登录页的密码框下方新增默认勾选的 **「保持登录（30天内访问自动续期）」** 复选框。
2. **勾选保持登录**：
   - 服务端在 `rpcd` 会话中记录 `xos_remember=1`、`xos_ttl=2592000`（30 天）与 `xos_last`（最近活跃时间）；
   - 浏览器下发持久化 Cookie：`Max-Age=2592000; SameSite=strict; HttpOnly`（不保存明文密码，前端 JS 无法读取）。
3. **30 天内任意访问自动续期**：
   - 只要在 30 天内打开或刷新过一次后台（每 5 分钟节流刷新一次），服务端 `xos_last` 与浏览器 Cookie 的 `Max-Age` 会**双端同步自动重置为新的 30 天**。
4. **超过 30 天未访问自动失效**：
   - 超过 30 天一次未打开过，服务端会自动销毁该 `rpcd` 会话并返回 `403` 退回登录页。
5. **不勾选 / 主动退出 / 路由器重启**：
   - 取消勾选时 100% 沿用 OpenWrt 原版 1 小时临时会话；
   - 点击退出登录时立即销毁服务端会话并清空 Cookie；
   - 路由器重启后内存会话自动清空，需重新登录一次。

---

## 安全与回滚保护

- 修改 `/usr/share/ucode/luci/dispatcher.uc` 前会自动保留原版备份 `dispatcher.uc.xos-orig`；
- 补丁完成后会自动调用 `ucode` 执行模块级语法编译校验，校验不通过会自动回滚原版，绝不阻断后台登录。

---

## 路由器常用运维命令

```sh
# 1. 手动重打补丁（例如在线升级 luci-base 或主题后）
/usr/libexec/xos/luci-remember/xos-luci-remember.sh

# 2. 还原后重新应用
/usr/libexec/xos/luci-remember/xos-luci-remember.sh --reapply

# 3. 一键还原回 OpenWrt 原版登录会话机制
/usr/libexec/xos/luci-remember/xos-luci-remember.sh --restore
```
