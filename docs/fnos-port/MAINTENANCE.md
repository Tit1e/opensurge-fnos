# 系统更新与订阅隧道恢复

## 版本检查

控制服务启动一分钟后检查 GitHub 最新正式版，成功后每 24 小时检查，失败后约一小时重试。手动检查在一分钟内复用结果。只发送公开仓库请求，不传本机配置、订阅路径或登录凭据。匿名 API 不可用时从 GitHub 的 latest 跳转获取版本，更新日志可从发布页查看。启用 Bark 网络通知后，每个新版本最多入队一次。

仅对更高的稳定版提供当前架构的下载。服务端对照同一 Release 的 SHA256SUMS 验证后返回文件。校验用于识别损坏，不能代替发布者签名。可按飞牛应用中心流程手动安装，先备份并准备同版本镜像。手动安装本身不会启动额外监护。

## 可选宿主机工具

以下工具针对应用装在 `/vol2`、备份盘为 `/vol1` 的 x86_64 飞牛主机。需要 systemd、Python 3.11、PyYAML、Docker Compose、dig、curl 和 appcenter-cli。管理员须先确认挂载、同名服务及目录归属。工具独立于 FPK，更新或卸载 FPK 不会替换或卸载宿主机工具。容器无需 Docker socket。

从审核后的版本源码根目录执行，按需安装。

```sh
cd packaging/fnos/scripts
sudo install -m 0700 upgrade-guard.py /usr/local/sbin/opensurge-upgrade-guard
sudo install -m 0700 online-upgrade.py /usr/local/sbin/opensurge-online-upgrade
```

在 NAS 终端运行 `sudo /usr/bin/python3 -IB /usr/local/sbin/opensurge-online-upgrade vX.Y.Z`，把参数替换为更高的已发布稳定版。当前版本和目标版本都需要公开的 x86 FPK 及校验文件。工具预拉目标镜像，输入目标标签确认后才启动升级监护和双盘备份。备份验证通过后尝试调用应用中心。若飞牛 CLI 未实际执行更新，在监护等待的 20 分钟内手动上传同一版 FPK。保持终端打开，以应用中心版本、运行镜像和监护结果共同判断。持续本地故障只回退运行镜像，应用中心登记版本仍需管理员核对。外网失败不触发镜像回退。

## 订阅隧道

仅适用于已按 [订阅分发巡检](CHECKUP.md) 配置的 `sub-tunnel` 项目。服务名须为 `connector`，容器名 `sub-tunnel`，固定摘要的 `cloudflare/cloudflared` 镜像，host 网络。定时器需要宿主机 Docker 管理权限。

```sh
sudo install -m 0700 tunnel-watch.py /usr/local/sbin/opensurge-tunnel-watch
sudo install -m 0644 opensurge-tunnel-watch.service opensurge-tunnel-watch.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now opensurge-tunnel-watch.timer
```

每分钟访问回环端口 38327 的 `/ready`。容器启动两分钟内、手动停止、暂停、身份不符或结果不明时不重启。拒绝连接、超时、503 或零连接连续三次后再次核对就绪状态和同一容器实例，才会重启。冷却十分钟，每小时最多两次，计数持久化在宿主机。重启后再探测，网页展示检查时间和最近尝试。公网下载错误、证书异常、机场失效均不会单独触发重启。告警继续使用原有订阅分发巡检。

用 `journalctl -u opensurge-tunnel-watch.service` 查看记录。维护前可用 `sudo systemctl disable --now opensurge-tunnel-watch.timer` 停止后续检查，等待当前服务退出后再维护。停用超过三分钟时，网页显示状态已过期。
