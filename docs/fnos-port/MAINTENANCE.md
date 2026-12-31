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

### 升级诊断

每次运行在宿主机 `/var/log/opensurge-upgrade/` 中创建一份 JSONL，目录权限 0700，文件权限 0600。文件名与本次 systemd 监护单元一致。可按相同单元名查询 `journalctl -u`。写入失败时终端提示，保留原有升级监护。日志不会随安装包临时目录一起清理。

- `cli_end` 分开记录标准输出和错误输出的字节数、前 64 KiB 中匹配到的提示类别和数字错误码，另记耗时、退出码或超时。原文、向导参数、签名指纹和地址不写入日志。`unrecognized` 表示有输出但没有匹配已知提示。
- `center_at_return` 表示 CLI 返回时是否已在应用中心新增日志中观察到对应版本的升级任务。`not_seen` 仅表示尚未观察到，`unknown` 表示证据不可用。`center_task` 分开记录返回时和随后监护期间观察到的事件，后者可能来自手动安装。日志轮转、截断或增量超过 1 MiB 时停止关联并记录 `center_log_gap`。
- `verification` 记录目标版本运行状态、镜像和监护健康检查的变化。只有三者均通过才记录 `verified`，代理结果单独列出。退出码为 0 不能单独证明升级成功。安装命令超时后仍继续观察，重试之前先检查应用中心，避免重复安装。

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
