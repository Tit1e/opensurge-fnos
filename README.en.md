<div align="center">
  <h1>OpenSurge for fnOS</h1>
  <p><strong>Use your fnOS NAS as an IPv4 gateway with per-device routing and DNS.</strong></p>
  <p>
  <a href="docs/fnos-port/FPK-USER-GUIDE.md">fnOS App Center guide</a> · <a href="docs/fnos-port/DEPLOY.md">Docker deployment</a>
    <a href="LICENSE"><img alt="GPL-3.0-only" src="https://img.shields.io/badge/license-GPL--3.0--only-2ea44f?style=flat-square"></a>
  </p>
  <p>
    <a href="README.md">简体中文</a> · <strong>English</strong>
  </p>
</div>

> ## ⚠️ This is the fnOS (FeiNiu NAS) port
>
> This branch ports the OpenSurge Go control plane to **fnOS (Debian 12 based)**,
> running as a **bypass-router gateway**. The control plane is synced to upstream
> **v0.3.6 Verdilion** (device workbench, connections page, policy workspace,
> Tailscale outbound, source snapshot export). Delivery:
>
> - Docker image `ghcr.io/tit1e/opensurge-fnos:v0.6.5` (`linux/amd64` + `linux/arm64`)
> - Optional **fnOS App Center `.fpk`** package (recommended for end users)
>
> | Audience | Doc |
> | --- | --- |
> | App Center install (`.fpk`) | **[FPK user guide (中文)](docs/fnos-port/FPK-USER-GUIDE.md)** |
> | Docker Compose / SSH | [DEPLOY.md](docs/fnos-port/DEPLOY.md) |
> | Port design | [DESIGN.md](docs/fnos-port/DESIGN.md) |
>
> Web GUI (LAN): `http://<NAS-IP>:61767/enter` — sign in with the initial credential from `state/store/initial-password` and change it in Quick Settings. Build or preload the matching image before installation.
> After a NAS/container reboot the bypass gateway restores itself from the last
> GUI start/stop intent; you do not need to press Start again.
>

The main router keeps serving DHCP. Point selected clients to the NAS for their gateway and DNS. Manage interfaces in fnOS. The NAS uses nftables and does not install the macOS desktop app.

### OpenSurge for fnOS v0.6.5

Unified sidebar preferences, mobile settings and sign-in forms. Improved dark mode and layouts for small screens and English labels.

### OpenSurge for fnOS v0.6.4

Refined the layout, spacing and visual hierarchy across the dashboard, ad blocking, AI health and traffic insights pages.

### OpenSurge for fnOS v0.6.3

GitHub checks use a public web endpoint with a same-target fallback. Inspect candidate times, streaks and selection decisions in Smart policies and AI health.

### OpenSurge for fnOS v0.6.2

Check the public Gemini web endpoint for other AI services. Denials and rate limits do not count as healthy responses.

### OpenSurge for fnOS v0.6.1

Smart policies support manual, monitor-only and managed routing. Streaming groups include synthetic throughput checks and passive quality observations.

### OpenSurge for fnOS v0.5.3

Smart AI groups now keep a verified node independently of regional latency tests. Failover and optional proactive selection remain available.

### OpenSurge for fnOS v0.5.2

AI endpoint rankings, opt-in same-region optimization and verified switch timings. Device and outbound usage history with optional new device alerts.

### OpenSurge for fnOS v0.5.1

Mobile navigation now has five pages. The overview header scrolls away. Find management tools in Settings and filter devices by online status.

### OpenSurge for fnOS v0.5.0

The mobile console adds a floating tab bar, policy sheets and pull-to-refresh on Overview. Desktop has a collapsible sidebar. Choose system, light or dark appearance. [Private HTTPS and PWA](docs/fnos-port/PWA.md) remain a separate installation.

### OpenSurge for fnOS v0.4.8

[Ad filtering](docs/fnos-port/ADBLOCK.md) adds feed management, timed pauses, domain lists, device overrides, recent blocks and seven-day counts.

### OpenSurge for fnOS v0.4.7

Check stable releases, receive Bark notifications and verify FPK downloads. Optional [host tools](docs/fnos-port/MAINTENANCE.md) support administrator-confirmed upgrades and subscription tunnel recovery.

### OpenSurge for fnOS v0.4.6

Run `make fnos-web` to build the browser-only Linux UI. The NAS leaves host networking and DHCP to fnOS and the primary router.

### OpenSurge for fnOS v0.4.5

The fnOS network page hides inactive DHCP pool fields. Run `omg --help` to view commands without loading a configuration.

### OpenSurge for fnOS v0.4.4

The web console, CLI help and setup instructions use fnOS terminology. Existing configurations, client names and subscription links are preserved.

### Home network and domain routing (fnOS v0.4.3)

The NAS dashboard brings together gateway activity, device traffic, subscriptions, AI health, resource use and notifications. Compare domain-only TUN TCP 443 predictions against live connections. Predictions do not resolve or visit the target or increment ad hits. Device, process, IP and connection timing may affect routing. Hit counts reset on rule reload. Container metrics require cgroup v2 and 100% CPU represents one core.

### Network checkup and subscription delivery (fnOS v0.4.2)

Run read-only gateway, DNS, routing, rule set, subscription and recent AI endpoint checks. Optional [delivery monitoring](docs/fnos-port/CHECKUP.md) checks local Sub-Store feeds, Cloudflare Tunnel readiness, certificates and both device profiles from the NAS. Alerts use the existing Bark subscription setting.

### AI quality and configuration history (fnOS v0.4.1)

Smart selectors check three consecutive slow responses (>3s), require two tests of a same-region alternative at least 30% faster, then recheck the new selection. Exit lookup via Cloudflare Trace is manual. Node scores rank alternatives only. Configuration history is separate from full archives created by the host upgrade guard. See the fnOS user guide for scope and recovery limitations.

### Bark notifications (fnOS v0.3.10)

Off by default. Store the official Bark device key (not a URL) via SSH in the application data directory at `state/store/bark-device-key` with permissions `0600`. Enable Notifications and confirm a test on the phone. Protect backups containing the key. The official Bark service receives the key and brief AI failover, recovery and stash/qsm freshness summaries, not node names, subscription URLs or raw logs. The queue and last 50 records are in memory only. Acceptance does not guarantee delivery.

### Local gateway recovery (fnOS v0.3.9)

The same-LAN DNS-only gateway checks both local DNS layers over UDP and TCP and verifies that the reported TUN interface is up. Three consecutive confirmed failures trigger a scoped repair, not a container restart. The Connectivity page reports observations and retries. Automatic repairs are limited to three per incident and three per rolling 30 minutes. External connectivity and AI responses are not restart signals.

### AI health (fnOS v0.3.8)

The gateway probes seven public web and API endpoints every 60 seconds through existing routes. Checks are enabled by default and can be paused per group. No credentials or model calls. Smart failover is opt-in per service and region. It checks up to three candidates after three consecutive transport or server failures, without changing the shared region group. Switching back to the regular region opts out. The 24-hour HTTP response rate includes challenges and denials; it does not measure model availability. Local records and settings live in `state/store/ai-health`.

[Upstream macOS documentation and development notes](README.mac.en.md)
