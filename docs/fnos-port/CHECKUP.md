# 网络体检和订阅分发监控

从飞牛版 v0.4.2 起，控制台的「网络体检」可单独使用。手动检查不计入告警，不刷新订阅、不写测速、不换节点。网页轮询只读取上一次结果，记录和连续次数在控制服务重启后清空。

体检检查网关、TUN、两级本地 DNS、IPv4 转发、内核订阅和混合端口的实际分流，无法证明其他终端的网关设置正确。广告项核对 REJECT 规则与非空规则集。AI 项读取最近三分钟的定时样本，明确命中当前智能出口的故障可额外探测一个同地区候选。

## 启用订阅分发巡检

分发监控默认关闭，适用于已有以下只读服务的主机。无需开放管理端口或挂载 Docker socket。

- 本机 `127.0.0.1:38327/ready` 提供 cloudflared 就绪连接数。内核运行配置中 stash 和 qsm 分别指向 `http://127.0.0.1:38324/share/sub/source` 和 `/share/sub/qsm`，参数为独立的 48 位小写十六进制 token、`target=ClashMeta`、`noFlow=true` 和可选的 `v=3`。
- 公网 HTTPS 入口使用 `/v1/<设备密钥>/config-all.yaml`，主配置包含规则及同一设备目录下的 `stash.yaml`、`qsm.yaml`。每份文件限 2 MiB，拒绝重定向。回测从 NAS 发起，不能验证手机蜂窝链路。比对保留节点顺序，忽略 YAML 排版与字段顺序。
- 由管理员在容器对应的 `state/store/delivery.json` 预置 `host` 和 `devices`。只放公共下载域名及 iphone、mac 两个独立的下载密钥。文件及包含它的完整备份均须保密。

下例在宿主机以 root 执行，将示例域名换成自己的域名，路径按安装位置调整。首次创建使用排他写入，轮换密钥时需同步更新此文件，移走文件即可停用巡检。

```sh
python3 -I -B - downloads.example.org /vol2/sub-tunnel/devices /vol2/@appdata/opensurge/state/store/delivery.json <<'PY'
import json, os, re, sys
host, source, dest = sys.argv[1:]
if host.endswith('.example.org') or not re.fullmatch(r'([a-z0-9][a-z0-9-]{0,62}\.)+[a-z]{2,24}', host):
    raise SystemExit('Check the download domain')
with open(source) as f:
    keys = json.load(f)
devices = {k: keys[k] for k in ('iphone', 'mac')}
if len(set(devices.values())) != 2 or not all(re.fullmatch('[a-f0-9]{48}', v) for v in devices.values()):
    raise SystemExit('Check device keys')
os.umask(0o077)
with open(dest, 'x') as f:
    json.dump(dict(host=host, devices=devices), f)
PY
```

每分钟重新读取配置并检查隧道和本地分享。每五分钟检查公网主配置和 TLS 证书（不足七天提醒），每十分钟检查二级订阅，每三十分钟比对内容。异常时每分钟完整复核，最多三个并发下载。连续三次异常后通过 Bark 订阅开关合并通知，已告警项均连续两次正常后提醒恢复。无法比对时标记证据不足。彻底断网时 Bark 可能无法送达。页面和 API 只展示状态、检查时间、计数及响应元数据。
