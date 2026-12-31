# 通过 Tailscale 安装 OpenSurge 飞牛版网页应用

手机先连接同一 Tailnet，确认能解析 NAS 的 MagicDNS 完整域名。在 Safari 打开 `https://<设备完整域名>:8443/`，选择分享 → 添加到主屏幕。如果出现「作为 Web App 打开」，保持开启。旧 HTTP 快捷方式需重新添加。首次从图标打开可能需要重新登录。

iPhone 独立窗口使用 `black-translucent`，顶部由网页绘制安全区底色，图标由 iOS 绘制。若旧图标仍沿用安装时的白色状态栏，先彻底关闭网页应用再打开。仍未变化时，在 Safari 重新添加主屏幕入口，确认能登录后再移除旧图标。

## 独立部署

此入口独立于 FPK。需要 NAS 上的 OpenSurge 监听 61767，回环匿名访问 `/api/v1/overview` 必须返回 401。域名会随 HTTPS 证书进入公开证书透明度日志。管理员启用 MagicDNS 和 HTTPS Certificates 后，确认 8443、61768 空闲，检查 `tailscale serve status --json`，避免覆盖已有配置。以下命令使用飞牛应用的实际 tailscale 二进制和 socket，按安装卷调整。

在项目根目录构建，ARM 设备改用 `GOARCH=arm64`。

```sh
go test -race ./cmd/opensurge-pwa
node --test cmd/opensurge-pwa/sw.test.mjs
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o opensurge-pwa ./cmd/opensurge-pwa
```

把二进制和 `packaging/fnos/scripts/opensurge-pwa.service` 复制到 NAS 私有目录，比对 SHA256。在目录内以管理员执行首次安装。环境文件只保存完整域名和端口。

```sh
ts() { /vol2/@appcenter/tailscale/bin/tailscale --socket=/vol2/@appdata/tailscale/tailscaled.sock "$@"; }
host=$(ts status --json | python3 -IB -c 'import sys,json;s=json.load(sys.stdin);h=s["Self"]["DNSName"].rstrip(".");assert h in s["CertDomains"];print(h)') || exit 1
install -m755 opensurge-pwa /usr/local/sbin/
install -m644 opensurge-pwa.service /etc/systemd/system/
(umask 077; printf 'PWA_HOST=%s:8443\n' "$host" > /etc/opensurge-pwa)
systemctl daemon-reload
systemctl enable --now opensurge-pwa
curl -i -H "Host: $host:8443" http://127.0.0.1:61768/api/v1/overview
```

确认返回 401 后运行 `ts serve --bg --https=8443 http://127.0.0.1:61768`。检查 `ts serve status` 显示 tailnet only。在另一台在线的组网设备验证 HTTPS、登录、图标和离线重试。NAS 自身访问组网 IP 可能走回环，无法命中绑定至 tailscale0 的监听。无需 Funnel、出口节点或子网路由。

代理只监听回环，以浏览器会话访问上游，不读取管理令牌。来自此入口的登录失败会共享上游回环地址的限速。Service Worker 仅保存公开静态文件和离线提示页，不保存管理页面、API 数据或待执行操作。更新固定预缓存文件时同步递增 `sw.js` 的缓存版本。控制台入口脚本文件名变化后，页面提示用户保存修改再刷新。

撤销时先确认 8443 仍专用于此服务，执行 `ts serve --https=8443 off` 及 `systemctl disable --now opensurge-pwa`。保留其他 Serve 转发和原有 HTTP 控制台。
