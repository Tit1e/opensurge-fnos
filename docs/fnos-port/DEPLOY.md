# OpenSurge for fnOS 部署指南（Docker Compose）

> 前置：读过 `DESIGN.md`。这是旁路由形态——**设备手动指网关 + DNS，不接管 DHCP，
> 不修改 fnOS 的网卡配置**。

**普通用户更推荐用飞牛应用中心安装 `.fpk`：**  
→ **[飞牛应用中心安装使用手册（FPK-USER-GUIDE.md）](./FPK-USER-GUIDE.md)**

本文面向：**SSH / Docker 项目导入、开发机推镜像、虚拟机验证**。

## GitHub Actions

分支推送、PR 和手动运行 CI 都只做检查。正式发布由 `release-fnos.yml` 在收到 `vX.Y.Z` 标签推送时触发。不会自动创建标签、安装到 NAS 或连接家庭网络。macOS 发布仍需单独手动触发。

1. 先确认仓库允许 Actions、Ubuntu x64 和 ARM64 托管运行器，且允许发布任务用 `GITHUB_TOKEN` 写入 Packages 和 Contents。若同名 GHCR 包已存在，在包的 Manage Actions access 中授予当前仓库写权限。私有仓库还需确认 ARM64 运行器可用性和计费。
2. 在 `main` 上准备版本，保持 FPK manifest、Makefile、根 Compose 和 Vite 默认版本一致。按既有流程更新 Web 产物。先推送分支并检查 CI，再对已进入 `main` 的目标提交推送单个正式标签。不要用同步全部标签的方式触发发布。预发布标签不触发此工作流。
3. 发布会重新运行 CI，校验实际打出的两个包及包内安装回调。两个原生运行器使用同一份新构建的 Web 文件，分别构建镜像并在断网容器里检查命令行与内核版本。只有最终发布任务具有写权限。镜像 OCI 版本为纯数字，供升级监护读取。
4. 发布任务拒绝已有或更低的稳定版本，按顺序推送版本架构标签、合并版本标签、核对双平台清单并更新 `latest`。Release 自动生成更新说明，附带 x86、arm 两个 FPK 和 `SHA256SUMS`。下载三个文件后运行 `sha256sum -c SHA256SUMS`。NAS 建议使用固定版本。
5. 首次发布后核对 GHCR 可见性。新包可能默认为私有，未授权的 NAS 无法拉取。可在 NAS 登录有读取权限的账户，或由维护者决定是否公开软件包。公开仓库和公开容器包是两项独立设置。

GHCR 和 GitHub Release 分步写入。中途失败时先核对版本标签、`latest` 和 Release 草稿。若尚未创建 Release，可在同一标签、同一提交重新运行完整流程。已有草稿或正式版会阻止重复发布，先核对附件与镜像再处理。不要移动已有标签。工作流中间产物保留三天，过期后需重新执行完整流程。

## 一、准备镜像

Linux 控制服务只嵌入 `internal/webui/dist-fnos`。修改前端后先运行 `make fnos-web` 并提交生成目录。`make web-build` 为上游桌面端保留，输出到独立的 `dist`。Docker 构建直接使用已提交的产物。

目标镜像为 `ghcr.io/tit1e/opensurge-fnos:v0.6.4`。如果尚未发布，请在项目根目录按 NAS 架构构建，再将镜像传入 NAS 并 `docker load`。在 NAS 上直接构建时无需传输。

```sh
# ARM 设备改用 linux/arm64
docker build --platform linux/amd64 -t ghcr.io/tit1e/opensurge-fnos:v0.6.4 .
docker save ghcr.io/tit1e/opensurge-fnos:v0.6.4 -o opensurge-image.tar
```

- **amd64** —— 飞牛主流的 N100 / N305 等 x86 机型
- **arm64** —— 飞牛 ARM 版（瑞芯微 / 全志 / 鲲鹏等），以及**在 Apple Silicon 虚拟机里
  跑 fnOS ARM 做验证**的场景（见文末「先在虚拟机里验证」）

生产环境用 `v0.6.4` 这样的固定版本，别用 `latest`——它会随下次推送变化。

镜像里不含任何私密信息：只打包了一份占位示例配置（`/usr/share/opensurge/`），
真实配置和 `control-token` 都在运行时挂载的卷里。

### 重新构建并推送

```bash
# 开发机上，token 需要 write:packages；用 gh CLI 最省事：
gh auth refresh -h github.com -s write:packages
gh auth token | docker login ghcr.io -u Tit1e --password-stdin

make docker-push                            # 单架构（构建机的架构）
make docker-push-multiarch VERSION=v0.6.4   # 双架构 + 合并 manifest，并把 latest 指过去
```

> **为什么多架构不用 `docker buildx --platform a,b` 一步到位**：buildx 的容器化
> builder 有自己的 buildkitd 配置，**继承不到 daemon 的 registry mirror**，
> 国内网络下拉 `golang` / `debian` 基础镜像会 EOF 失败。所以改成用默认 builder
> 分架构构建（走得到 mirror），再用 `imagetools create` 合并 manifest。

## 二、NAS 上准备目录

```bash
mkdir -p /vol1/docker/opensurge/{config,state}
cd /vol1/docker/opensurge
```

把 `examples/config.fnos.example.yaml` 复制成 `config/config.yaml`，改三处：

| 字段 | 怎么填 |
|---|---|
| `gateway.interface` / `gateway.upstream_interface` | `ip -br link` 看网卡名，两个填一样的 |
| `gateway.lan_ip` / `dns.listen` | NAS 在局域网里的 IPv4，两个填一样的 |

## 三、compose

把仓库的 `docker-compose.yml` 放到同目录，改掉 `image:`，然后：

- **走 fnOS 界面**：Docker → 项目 → 新建 → 导入 `docker-compose.yml`
- **走 SSH**：`docker compose up -d`

关键字段和它们为什么必须在：

| 字段 | 原因 |
|---|---|
| `network_mode: host` | 旁路由要看见真实网卡、要建 TUN、nftables 规则要作用在宿主网络栈上 |
| `cap_add: NET_ADMIN` | nftables 写规则、TUN 建接口 |
| `cap_add: NET_RAW` | ping 探测网关 |
| `cap_add: SYS_ADMIN` | **只为**把 `/proc/sys` remount 成可写。Docker 默认挂只读，网关启动时要写 `net.ipv4.ip_forward`；host 网络下不能用 `sysctls:`，`privileged` 又太宽 |
| `devices: /dev/net/tun` | mihomo 的 TUN 栈 |

## 四、打开控制面

推荐访问：

```text
http://<NAS-IP>:61767/enter
```

`/enter` 仅跳转到控制台，直接打开根地址也能登录。首次部署或从旧版升级时，使用 NAS 管理员权限读取 `state/store/initial-password`（权限 `0600`）。也可在 NAS 终端执行：

```sh
docker exec opensurge cat /var/lib/opensurge/store/initial-password
```

登录后在快捷设置中更改管理密码（12–128 个字符）。修改成功会撤销所有浏览器会话并移除初始密码文件。忘记密码时，先停止应用或容器，在数据卷 `state/store` 内将 `lan-access.json` 移到受保护的备份位置，再启动应用生成新的初始密码。保留其他配置和状态文件。使用反向代理时保留原始 Host（含非默认端口），由代理设置 `X-Forwarded-Proto`。仅在可信内网使用 HTTP。可选[可信局域网免密](FPK-USER-GUIDE.md#可信局域网免密可选)，默认关闭。

compose 需监听 `0.0.0.0`，且配置中 `gateway.lan_ip`（或环境变量
`OPENSURGE_BASE_URL`）与浏览器地址一致，否则 Host 校验失败。

手工签发 30 秒 bootstrap（调试）：

```bash
./scripts/fnos-gui-url.sh
```

### 安全边界

- **局域网可信**：所有浏览器入口均需认证；**不要端口转发到公网**。
- `control-token` 在 `state/store/control-token`（0600），用于运维 bootstrap API。
- 更严：只绑 `127.0.0.1` + SSH 隧道。
- **桌面入口**：`ui/config` 使用 `type: url`（浏览器打开，不做飞牛内嵌面板）。
- **FN Connect 域名（固定格式）**：`https://opensurge.<FNID>.fnos.net/`  
  控制面自动放行 Host `opensurge.<FNID>.fnos.net`，无需手写白名单。  
- **其它自定义域名 / 反代**：设置 `OPENSURGE_BASE_URL`，或
  `OPENSURGE_ALLOWED_HOSTS`（逗号分隔）。
- **Tailscale 访问**：支持此功能的控制服务启动时会读取 `config.yaml` 同目录的 `tailscale-host`。文件仅填写这台 NAS 的单个 Tailscale IPv4，建议 root 持有、0600。不要写网段、端口或域名。该选项不授予免密访问，不发布子网或出口。旧版 v0.4.8 仅使用环境变量；迁移后删除旧地址时还需同步清除环境变量并重建容器。

> 上游默认只绑 loopback；本项目用可选 `BaseURL` 支持「控制面在 NAS、浏览器在
> 另一台机器」。entrypoint 会从 `gateway.lan_ip` 自动推导 BaseURL。

### 重启后自动恢复旁路由

容器带 `restart: unless-stopped`，控制面会随 Docker 起来。旁路由默认也会自动恢复：
entrypoint 给 `opensurge-control` 加上 `--autostart-gateway`（可用
`OPENSURGE_GATEWAY_AUTOSTART=0` 关掉）。GUI 里主动停止后，重启保持停止。

这不是 fnOS 限制。旧行为是只起控制面，网关 runtime 在 reboot 后变成 interrupted，
必须在 GUI 先停再开。

## 五、设备侧

在要走代理的设备上手动设置：

- 网关 → NAS 的 IP
- DNS → NAS 的 IP

不要改路由器的 DHCP 下发（那会让全屋设备都走过来）。

## 排查

**打开 GUI 提示安全连接过期** —— 用 `/enter`；核对 `lan_ip`；`docker pull` 最新
`v0.6.4` 后重建容器。详见 [FPK-USER-GUIDE.md §9.1](./FPK-USER-GUIDE.md)。

**`ip_forward` 写入失败** —— compose 里少了 `cap_add: SYS_ADMIN`，或者 fnOS 的 Docker
版本不允许 remount。容器日志会直接打出提示。

**dnsmasq 起不来 / 53 端口被占** —— fnOS 自己可能有 DNS 服务占着 `0.0.0.0:53`。
本项目的 dnsmasq 用 `bind-interfaces` 只绑 `dns.listen` 那一个 IP，正常不冲突；
真冲突了先 `ss -lnup | grep :53` 看是谁占的。

**设备名只显示 IP + MAC，没有主机名** —— 已知降级，旁路由不接管 DHCP 就没有 lease
数据源。见 `DESIGN.md` 的「已知降级」。

**活跃设备为空，诊断里 sourceIP 全是 `198.18.0.1`** —— 下游没进 mihomo TUN，只剩
NAS 本机会话。确认 `transparent.tun_auto_redirect: true`（Linux 默认开；旧配置请补上），
重载/重启网关后让手机再产生流量，并跑：

```bash
LAN_PREFIX=192.168.1 ./scripts/check-lan-connections.sh
```

应出现 `192.168.x` 的 sourceIP；只有 `198.18.x` 说明仍在走内核 NAT 旁路。

**start 失败：`auto redirect: ... file exists`** —— mihomo `auto-redirect` 在部分内核
（常见 6.12+ nftables）上会 EEXIST。OpenSurge 启动 mihomo 时会设
`DISABLE_NFTABLES=true` 改走 iptables-legacy。若你仍看到该错误，请 pull 最新镜像；
临时也可在 config 里设 `tun_auto_redirect: false` 先让网关起来（旁路设备流量可能不进 TUN）。

**Web GUI 的网络配置页报 `网卡配置由 fnOS 系统设置管理`** —— 这是设计决策，不是 bug。
改 NAS 的 IP 请去 fnOS 系统设置。

## 停止

```bash
docker compose down
```

entrypoint 收到 SIGTERM 会先跑 `omg stop`，把 mihomo / dnsmasq 进程、nftables 表和
`ip_forward` 都还原。**别用 `docker kill`**——那会跳过清理，宿主上会留下
`table inet opensurge` 和打开的 `ip_forward`。真留下了就手动清：

```bash
nft delete table inet opensurge
sysctl -w net.ipv4.ip_forward=0
rm /vol1/docker/opensurge/state/state.json
```

---

## 附：先在虚拟机里验证（推荐首次部署前做）

不想拿真机冒险的话，可以先在 Apple Silicon Mac 上装一台 fnOS ARM 虚拟机跑一遍。
这比装普通 Debian 虚拟机更有价值——能一并验到 fnOS 特有的部分（Docker 项目导入、
fnOS 网络设置与 `ErrManagedByFnOS` 的交互）。

飞牛官方的 ARM 版明确支持苹果 M 系列的虚拟化环境，下载页有一个
**「UEFI ARM 安装镜像 ISO」**（标注「支持 此芯 P1 / 苹果M系列（虚拟化）」）：
<https://www.fnnas.com/download-arm>

> ARM 版目前是公测版，官方声明「请勿用于生产环境或存储唯一重要数据」。
> 拿来做一次性验证正合适，别拿它当真机用。

### 虚拟机配置

```bash
brew install --cask utm     # 免费开源
```

| 项 | 选什么 | 为什么 |
|---|---|---|
| 类型 | **虚拟化**（Virtualize），不是模拟 | 选错就是龟速，等于白验 |
| 内存 / CPU / 磁盘 | 4 GB / 4 核 / 40 GB | 够装系统 + 镜像 + 日志 |
| 网络 | **桥接**（Bridged） | 旁路由验的就是网络转发行为，NAT 会掩盖问题 |

桥接后虚拟机会从你家路由器拿到真实局域网 IP，和真机环境一致。

### 在虚拟机里跑

和真机流程完全相同，只是 `config.yaml` 里的网卡名和 IP 换成虚拟机的
（`ip -br addr` 查）。镜像是多架构的，`docker compose pull` 会自动拉 arm64 那份。

```bash
docker compose up -d
./scripts/smoke-fnos.sh --start-gateway
```

搞砸了删掉虚拟机重建即可，真机零风险。

### 虚拟机验不到的部分

- **真实硬件网卡的驱动行为**（虚拟机用 virtio）
- **x86 与 arm64 的架构差异**——不过本项目的 Go 代码不含架构相关逻辑，
  依赖的 `nft` / `ip` / `dnsmasq` 也都是 Debian 同源包
- **你家网络的实际拓扑**（虚拟机和真机可能在不同网段）
