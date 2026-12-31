# OpenSurge for fnOS 安装使用手册

[广告过滤管理中心与旧配置迁移](ADBLOCK.md)

「系统更新」提供正式版检查和安装包校验。升级监护与订阅隧道自动恢复需要另外部署[宿主机维护工具](MAINTENANCE.md)。

面向 **在飞牛 NAS（fnOS）上通过应用中心本地安装 `.fpk` 包** 的用户。  
如果你更习惯纯 Docker Compose / SSH，请看 [DEPLOY.md](./DEPLOY.md)。

| 项 | 说明 |
| --- | --- |
| 产品 | OpenSurge for fnOS |
| 形态 | 旁路由透明代理网关（Docker host 网络） |
| 安装方式 | 飞牛应用中心 → 本地安装（`.fpk`） |
| 当前版本 | **0.5.1**（fpk 与 Docker 镜像 `v0.5.1` 一致） |
| 镜像 | `ghcr.io/tit1e/opensurge-fnos:v0.5.1`（`linux/amd64` + `linux/arm64`） |
| Web GUI 默认端口 | **61767** |
| 推荐入口 | `http://<NAS-IP>:61767/enter` |

## 手机控制台

底部五个入口为总览、策略、设备、防护和设置。总览右上角可临时切换外观，恢复跟随系统请进入设置里的「外观与语言」。账户与安全沿用现有登录保护。网络、订阅、体检、备份和升级入口都在设置页。

策略列表的分类按组名展示，不改变规则。批量检测按当前筛选范围去重，排除嵌套策略组和直连动作。设备列表的在线状态和下载速率来自网关观测，缺少样本时显示「—」。从设备详情进入防护时使用已应用的 IPv4 地址，需在主路由保留该地址。

## 1. 准备安装包

本分支用 `make fpk` 构建安装包。FPK 只包含部署配置和安装向导，不包含 Docker 镜像。未发布时请按 [Docker 部署指南](DEPLOY.md) 自行构建并预载对应架构的镜像。

## 2. 你将得到什么

- 在 NAS 上跑 mihomo + dnsmasq + nftables 的旁路由网关
- 浏览器 Web GUI：总览、网络、订阅源、设备、策略、连通性、诊断
- 设备侧：把 **网关 + DNS** 指到 NAS IP 即可走透明代理（不接管主路由 DHCP）

**不会做：**

- 不改 fnOS 系统网卡设置（请在「系统设置 → 网络设置」里改 NAS IP）
- 默认不接管全屋 DHCP（需要的设备手动指网关/DNS）

---

## 3. 安装前准备

### 3.1 确认 NAS CPU 架构

| 架构 | 选用安装包 |
| --- | --- |
| Intel / AMD（多数 N100、N305 等） | `opensurge_0.5.1_x86.fpk` |
| ARM64（瑞芯微、部分 ARM 飞牛机型等） | `opensurge_0.5.1_arm.fpk` |

两个 fpk 内容相同，仅 `manifest` 的 `platform` 字段不同；镜像是多架构的，运行时按 NAS 架构拉对应层。

### 3.2 网络与权限前提

- NAS 已接入局域网，并有稳定 IPv4（建议固定 IP 或 DHCP 预留）
- 能访问 Docker Hub / ghcr.io（若不能，见下文「离线导入镜像」）
- 应用会以 Docker 项目方式运行，需要：
  - `network_mode: host`
  - `NET_ADMIN` / `NET_RAW` / `SYS_ADMIN`
  - `/dev/net/tun`

### 3.3 自己构建安装包（可选）

普通用户请直接使用 [§1 下载](#1-下载应用安装包) 的 Release。  
开发者可在本仓库构建：

```bash
cd packaging/fnos
./scripts/gen-icon.sh    # 可选：刷新图标
./scripts/build.sh       # 生成 app.tgz
./build-fpk.sh all       # 生成 x86 + arm 两个 fpk
```

产物位于 `packaging/fnos/opensurge_0.5.1_{x86,arm}.fpk`。

---

## 4. 安装步骤（应用中心）

### 4.1 拉取 Docker 镜像

**在线（推荐）**

安装后容器会按 compose 拉取：

```text
ghcr.io/tit1e/opensurge-fnos:v0.5.1
```

仅在镜像已经发布且 NAS 有拉取权限时可用。

**离线**

在能访问 ghcr 的机器上：

```bash
# 按 NAS 架构二选一
docker pull --platform linux/amd64 ghcr.io/tit1e/opensurge-fnos:v0.5.1
# docker pull --platform linux/arm64 ghcr.io/tit1e/opensurge-fnos:v0.5.1

docker save ghcr.io/tit1e/opensurge-fnos:v0.5.1 -o opensurge-v0.5.1.tar
```

传到 NAS 后：

```bash
docker load -i opensurge-v0.5.1.tar
```

### 4.2 本地安装 fpk

1. 打开 **飞牛应用中心**
2. 左下角 **本地安装** / **手动安装**
3. 选择已下载的 `opensurge_0.5.1_x86.fpk` 或 `_arm.fpk`
4. 按安装向导填写：

| 字段 | 说明 | 建议 |
| --- | --- | --- |
| **Web GUI 端口** | 控制面监听端口 | 默认 `61767`，冲突再改 |
| **网关网卡名** | 旁路由绑定的网卡 | 向导默认 `eth0`；**若未改**，安装钩子会按默认路由与实际 IPv4 归属选择（支持 OVS）；也可填 `enp0s5` 等 |
| **NAS 局域网 IPv4** | 与浏览器访问 NAS 的 IP 一致 | 默认占位；**若未改**会自动探测；**必须与实际访问 IP 一致**，否则 Web 登录会失败 |

5. 完成安装后，在应用列表中 **启动** OpenSurge

安装钩子会：

- 在数据目录种子化 `config.yaml`（已有配置不会覆盖）
- 写入 compose 中的 `OPENSURGE_ADDR=0.0.0.0:<端口>`
- 尝试同步应用图标到包目录（见「图标」一节）

---

## 5. 首次打开 Web GUI

### 5.1 推荐入口

```text
http://<NAS-IP>:61767/enter
```

端口以向导填写为准。应用中心 / 桌面图标用 **外链**（`type=url`）在浏览器打开
`/enter`，不使用飞牛内嵌窗口面板。

### 5.2 登录与密码重置

`/enter` 仅跳转到控制台，直接打开根地址也能登录。首次部署或从旧版升级时，使用 NAS 管理员权限读取 `state/store/initial-password`（权限 `0600`）。也可在 NAS 终端执行：

```sh
docker exec opensurge cat /var/lib/opensurge/store/initial-password
```

登录后在快捷设置中更改管理密码（12–128 个字符）。修改成功会撤销所有浏览器会话并移除初始密码文件。忘记密码时，先停止应用或容器，在数据卷 `state/store` 内将 `lan-access.json` 移到受保护的备份位置，再启动应用生成新的初始密码。保留其他配置和状态文件。使用反向代理时保留原始 Host（含非默认端口），由代理设置 `X-Forwarded-Proto`。仅在可信内网使用 HTTP。

若仍提示「安全连接已过期」，请检查：

| 检查项 | 说明 |
| --- | --- |
| `gateway.lan_ip` | 必须等于你在地址栏用的 NAS IP（例如 `10.211.55.9`） |
| 端口 | 向导端口与 compose / 访问端口一致 |
| 容器是否运行 | `docker ps \| grep opensurge` |
| 浏览器 | 换无痕窗口，避免旧 cookie |
| 域名访问 | 见下一节「外网域名 / 反代」 |

### 可信局域网免密（可选）

默认关闭。仅适用于 `same_lan`。在 `config.yaml` 同目录创建 `lan-passwordless.cidr`（容器内默认 `/etc/opensurge/lan-passwordless.cidr`），仅写一行可信私网 IPv4 CIDR，重启应用生效。例如 `192.168.3.30/32` 只授权一台固定 IP 设备，`192.168.3.0/24` 授权整个网段。必须在配置的 LAN 范围内；文件缺失、格式错误或超出范围时仍要求密码。移走文件并重启即可关闭，切换网络前请先关闭。

用 `http://<gateway.lan_ip>:<管理端口>/enter` 直连。每个请求独立判断，不凭免密发放会话 Cookie；退出登录或修改密码不会关闭网段授权，修改密码仍要提供原密码。域名入口、来自 NAS 自身、其他网段或带转发头的请求仍走原认证。

**可信网段里的设备有管理权限，包括查看订阅和修改网络。** IP 不是设备身份。若路由器、反向代理或 VPN 把外部请求转换为可信客户端地址，且不保留域名或任何转发标记，服务无法分辨它与直连。此时不要启用，或仅授权不承担转发的固定客户端 `/32`。不要向公网映射管理端口。

### 5.2.1 外网域名（FN Connect 固定格式）

飞牛 **FN Connect** 给本应用的外网地址格式固定为：

```text
https://opensurge.<你的FNID>.fnos.net/
```

示例：`https://opensurge.abc123.fnos.net/`

控制面在局域网模式（已配置 BaseURL）下会 **自动放行** 匹配

```text
opensurge.<fnid>.fnos.net
```

的 Host（`fnid` 为单段 DNS 标签），无需再手填 `OPENSURGE_ALLOWED_HOSTS`。  
经 HTTPS / `X-Forwarded-Proto: https` 访问时，session cookie 会带 `Secure`。

| 入口 | 说明 |
| --- | --- |
| 局域网 | `http://<NAS-IP>:61767/enter` |
| FN Connect | `https://opensurge.<FNID>.fnos.net/` |
| 应用中心图标 | 浏览器打开上述地址（外链，非内嵌面板） |

**其它自定义域名 / 反代**（非 `*.fnos.net`）仍可用：

```bash
OPENSURGE_BASE_URL=http://192.168.1.21:61767
OPENSURGE_ALLOWED_HOSTS=opensurge.example.com,nas.local
```

或直接：

```bash
OPENSURGE_BASE_URL=https://opensurge.example.com
```

> 不要把 61767 明文 HTTP 直接映射到公网；FN Connect / 带 TLS 的反代优先。

### 5.3 调试：手工签发 30 秒 bootstrap 链接

```bash
# 在装有仓库脚本的机器上，或把 scripts/fnos-gui-url.sh 拷到 NAS
./scripts/fnos-gui-url.sh opensurge http://<NAS-IP>:61767
```

原理：读取容器内 `state/store/control-token`，调用  
`POST /api/v1/session/bootstrap`。日常使用优先 `/enter`，不必每次跑脚本。

### 5.4 安全说明

- 61767 在 host 网络上对局域网可见，属于 **内网可信** 模型  
- **不要**把该端口端口转发到公网（HTTP 明文）  
- 运维级 `control-token` 在容器卷 `.../state/store/control-token`（权限 0600）

---

## 6. 日常使用

### 6.1 启动 / 停止

- 应用中心：打开 / 停止 OpenSurge  
- 或 Docker：对容器 `start` / `stop` / `restart`  
  容器名默认 `opensurge`

停止时应走正常 stop（会清理网关状态）；避免 `docker kill`，以免留下 nft 表或 `ip_forward`。

### 6.1.1 NAS / 容器重启后旁路由会自动恢复

这不是飞牛系统限制。控制面容器会随 Docker `restart: unless-stopped` 起来，但旁路由（mihomo + nftables + TUN）以前要在 Web GUI 再点一次启动——重启后 `state.json` 属于上一次 boot，状态是 interrupted，必须先停再开。

现在控制面默认会：

1. 记住 GUI 里最后一次 **启动 / 停止** 意图（`state/store/gateway-desired.json`）
2. 容器起来后，若意图是运行（或还没有记录过意图），先清理残留 runtime，再自动 `start`
3. 若你在 GUI 里**主动停止**了网关，重启后保持停止

关闭自动恢复：给容器环境变量 `OPENSURGE_GATEWAY_AUTOSTART=0`。长期不用请停应用/容器，不要只关 GUI。

### 6.2 Web GUI 功能概览

| 页面 | 用途 |
| --- | --- |
| 总览 | 网关状态、流量趋势、快速启停入口 |
| 网络设置 | 拓扑与网关控制（宿主机网卡由 fnOS 管理，页内会有相应提示） |
| 代理与规则源 | 订阅 / profile 导入与刷新 |
| 设备 | 每设备策略登记与观察 |
| 策略 | 策略组、节点健康 |
| 连通性 | 本机 applied 路径探测 |
| 诊断 | doctor / 日志类信息 |

### 6.3 客户端（旁路由）

需要走代理的设备上设置：

- **网关** = NAS 局域网 IP  
- **DNS** = NAS 局域网 IP  

不要改主路由 DHCP 全局下发，除非你有意做全屋接管（进阶，见上游文档中的 DHCP 接管说明；fpk 默认旁路由种子配置）。

### 6.4 配置文件位置

以实际安装卷为准，常见：

| 内容 | 典型路径 |
| --- | --- |
| 应用数据（config / state） | `/var/apps/opensurge/var/` 或卷上 `@appdata/opensurge` |
| 运行目标（compose、ui） | `/vol1/@appcenter/opensurge/` 或 `/var/apps/opensurge/target/` |
| mihomo 配置 | 数据目录下 `config/config.yaml` |
| control-token | 数据目录 `state/store/control-token` |

首次安装若无配置，会从包内 `config.fnos.example.yaml` 种子化，并写入向导里的网卡名与局域网 IP。

### 6.5 修改端口 / 网卡 / IP

- **应用设置 / 配置向导**：可改 Web 端口；网卡与 IP 均保留占位值时不改主配置。明确修改时按实际 IPv4 归属校验，无法唯一匹配时不覆盖。
- 改完通常需要 **重启容器 / 应用** 才完全生效  
- `gateway.lan_ip` 变更后，请用 **新 IP** 访问 `/enter`

---

## 7. 升级与重装

从 v0.3.11 起，升级或保留数据重装以 `config.yaml` 的 `gateway.interface` 和 `gateway.lan_ip` 为准，同步 `.network` 与 `installer-variables`。即使网卡暂时离线也不改选其他接口。若容器写入的主配置为 root 私有，普通包账号只读取一致的已保存网络副本，按原 IPv4 唯一匹配实际接口，不放宽主配置权限。副本冲突或可读主配置无法解析时停止并提示检查；如 NAS 真正换了网卡，请在配置向导明确修改。首次安装时，默认路由网卡有唯一全局 IPv4 则选用，否则要求唯一候选或明确填写。

1. 停止应用，备份 `config`、`state`，确认对应镜像可用。若升级需要卸载，选择保留数据。
2. 安装新 fpk（版本号与镜像 tag 应一致，当前均为 `0.5.1` / `v0.5.1`）
3. 若镜像有更新：

   ```bash
   docker pull ghcr.io/tit1e/opensurge-fnos:v0.5.1
   # 然后重启 OpenSurge 容器 / 应用
   ```

4. **图标**：桌面图标一般随 `ui/images` 更新；应用中心列表若仍显示旧图标，多为 UI 缓存——强制刷新浏览器或无痕窗口。磁盘上确认：

   ```bash
   ls -la /var/apps/opensurge/ICON*.PNG /vol1/@appcenter/opensurge/ICON*.PNG
   # 新 64px 约 3–6KB；旧 OS 字标约 20KB
   ```

   也可用包内脚本（安装后路径可能在 `@appcenter`）：

   ```bash
   bash /vol1/@appcenter/opensurge/cmd/fix-appcenter-icons
   # 或
   bash packaging/fnos/scripts/fix-appcenter-icons.sh   # 拷到 NAS 后执行
   ```

---

## 8. 卸载

1. 应用中心 → 卸载 OpenSurge  
2. 向导可选择是否删除数据目录（默认保留配置便于重装）  
3. 可选清理镜像：

   ```bash
   docker rm -f opensurge 2>/dev/null || true
   docker rmi ghcr.io/tit1e/opensurge-fnos:v0.5.1
   ```

---

## 9. 故障排查

### 9.1 打开 GUI 提示「安全连接已过期」

| 步骤 | 操作 |
| --- | --- |
| 1 | 访问 `http://<NAS-IP>:<端口>/enter` |
| 2 | 确认 `config.yaml` 中 `gateway.lan_ip` = 地址栏 IP |
| 3 | `docker ps` / `docker logs opensurge` 看容器是否 healthy |
| 4 | 换无痕窗口，清掉旧 `opensurge_session` cookie |
| 5 | 镜像是否含 `/enter`：需使用匹配的 `v0.5.1` 构建，`docker pull` 后再 `up -d` |

### 9.2 容器起不来 / 不断重启

```bash
docker logs opensurge --tail 100
```

常见原因：

- 缺少 `config.yaml` 或 `lan_ip` / 网卡名错误  
- 无 `SYS_ADMIN` 且宿主 `ip_forward=0`  
- 镜像未拉取成功  

### 9.3 NAS 重启后旁路由没自动起来

1. `docker logs opensurge --tail 80` 里应有 `OpenSurge gateway autostart`
2. 确认环境变量 `OPENSURGE_GATEWAY_AUTOSTART` 不是 `0`
3. 若上次在 GUI 点过停止，这是刻意保持停止——再在总览里启动一次
4. 应用中心里 OpenSurge 是否在运行（容器本身也要起来）

### 9.4 网关启不来 / 无流量

```bash
docker exec opensurge omg doctor --config /etc/opensurge/config.yaml
docker exec opensurge omg status --config /etc/opensurge/config.yaml
ss -lnup | grep -E ':53|:61767'
```

- 53 被占：检查 fnOS 自身 DNS 与 `dns.listen` 是否只绑 NAS IP  
- TUN：确认设备映射 `/dev/net/tun`  
- 客户端是否已把网关/DNS 指到 NAS  

### 9.5 应用中心图标仍是旧的，但桌面已是新的

磁盘 `ICON.PNG` 已更新时，属于 **应用中心 UI 缓存**（飞牛已知现象）。  
强刷 / 无痕 / 重新登录；必要时执行第 6 节图标修复命令。

---

## 10. 路径与组件速查

| 组件 | 作用 |
| --- | --- |
| mihomo | 代理引擎、TUN、external-controller |
| dnsmasq | 旁路由下 DNS 转发（非全屋 DHCP 服务器） |
| nftables | NAT / 转发相关规则 |
| opensurge-control | Web GUI + Control API（默认 `0.0.0.0:61767`） |

安装包结构（简化）：

```text
opensurge_0.5.1_x86.fpk   # tar.gz
├── manifest
├── ICON.PNG / ICON_256.PNG      # 应用中心图标
├── cmd/                         # 生命周期 + fix-appcenter-icons
├── config/ privilege, resource
├── ui/ config + images          # 桌面入口
├── wizard/ install|config|uninstall
├── OpenSurge.sc
└── app.tgz                      # docker-compose + 配置模板 + ui
```

---

## 11. 相关文档

| 文档 | 内容 |
| --- | --- |
| [DEPLOY.md](./DEPLOY.md) | 纯 Docker Compose / 开发机推镜像 / 虚拟机验证 |
| [DESIGN.md](./DESIGN.md) | 移植方案与技术决策 |
| [packaging/fnos/README.md](../../packaging/fnos/README.md) | 开发者如何打 fpk |
| [仓库 README](../../README.md) | 产品能力与 CLI |

---

## 12. 快速检查清单

- [ ] 已准备对应架构的 fpk
- [ ] 选对 x86 / arm fpk  
- [ ] 镜像 `v0.5.1` 已 pull 或 docker load
- [ ] 向导端口、网卡、**lan_ip = 访问 IP**  
- [ ] 应用已启动，`docker ps` 可见 `opensurge`  
- [ ] 浏览器打开 `http://<NAS-IP>:61767/enter` 登录后能进总览
- [ ] 测试设备网关/DNS 已指向 NAS  
- [ ] 不要把 61767 暴露公网  


## 升级保护

飞牛同网段版本的「配置备份」在更改主配置、导入应用、设备策略、全局附加配置和 DNS 草稿前创建内容寻址快照。包含主配置、当前导入文件、标准路径设备策略、附加配置及 DNS 草稿；不是来源目录、密钥、日志、节点选择或运行进程的整机恢复。**快照可能含订阅凭据**，只限管理员保管，不对公网开放。相同内容合并，默认保留 20 份，调整份数从下次快照生效，只轮换本功能生成且校验通过的快照。恢复前再次备份并校验当前版本；跨拓扑需先停网关，不跨 Tailscale 身份配置恢复。恢复失败尝试还原原配置并沿用既有网关回退逻辑。

完整升级监护在 NAS 宿主机而非容器内运行，避免向 Web 服务授予 Docker socket 权限。仅适用于本文的 x86、单 Compose 服务、默认端口和路径部署。管理员先构建并核实新版镜像，核对旧包来源与摘要，再通过独立的受信任脚本启动一次性监护（Python 3.11 + 飞牛已有 PyYAML、dig、curl）：

```sh
sudo python3 -I -B -u packaging/fnos/scripts/upgrade-guard.py /安全目录/opensurge_旧版本_x86.fpk sha256:完整目标镜像ID --volume /vol2
```

保持进程运行或使用 systemd-run。可选 `--copy-to /vol1` 将完整归档另存已挂载的独立卷。出现 READY 后在 20 分钟内从应用中心安装；直接在应用中心点击安装不会自动启动宿主机脚本。归档含应用目录、旧镜像、旧包与策略选择，保存在指定卷 opensurge-backups 下，不自动删除。新容器出现后连续两次检查 DNS、TUN、网关和转发，另测实际代理。外网不可用本身不回滚；本地检查持续 120 秒失败且目标、原配置、启动意图、归档校验均一致才用旧镜像重建运行服务一次。安装器未启动目标、用户已停机、配置变化等情况只报告，不擅自覆盖。镜像回退不伪造应用中心包版本，需管理员用旧包核对恢复。Bark 网络通知启用时发送备份、升级和回退结果。

## AI 检测与评分

24 小时通用成功率、服务可达性、延迟、首字节、波动、失败次数和倍率权重依次为 30、25、15、10、10、5、5。各服务单独计算，低样本使用先验估计；通用数据按小时分桶、时间戳去重。连续三次通用失败暂时隔离，至少十分钟且最近两次成功后重新入选。仅排序智能服务备用，最多实测三名；优先机场加 5 分，倍率从名称推断，未知不剔除。手动出口查询只看当前成员到 Cloudflare 的出口，不保证所有目的地一致。七天趋势按预期匿名 HTTP 状态计算，旧数据不足不补造。自定义监控由管理员在 `state/store/ai-health/extra.json` 设置至多 6 项，例如 `[{"group":"GPT","host":"example.org"}]`；只允许受信任的公共域名，请勿配置内网地址。重启控制服务后检查 HTTPS 根路径，遵循既有路由，仅监控不切换。
