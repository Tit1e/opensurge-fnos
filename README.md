<div align="center">
  <h1>OpenSurge for fnOS</h1>
  <p><strong>把飞牛 NAS 变成可按设备分流的 Surge 风格全屋透明代理网关——以旁路由形态运行，Docker 交付</strong></p>
  <p>
    <img alt="fnOS / Debian 12" src="https://img.shields.io/badge/fnOS-Debian%2012-0b8f5f?style=flat-square">
    <img alt="linux/amd64 与 linux/arm64" src="https://img.shields.io/badge/linux%2Famd64%20%7C%20linux%2Farm64-multiarch-2188ff?style=flat-square&amp;logo=docker">
    <a href="LICENSE"><img alt="GPL-3.0-only" src="https://img.shields.io/badge/license-GPL--3.0--only-2ea44f?style=flat-square"></a>
  </p>
  <p>
    <strong>简体中文</strong> · <a href="README.en.md">English</a>
  </p>
</div>

> **这是 [OpenSurge-for-Mac](https://github.com/YTwsy/OpenSurge-for-Mac) 的 fnOS 移植分支。**
> 当前控制面已同步到上游 **v0.3.6 Verdilion**（设备工作台、连接页、策略工作区、Tailscale 出站、来源快照导出等）。
> 上游是 macOS 应用，本分支把它的 Go 控制面移到飞牛 NAS（fnOS，Debian 12 底）上跑。
> Docker / fpk 交付走 Linux 实现（nftables、`ip`）；macOS 桌面 App 源码保留在树里方便 rebase，但不打进 NAS 镜像。
> 下游 IPv6 packet path 依赖 macOS BPF，fnOS 旁路由暂不启用。

<div align="center">
  <p>
    <a href="docs/fnos-port/FPK-USER-GUIDE.md">飞牛应用中心安装手册</a> ·
    <a href="docs/fnos-port/DEPLOY.md">Docker 部署指南</a> ·
    <a href="docs/fnos-port/DESIGN.md">移植方案</a> ·
    <a href="#能力">能力</a> ·
    <a href="#每设备策略">每设备策略</a> ·
    <a href="#web-gui">Web GUI</a> ·
    <a href="#ai-agent-友好工作区">Agent 工作区</a>
  </p>
  <table width="100%">
    <tr>
      <td width="66%" valign="top">
        <img src="docs/images/opensurge-dashboard.png" width="100%" alt="OpenSurge 全屋网关主界面">
      </td>
      <td width="34%" valign="top">
        <img src="docs/images/opensurge-policies.png" width="100%" alt="OpenSurge 策略与节点健康页面">
        <br>
        <img src="docs/images/opensurge-devices.png" width="100%" alt="OpenSurge 每设备策略页面">
      </td>
    </tr>
  </table>
</div>

OpenSurge for fnOS 是把飞牛 NAS 变成 Surge 风格全屋透明代理网关的开源项目。
飞牛版支持 IPv4 旁路由。主路由继续提供 DHCP，接入设备使用稳定 IPv4，并将网关和 DNS 指向 NAS。飞牛版不接管 DHCP、不更改宿主机网卡或系统 DNS，也不提供 macOS 下游 IPv6 接管。

- 可导入已有的 mihomo 配置或订阅，保留原有节点、代理组和规则
- Web GUI 实时展示每台设备的连接、上下行流量和实际出口链

底层由 dnsmasq 提供 DNS 转发，mihomo 作为代理引擎，nftables 与 IPv4
forwarding 提供原生网关路径。

## 在飞牛上安装（推荐）

**普通用户：飞牛应用中心本地安装 `.fpk` 包**

1. 运行 `make fpk` 生成 x86 和 ARM 包。安装前须确保对应镜像已发布或已预载至 NAS，详见[部署指南](docs/fnos-port/DEPLOY.md)。
2. 应用中心 → 本地安装 → 按向导填端口 / 网卡 / 局域网 IP
3. 启动应用后浏览器打开：`http://<NAS-IP>:61767/enter`  
   NAS / 容器重启后旁路由会按上次 GUI 启停意图自动恢复，不必每次再点一次启动。

完整步骤、客户端设置、故障排查见  
**[飞牛应用中心安装使用手册](docs/fnos-port/FPK-USER-GUIDE.md)**。

开发者打 fpk：`packaging/fnos/README.md`。  
纯 Docker Compose / 推镜像：`docs/fnos-port/DEPLOY.md`。

这个仓库也被有意设计成一个
[AI Agent 友好工作区](#ai-agent-友好工作区)：项目知识与代码一起版本化，高风险
网络行为有可执行的证据门槛，Virtual Lab 与真实设备产生的证据会回流到下一轮工程
循环。

<details>
  <summary><strong>十张图带你了解 OpenSurge</strong></summary>

  <p>左右滚动查看完整图文。</p>

  <pre><img src="docs/promo/xiaohongshu/final-10/01-cover.png" width="240" alt="OpenSurge for Mac 介绍封面"><img src="docs/promo/xiaohongshu/final-10/02-pain-points.png" width="240" alt="全屋网络的常见痛点"><img src="docs/promo/xiaohongshu/final-10/03-dhcp-explainer.png" width="240" alt="DHCP 工作原理"><img src="docs/promo/xiaohongshu/final-10/04-default-gateway.png" width="240" alt="默认网关工作原理"><img src="docs/promo/xiaohongshu/final-10/05-device-routing.png" width="240" alt="按设备分流"><img src="docs/promo/xiaohongshu/final-10/06-network-modes.png" width="240" alt="OpenSurge 网络模式"><img src="docs/promo/xiaohongshu/final-10/07-dhcp-takeover-steps.png" width="240" alt="DHCP 接管步骤"><img src="docs/promo/xiaohongshu/final-10/08-device-egress.png" width="240" alt="设备出口策略"><img src="docs/promo/xiaohongshu/final-10/09-dashboard.png" width="240" alt="OpenSurge 控制面板"><img src="docs/promo/xiaohongshu/final-10/10-closing.png" width="240" alt="OpenSurge for Mac 结语"></pre>
</details>

## 能力

**通过 Web GUI 管理**

- 通过浏览器访问本地 Web GUI，查看状态、接收网络恢复提醒；
- 在一个控制面中完成订阅导入、网络设置、设备分流、节点健康、连通性检查与诊断；
- 支持域名嗅探、自定义 DNS、区分同名订阅节点测速，以及代理内核异常恢复。

fnOS 部署后，Web GUI 默认在 **`http://<NAS-IP>:61767/enter`**（端口可在安装向导中修改）。
首次登录或升级请读取 `state/store/initial-password`，登录后在快捷设置修改密码。不要把控制端口暴露到公网。
详见 [飞牛应用中心安装手册](docs/fnos-port/FPK-USER-GUIDE.md) 与 [Docker 部署指南](docs/fnos-port/DEPLOY.md)。

**OpenSurge for fnOS v0.6.5**

统一侧栏快捷设置、移动端设置和登录表单的外观，改善深色模式、窄屏和英文界面布局。

**OpenSurge for fnOS v0.6.4**

调整飞牛控制台首页、广告拦截、AI 健康和流量洞察等页面的视觉层级，统一卡片、排版与间距。

**OpenSurge for fnOS v0.6.3**

GitHub 改用公开站点和静态资源做同目标对照。智能策略和 AI 健康现在都能查看主动优选的候选耗时、连续达标次数与保留原因。

**OpenSurge for fnOS v0.6.2**

修复其他 AI 的无凭据探测，改用 Gemini 公开站点验证入口可达性，拒绝与限流不计为健康。

**OpenSurge for fnOS v0.6.1**

智能策略中心支持手动、仅监控和智能托管。海外流媒体分组、合成下载与被动质量统计见[智能策略说明](docs/fnos-port/SMART.md)。

**OpenSurge for fnOS v0.5.3**

AI 智能组在验证当前节点后保持独立出口，普通地区测速不再带动 AI 出口切换。[工作方式](docs/fnos-port/INSIGHTS.md)

**OpenSurge for fnOS v0.5.2**

AI 入口质量历史、同地区主动优选和切换复测对比。新增设备和出口流量分析及新设备提醒。[统计与开关说明](docs/fnos-port/INSIGHTS.md)

**OpenSurge for fnOS v0.5.1**

移动端采用总览、策略、设备、防护、设置五个主页面。首页品牌区随内容滚动。次级管理入口集中到设置，设备列表支持按在线状态筛选。

**OpenSurge for fnOS v0.5.0**

手机端新增悬浮导航、策略抽屉与总览下拉刷新，电脑端支持折叠侧栏。外观可跟随系统，或手动选择浅色和深色。可选的 [私有 HTTPS 和 PWA](docs/fnos-port/PWA.md) 需单独部署。

**OpenSurge for fnOS v0.4.8**

[广告过滤管理中心](docs/fnos-port/ADBLOCK.md) 支持规则源、临时暂停、黑白名单、设备例外、拦截记录与七天趋势。已有规则可继续使用。

**OpenSurge for fnOS v0.4.7**

新增系统更新、Bark 新版提醒和安装包校验。可选的 [宿主机维护工具](docs/fnos-port/MAINTENANCE.md) 支持管理员确认升级和订阅隧道自动恢复。

**OpenSurge for fnOS v0.4.6**

飞牛控制台独立构建，排除桌面窗口和菜单栏资源。网卡由 fnOS 管理，主路由提供 DHCP。开发时运行 `make fnos-web`，打包运行 `make fpk`。

**OpenSurge for fnOS v0.4.5**

飞牛网络设置隐藏未使用的 DHCP 地址池。`omg --help` 可直接查看命令帮助。

**OpenSurge for fnOS v0.4.4**

统一飞牛控制台、命令行帮助和安装文档的产品名称。网络提示按 NAS 的 IPv4 旁路由模式展示，保留设备名称、订阅地址和现有配置。

**家庭网络总览与域名路由查询（飞牛版 v0.4.3）**

首页汇总实时流量、活跃设备、网关、订阅、AI、资源与通知。输入域名可对照当前规则预测和同域名的活跃连接。预测采用 TUN TCP 443，不解析域名、不访问目标，不计入广告命中次数。设备、进程、目的 IP 及实际连接建立时间可能影响结果。规则命中计数随内核规则重新加载而重置。容器 CPU 以单核为 100%，资源指标依赖 cgroup v2。

**网络体检和订阅分发监控（飞牛版 v0.4.2）**

在「网络体检」检查网关、TUN、DNS、转发、实际分流、广告规则、内核订阅和近期 AI 入口。可选的 [Sub-Store 与 Cloudflare Tunnel 巡检](docs/fnos-port/CHECKUP.md) 分别回测两台设备的配置及节点，使用现有 Bark 订阅开关。

**AI 评分和升级保护（飞牛版 v0.4.1）**

智能组启用后，连续三次同出口预期响应首字节超过 3 秒，备用节点两次独立验证均不超过 3 秒、且比原三次最快值至少快 30%，才尝试切换；切后沿实际路径复测，不达标则尝试回退。保留原有硬故障保护。手动探测不会换路。质量排行用于同地区候选，不改共享测速组。出口查询仅按按钮时由所选节点请求 Cloudflare Trace。

「配置备份」保存应用配置历史，升级前完整镜像归档另由宿主机工具执行。请参阅 [飞牛升级保护及恢复边界](docs/fnos-port/FPK-USER-GUIDE.md#升级保护)。

**Bark 消息通知（飞牛版 v0.3.10）**

默认关闭。在 iPhone 的 Bark 开启通知，将官方服务的设备 Key（不是整个 URL）通过可信 SSH 通道存入宿主机应用数据目录 `state/store/bark-device-key`，权限 `0600`。打开「消息通知」启用并发送测试，确认手机收到。更换或撤销密钥前先关闭通知，保护包含该文件的备份。局域网免密用户能操作通知开关和测试，不能通过 API 读取密钥或替换收件人。

推送通过 HTTPS POST 到 `api.day.app/push`，Bark 服务端可看到设备 Key 和通知摘要，不发送节点名、订阅链接或原始日志。覆盖 AI 智能切换结果、网络自愈状态和 stash/qsm 更新时效。每分钟读取运行内核；超过两个更新周期或列表为空连续三次提醒一次，连续两次正常后通知恢复。不检测公网隧道或绕过 Sub-Store 缓存。发送队列和最近 50 条记录仅驻留内存，网络错误、429 或服务端异常最多重试两次，不保证离线送达。

**本地网络自愈（飞牛版 v0.3.9）**

在「连通性」查看检查结果、连续异常次数、上次恢复尝试和冷却截止时间。飞牛同网段旁路由每 5 秒检查一次：内核明确启用 TUN 时核对本机接口；通过受管 `.invalid` TXT 策略分别查询 Mihomo 和 dnsmasq 的 UDP、TCP 端口。只检测本地服务，不代表外网或节点可用。

同一层连续 3 次超时或拒绝连接后，先在生命周期锁内复核。内核正常时只重启异常的 dnsmasq；内核 DNS 故障、应存在的 TUN 网卡消失或未 UP 时只重启 Mihomo。沿用已有的进程退出及控制器拒绝连接恢复逻辑。所有自动动作共用每次事故 3 次、滚动 30 分钟 3 次的上限；不重启容器或 NAS，不改路由器、转发开关或用户策略。遇到配置漂移、身份不明或观测失败时不因该观测强制重启。

**AI 健康（飞牛版 v0.3.8）**

网关运行时，控制服务每 60 秒通过当前混合代理检查 ChatGPT、Claude、Antigravity 共 7 个公开入口。默认开启，可在「AI 健康」按组暂停，或手动检查单个入口。探测会产生网络流量，让目标看到当前出口 IP，不提交密钥、Cookie 或对话，不调用模型。默认只监控；原有 URLTest 仍可独立选路。

**同地区故障切换（默认关闭）**：在「AI 健康」或「策略」为 GPT、Claude、Antigravity 分别选择 `智能切换 · 服务 · 地区`。要求现有服务为 select，显式引用有 filter、使用订阅的 JP 日本、US 美国或 HK 香港 url-test 组。地区以现有筛选规则为准，不验证 IP 地理位置。首次使用跟随该地区组，之后记住独立选择；退出请改回普通策略。关闭自动检查仅暂停切换，不重置节点。

同一入口、同一出口连续 3 次定时超时、连接/TLS 错误或 5xx 才会尝试。无出口证据时保守跳过；人机验证、限流、单纯变慢、手动检查均不触发。按通用测速取最多 3 个同组备用成员，用定制内核单独访问故障入口。只有符合预期才改该服务的独立子组，不断开已有连接。

复测失败且仍持有原选择时回退。每服务冷却 30 分钟，每小时最多两次，不主动切回。近 24 小时的结果保存在 `state/store/ai-health/switches.json`。切换日志不可读写时暂停切换。

24 小时响应率表示收到 HTTP 响应的比例，不等于账号或模型可用率。API 401、Google 后端根路径 404、人机验证和限流分别标注。代理隧道耗时从开始到 CONNECT 成功，TLS 是握手阶段，首字节从请求开始计时。出口链来自本次连接，不用当前策略反推；无法匹配时标为未捕获。历史和开关保存在 `state/store/ai-health`，历史按小时轮换，界面只展示最近 24 小时，不保存响应正文。

**网关与代理**

- 启停 DHCP/DNS、mihomo、nftables NAT 与 IPv4 forwarding，并带 rollback；
- 通过 mihomo `mixed-port` 提供显式代理；
- 通过 mihomo TUN 提供 Linux 透明代理；
- 在不改变下游设备的前提下，为本机经 TUN/显式代理的新连接切换
  **规则 / 全局 / 直连**；
- 设备可以用稳定的 IPv4 登记，MAC 可选，支持独立出口策略。

**可观测性**

- 把活跃会话流量归属到 DHCP 设备或同 LAN 的静态登记/当前观察设备，显示每设备
  连接数、实时上下行速率、累计字节与占主要流量的 mihomo 出口链；
- 集中检测代理节点可达性/延迟，并从健康视图切换已应用的 Selector；
- 通过 applied mihomo mixed-port 和当前本机模式探测固定真实服务目录，展示
  三轮中位延迟、命中规则与实际出口链；
- 查看与切换策略组、查看 imported proxy/rule provider 状态、查看当前连接；
- 输出文本/JSON 形式的 status / doctor / logs / snapshot，并收集允许局部失败的
  JSON snapshot 供诊断与 UI 使用。

**安全与验证**

- 配置校验、TUN-only 透明代理、rollback 与明确的恢复契约；
- 在接触普通 LAN 前，先用隔离的虚拟 LAN lab 验证高风险网络行为。

## 每设备策略

一个 mihomo 进程可以对已登记的 LAN 设备应用独立策略。可以根据经过网关的流量和邻居表登记设备。
身份信息充分的设备会生成各自的 mihomo selector group 和 `SRC-IP-CIDR` 规则。可选 JSON
策略文件让每台设备要么跟随网关规则，要么在
全局规则之前走设备专属 selector；它也支持 `REJECT` 这类设备专属动作，以及按
域名/IP/协议/端口/rule-provider 叠加的规则覆盖。dedicated 模式下，本地/私有目标
保持直连。本机的规则 / 全局 / 直连开关不改变这些下游规则；详见
[本机流量模式](docs/local-mac-routing.zh-CN.md)。

OpenSurge 有意不内置家庭模板或第三方规则列表；策略内容由操作者提供，空 starter
文件也是合法配置。JSON 模型、优先级、CLI 命令和验证边界见
[每设备策略覆盖](docs/device-policy.zh-CN.md)。

## Web GUI

部署到 fnOS 后直接用浏览器访问，不需要装客户端。开发构建：

```sh
make web-install
make control-build
./bin/opensurge-control --config examples/config.example.yaml
```

交付走 Docker 镜像 + 可选 fpk 包装：

- 镜像：`ghcr.io/tit1e/opensurge-fnos:v0.6.5`（多架构）
- 推镜像：`make docker-push-multiarch VERSION=v0.4.8`（调试用 `make docker-push-dev`）
- 用户安装：见 [飞牛应用中心安装手册](docs/fnos-port/FPK-USER-GUIDE.md)
- Compose 手工部署：见 [Docker 部署指南](docs/fnos-port/DEPLOY.md)

控制面默认监听 **`0.0.0.0:61767`**（与安装向导端口一致）。局域网模式通过
`/enter` 默认要求密码，可选[可信局域网免密](docs/fnos-port/FPK-USER-GUIDE.md#可信局域网免密可选)。运维级 `control-token` 在数据卷
`state/store/control-token`。请只在可信内网暴露，不要做端口转发。
架构与安全边界见 [Web GUI 架构](docs/gui-architecture.zh-CN.md)。

Web GUI 内置 applied 配置 + 当前本机模式的连通性页面，并提供 Net.Coffee 的
独立浏览器本机检测入口；两者都不会被描述成下游设备网关规则或 DHCP/DNS/TUN 路径
已经验收。

[上游 macOS 安装包流程](README.mac.md)

## 透明代理

fnOS 移植版使用 TUN 作为透明代理路径。mihomo `redir-port` 和 nftables TCP 重定向暂未启用，
当前 Linux 构建专注 TUN 模式。请保持 `mihomo.redir_port` 和 `pf.redirect_tcp_to` 为 `0`，
并通过 `transparent.mode: "tun"` 启用透明代理。

OpenSurge 不会在启动前根据现有 TUN 或公网路由猜测冲突。实际启动会等待 mihomo
运行时确认 TUN ready；失败时给进程短暂清理窗口、回滚网关运行时，并根据实际
TUN 错误补充冲突路由的接口/网关信息。默认不支持两个全局 TUN 同时占有公网路由。

## mihomo profile

OpenSurge for fnOS 可以渲染托管的 mihomo 配置，也可以导入已有 mihomo profile。
在 imported 模式下，OpenSurge 仍然接管 LAN 绑定、`allow-lan`、DNS 监听与
fake-IP 网段、TUN、`external-controller` 和 runtime 路径等网关关键字段。导入的
profile 会贡献 `proxies`、`proxy-providers`、`proxy-groups`、`rule-providers`、
`rules`，以及不改变网关边界的 DNS 解析器/过滤字段。保留
`nameserver-policy`、`proxy-server-nameserver`、`fake-ip-filter` 等字段，可以让依赖
专用 DNS 的代理节点域名继续正确解析，同时不允许 profile 替换网关 DNS 监听或
TUN DNS 契约。

```yaml
mihomo:
  profile_mode: "imported"
  profile: "./profiles/home.yaml"
```

相对形式的 `mihomo.profile` 会基于 OpenSurge 配置文件所在目录解析。导入的
`proxy-providers` 和 `rule-providers` 内部如果有相对 `path:`，会基于被导入的
mihomo profile 所在目录解析。OpenSurge 会渲染 `profile.store-selected: true`，
让 mihomo 可以跨重启保存策略组选择。

启动网关服务前，可以先预览最终生成的 mihomo 配置：

```sh
go run ./cmd/omg doctor --config examples/config.imported-profile.example.yaml
go run ./cmd/omg render-mihomo --config examples/config.example.yaml
go run ./cmd/omg render-mihomo --config examples/config.imported-profile.example.yaml
```

当 `mihomo.binary` 指向已安装的 mihomo 二进制时，可以使用
`validate-mihomo`。它会渲染最终配置，并运行 mihomo 自己的 `-t` 校验，但不会
启动网关服务。

```sh
go run ./cmd/omg validate-mihomo --config examples/config.imported-profile.example.yaml
```

## CLI 使用方式

下面的命令适合开发、自动化和诊断。Docker / fpk 部署用户可以通过 Web GUI
（`http://nas-ip:61767/enter`）管理网关。

### 状态与诊断

```sh
go run ./cmd/omg doctor --config examples/config.example.yaml
go run ./cmd/omg status --config examples/config.example.yaml
go run ./cmd/omg status --config examples/config.example.yaml --format json
go run ./cmd/omg logs --config examples/config.example.yaml --tail 50 --format json
go run ./cmd/omg snapshot --config examples/config.example.yaml --tail 50 --format json
```

### 策略、设备与 Provider

```sh
go run ./cmd/omg policies --config examples/config.imported-profile.example.yaml
go run ./cmd/omg policy-select \
  --config examples/config.imported-profile.example.yaml \
  --group Proxy \
  --policy DIRECT

# 网关本机规则 / 全局 / 直连（不会改变下游设备）：
go run ./cmd/omg local-routing \
  --config examples/config.imported-profile.example.yaml
go run ./cmd/omg local-routing-set \
  --config examples/config.imported-profile.example.yaml \
  --mode global \
  --policy Proxy

# 配置 device_policy.file 后：
go run ./cmd/omg devices --config ./config.yaml --format json
go run ./cmd/omg device-policy-select \
  --config ./config.yaml \
  --device alice-phone \
  --slot default \
  --policy DIRECT

go run ./cmd/omg connections \
  --config examples/config.imported-profile.example.yaml \
  --format json
go run ./cmd/omg providers \
  --config examples/config.imported-profile.example.yaml \
  --format json
go run ./cmd/omg provider-update \
  --config examples/config.imported-profile.example.yaml \
  --provider demo-provider \
  --format json
```

### 配置渲染

```sh
go run ./cmd/omg render-mihomo --config examples/config.example.yaml
go run ./cmd/omg validate-mihomo \
  --config examples/config.imported-profile.example.yaml
```

### 网关生命周期

以下操作会修改 DHCP、DNS、nftables、IPv4 forwarding 或 mihomo 运行状态，需要 `sudo`：

```sh
sudo go run ./cmd/omg start --config examples/config.example.yaml --format json
sudo go run ./cmd/omg reload --config examples/config.example.yaml --format json
sudo go run ./cmd/omg restart-mihomo --config examples/config.example.yaml --format json
sudo go run ./cmd/omg stop --config examples/config.example.yaml --format json
```

补充说明：

- `policy-select` 会读取 live mihomo 策略组，并在发送切换请求前拒绝未知 group 或
  policy；
- `provider-update --provider <name>` 会请求 mihomo 刷新指定 proxy provider，并返回
  刷新后的 provider 状态；
- `logs --tail N --format json` 会返回最近的 dnsmasq 和 mihomo 日志行，并标出每个
  日志文件的存在状态和读取错误；
- `snapshot --format json` 会聚合 status、doctor、leases、日志、策略组、连接和
  provider 状态；mihomo API 失败不会阻止其余 snapshot 返回；
- `restart-mihomo` 只重启代理核心，不会停止 dnsmasq、卸载 nftables 规则、恢复 IPv4 forwarding
  或修改本机网络设置；
- `--format json` 会保留非零失败退出码，并在 stderr 输出结构化错误。成功的 `start`
  和 `stop` 会返回包含 `command`、`ok` 和 `config_path` 的 payload。

## AI Agent 友好工作区

OpenSurge 把仓库本身也视为工程系统的一部分，而不只是存放代码的地方。目标是让
产品意图、网络安全规则、运行时证据与积累下来的项目知识，都能被人类贡献者和
Coding Agent 直接理解和使用。

### Harness Engineering：设计 Agent 周围的工程环境

这个工作区实践了
[Harness Engineering](https://openai.com/index/harness-engineering/) 的核心思想：
Agent 是否可靠，不只取决于模型，还取决于模型周围的上下文、约束、工具、可观测性
与验收门槛。

- `AGENTS.md` 是精简的入口地图：它定义产品身份、硬性网络不变量，并告诉 Agent
  针对不同任务必须继续阅读哪些文档。
- [`docs/agent-wiki/`](docs/agent-wiki/README.md) 以渐进披露的方式提供架构、决策与
  验证上下文，避免每个任务都从全仓库重新拼装心智模型。
- `status`、`doctor`、`logs`、`snapshot` 等机器可读 CLI，加上确定性的 `make`
  入口与保留的 artifacts，让 Agent 能直接观察正在运行的系统。
- 配置校验、只允许 TUN 的透明代理、rollback、隔离 Lab 与明确的恢复契约，把安全
  指引变成可以执行和检查的边界。

### Loop Engineering：用可执行证据闭环

OpenSurge 实践
[Loop Engineering](https://addyosmani.com/blog/loop-engineering/) 的核心：设计一套
能够反复执行、观察、验证、恢复，并把结果带入下一轮的系统，而不是依赖一次写得很
漂亮的 prompt。

```text
目标 + 约束
    ↓
AGENTS.md → Agent Wiki → 事实来源
    ↓
实现 → 快速测试 → Virtual LAN Lab
    ↓
ADB 辅助或人工真实设备验证
    ↓
日志 + artifacts + 清理/恢复证据
    ↓
可复用知识回写 sources/ 与 wiki/
    ↺
```

这些验证层互相补充：

- `make test` 与聚焦的 UI/控制面 gate 构成快速内循环。
- 基于 Lima + socket_vmnet 的 Virtual LAN Lab，把需要权限的 DHCP、DNS、nftables/NAT、
  forwarding、TUN、策略、rollback 与清理行为放进可复现的隔离环境，不冒险干扰
  普通 LAN。
- 真实设备与 same-LAN/same-WiFi runner 负责闭合物理拓扑循环。ADB 可以收集
  Android 路由、DNS 与连通性证据，网关侧同时关联 dnsmasq/mihomo 日志；当操作者
  需要保留手机侧直接控制时，也支持人工检查点。
- 对 DHCP 接管等高风险流程，恢复本身就是验收的一部分。流量探针成功，但路由器、
  网关或客户端无法回到已知正常状态，仍不能算闭环完成。

Virtual Lab 不能替代真实设备行为，一次真机 smoke 也不能替代确定性的 Lab gate。
每个门槛究竟允许支持什么结论，见
[验证契约](docs/agent-wiki/wiki/concepts/validation-gates.md)。

### Agent Wiki：外置的项目记忆

[Agent Wiki](docs/agent-wiki/wiki/index.md) 融入了 LLM Wiki 思想：把可复用的长期记忆
从短暂的上下文窗口移到小型、版本化、带来源的知识层中。

- `docs/agent-wiki/sources/` 保存稳定的项目简报、决策与验证契约。
- `docs/agent-wiki/wiki/` 把来源材料整理成短小、互相链接的页面，让 Agent 按任务
  渐进加载。
- `.codex/hooks.json` 在本机安装 Session Wiki hook 后，把 session 延续与 compaction
  接入项目本地记忆，同时不把私有 session 状态提交到仓库。

这个知识层只收录可复用、已经验证的内容；一次性日志、临时输出、未经验证的猜测和
普通 TODO 不进入 Agent Wiki。

## 许可证

OpenSurge for fnOS 自有代码以及未另行声明的资产采用
[GNU General Public License version 3 only](LICENSE)（`GPL-3.0-only`）。随包分发的
第三方程序与库继续保留各自许可证；详见
[第三方声明](THIRD_PARTY_NOTICES.md)，其中包含内置 mihomo、dnsmasq 准确版本的
对应源码链接。

## 安全

`start` 和 `stop` 需要用 `sudo` 运行，因为它们会管理 DHCP、nftables 和 IPv4
forwarding。运行时文件会写入配置文件中的 `runtime.dir`。

## 开发流程

分支推送和 PR 自动运行 Go 静态检查、竞态测试、Lab 单元测试、前端测试、飞牛 Web 构建、双架构交叉编译和 FPK 校验。推送与 `main` 中版本一致的正式标签 `vX.Y.Z` 时，再构建双架构镜像并发布到 GHCR 和 GitHub Releases。详见[自动发布说明](docs/fnos-port/DEPLOY.md#github-actions)。桌面构建仅在手动运行 CI 时执行，macOS 安装包发布也改为在版本标签上手动触发。

在提交或评审高风险网络改动前，请本地运行 `make lab-test`。这包括 DHCP、
DNS、mihomo 启动/配置渲染、nftables 规则、forwarding/rollback 行为、网关生命周期、
lab 脚本，以及会影响运行时流量的示例配置。除非有专用 Linux runner 能提供同样
受控的主机权限和网络隔离，否则虚拟 LAN lab 应保持为本地、夜间或手动门禁。

使用 `make lab-test-tun` 验证支持的透明代理路径。该测试会让客户端不配置代理，
并要求 mihomo 日志中出现通过 TUN inbound 观察到的直连 HTTPS 请求。修改
mihomo profile 导入或 overlay 行为时，使用
`make lab-test-tun-imported-profile`；它会用 imported profile fixture 跑同一个
TUN 门禁。修改 imported provider 或会影响透明 TUN 流量的策略选择行为时，使用
`make lab-test-tun-imported-egress`；它会使用本地 HTTP provider 和受控 HTTP
CONNECT proxy，证明 `policy-select` 可以把 TUN 出口路径在 `DIRECT` 与受控代理
之间切换。

修改网关本机规则 / 全局 / 直连、`open-surge/mac-*` 选择器或本机/下游隔离时，
使用 `make lab-test-tun-local-routing`。它会分别证明本机 Global 可使用受控代理而
下游仍按网关规则直连，以及本机 Direct 可绕过代理而下游仍使用网关代理。

修改 MAC 租约、每设备 selector 或设备覆盖的数据路径时，使用
`make lab-test-tun-device-policy`。它会证明两个客户端获得各自的固定租约、可独立
选择不同的 TUN 出口，并验证设备级域名 `REJECT` 生效。域名/协议规则编译、模板和
HTTP/MRS rule-provider 配置由单元测试覆盖；不需要为每条操作者规则运行 Lab。

策略组控制面和机器可读 CLI 改动优先使用 `make policy-control-test`。它会启动真实
mihomo 二进制，但不使用 sudo、dnsmasq、nftables 或 TUN，并通过 live external-controller
API 检查 `policies`、`policy-select`、mihomo 重启后的策略选择恢复、通过
mixed-port 进行的本机/私网 `DIRECT` 保护、专用 local-routing 三模式控制，以及
`connections`、`providers`、针对 file 与 HTTP proxy provider 的 `provider-update`
和 `snapshot`；其中也会验证未知 policy 和内部组会被普通 `policy-select` 拒绝。

使用 `make same-lan-start-tun` 和 `make same-lan-adb-check` 验证窄范围的同
LAN 默认网关 smoke。这个 gate 会保持 DHCP disabled，要求 TUN，并通过 ADB 检查
一台默认网关和 DNS 指向网关 LAN IP 的 Android 测试设备。需要先验证单个域名的
真实代理出口时，可以配合 `OMG_SAME_LAN_*` 上游代理环境变量使用
`make same-lan-start-tun-proxy`，例如先测 `api.ipify.org`，再讨论完整订阅导入。
更接近真实设备路径的 imported provider 策略切换 smoke 使用
`make same-lan-start-tun-imported-egress` 和
`make same-lan-adb-check-imported-egress`：它会导入 provider-backed `TunEgress`
group，并把同 LAN TUN 流量从 `DIRECT` 切到受控本地 HTTP CONNECT proxy。这些 gate
不宣称已经具备全 LAN 上线能力或真实远端订阅出口。
如果明确不使用 ADB，也可以通过人工 Android 浏览器探针收集同一 imported egress
证据；见[`tests/same-lan/README.zh-CN.md`](tests/same-lan/README.zh-CN.md#不使用-adb-的手动手机检查)。

对于专门测试 Wi-Fi，路由器 DHCP 已由人工关闭后，可使用
`make same-wifi-dhcp-start-imported-egress`，让 Android 以 DHCP 模式重新加入，再运行
`make same-wifi-dhcp-adb-check-imported-egress`。这个独立高风险 runner 使用
`gateway.mode: "same_wifi_dhcp"`，要求显式提供受保护的静态地址列表和路由器 DHCP
已关闭的操作确认。其 stop gate 会验证 OpenSurge 清理，但路由器 DHCP 与客户端自动
获取仍需人工恢复；详见
[`tests/same-lan/WIFI-DHCP-RUNNER.zh-CN.md`](tests/same-lan/WIFI-DHCP-RUNNER.zh-CN.md)。

## 虚拟 LAN lab

集成 lab 会用两个轻量 Linux 客户端测试真实的 macOS 网关。Lima 提供客户端，
socket_vmnet 创建一个没有竞争 DHCP 服务器的隔离二层主机网络。测试覆盖 DHCP、
DNS、ICMP/NAT、直连 HTTPS，以及通过 mihomo `mixed-port` 的显式 HTTPS。

```sh
make lab-install
make lab-up
sudo -v
make lab-test
make lab-test-tun
make lab-test-tun-imported-profile
make lab-test-tun-imported-egress
make lab-test-tun-device-policy
make lab-down
```

一次性安装器会添加一个 root 拥有、功能固定的网络 helper，并添加一个很窄的
sudoers 规则，只允许启动、停止和查看 lab 网络状态。网关二进制本身不会获得免密
root 权限；端到端测试前请用 `sudo -v` 刷新 sudo ticket。拓扑、安全检查和排障
步骤见 `tests/lab/README.zh-CN.md`。
