import { useCompactLayout } from '../hooks/useCompactLayout'
import {
  Activity,
  ArrowDownToLine,
  ChevronRight,
  DatabaseBackup,
  Globe,
  Layers,
  MonitorSmartphone,
  Network,
  Power,
  Radar,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Stethoscope,
  Waypoints,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { api, request } from '../api'
import { DeviceTrafficPanel } from '../components/DeviceTrafficPanel'
import { GatewayHealthCard } from '../components/GatewayHealthCard'
import { useDeviceTraffic } from '../hooks/useDeviceTraffic'
import { t } from '../i18n'
import { formatBytes, formatRate } from '../trafficFormat'
import type { Overview } from '../types'
import { watchVisibleRefresh } from '../visibility'
import { labels, type Response as AI } from './AIHealthPage'
import { names, states, type Report } from './CheckupPage'
import { status, type Snapshot as Bark } from './NotificationsPage'
import { DomainLookup } from './DomainLookup'
import { NetworkPulse } from './NetworkPulse'
import './nas-dashboard.css'

type Stats = {
  at: number
  blocked_today?: number
  cpu_us: number | null
  memory: number | null
  started?: number
  ad?: { hits: number; disabled: boolean }
  cpu?: number
}
type Info = { ai?: AI; report?: Report; bark?: Bark; stats?: Stats }
type Area =
  | 'usage'
  | 'sources'
  | 'network'
  | 'checkup'
  | 'ai-health'
  | 'policies'
  | 'diagnostics'
  | 'notifications'
  | 'backups'
  | 'adblock'
  | 'connectivity'
  | 'devices'
type Props = {
  overview: Overview | null
  go: (page: Area, target?: 'control' | 'bottom') => void
  refresh: () => Promise<void>
  onOpenConnections: (owner?: string) => void
}
const when = (at?: number) => (at ? new Date(at * 1000).toLocaleString() : '—')
const age = (at: number) => Date.now() / 1000 - at
const duration = (sec: number) => `${Math.floor(sec / 3600)} h ${Math.floor((sec % 3600) / 60)} min`
const value = <T,>(r: PromiseSettledResult<T>) => (r.status === 'fulfilled' ? r.value : undefined)
const recoveryLabels: Record<string, string> = {
  idle: '空闲',
  recovering: '恢复中',
  observing: '观察中',
  failed: '恢复失败',
  paused: '已暂停',
  healthy: '正常',
  process_missing: '内核异常',
  controller_refused: '控制器拒绝连接',
}
const actions = {
  check: '一键体检',
  ai: '检查 AI',
  nodes: '检测全部节点',
  feeds: '刷新全部订阅',
  backup: '立即备份',
}
type Action = keyof typeof actions
const actionIcons: Record<Action, typeof Stethoscope> = {
  check: Stethoscope,
  ai: Sparkles,
  nodes: Radar,
  feeds: RefreshCw,
  backup: DatabaseBackup,
}

function ServiceRows({ ai }: { ai?: AI }) {
  if (!ai) return <p>{t('暂不可用')}</p>
  return (
    <>
      {['GPT', 'Claude', 'Antigravity'].map((group) => {
        const mode = ai.modes?.[group]
        const rank = ai.ranking?.[group]?.find((x) => x.id === mode?.current)
        const targets = ai.targets.filter((x) => x.group === group)
        const latest =
          targets.find(
            (x) =>
              x.latest &&
              !['ok', 'auth_required', 'edge_only', 'challenge'].includes(x.latest.status) &&
              age(x.latest.at) < 180,
          ) ?? targets[0]
        const sample = latest?.latest
        const fresh = sample && age(sample.at) < 180 && ai.enabled[group]
        const periods = latest?.hourly ?? []
        const total = periods.reduce((sum, p) => sum + p.total, 0)
        const ok = periods.reduce((sum, p) => sum + p.ok, 0)
        const good = fresh && ['ok', 'auth_required', 'edge_only'].includes(sample.status)
        return (
          <div key={group} className="nd-row">
            <div>
              <div className="nd-row-title">
                <b>{group}</b>
                <span className={`nd-pill ${good ? 'ok' : fresh ? 'wait' : 'muted'}`}>
                  {fresh
                    ? t(labels[sample.status] ?? sample.status)
                    : t(ai.enabled[group] ? '暂无近期样本' : '未开启')}
                </span>
              </div>
              <small>
                {rank?.name || mode?.selected || '—'} {rank && ` · ${rank.provider} · ${rank.score}/100`}
              </small>
              <small>
                {latest?.host} · {when(sample?.at)}
              </small>
            </div>
            <div className="nd-row-metric">
              <b>{fresh && sample.first_ms ? `${sample.first_ms} ms` : '—'}</b>
              <small>24 h · {total ? `${Math.round((100 * ok) / total)}%` : '—'}</small>
            </div>
          </div>
        )
      })}
    </>
  )
}

function Delivery({ report }: { report?: Report }) {
  if (!report?.scheduled.length) return <p>{t('等待采样')}</p>
  const rows = report.scheduled
  return (
    <>
      {['settings', 'tunnel', 'local', 'iphone', 'mac', 'certificate'].map((k) => {
        const items = rows.filter((x) => x.id.split('.')[0] === k)
        if (!items.length) return null
        const issue =
          items.find((x) => !['ok', 'unknown'].includes(x.state)) ?? items.find((x) => x.state === 'unknown')
        const stale = items.some(
          (x) =>
            age(x.at) >
            (x.id.includes('.compare.')
              ? 1920
              : x.id.endsWith('.config') || x.id === 'certificate'
                ? 420
                : ['tunnel', 'local'].includes(k)
                  ? 150
                  : 720),
        )
        const detail = issue
          ? [
              issue.id
                .split('.')
                .slice(1)
                .map((v) => t(names[v] ?? v))
                .join(' · '),
              issue.code && `HTTP ${issue.code}`,
            ]
              .filter(Boolean)
              .join(' · ')
          : k === 'certificate' && items[0].expiry
            ? `${t('到期时间')} ${new Date(items[0].expiry * 1000).toLocaleDateString()}`
            : k === 'tunnel'
              ? `${items[0].count ?? 0} ${t('条连接')}`
              : `${items.length} ${t('项检查')}`
        return (
          <div key={k} className="nd-row">
            <div>
              <b>{t(names[k])}</b>
              <small>{detail}</small>
            </div>
            <div className="nd-row-metric">
              <span className={`nd-pill ${issue || stale ? 'wait' : 'ok'}`}>
                {issue ? t(states[issue.state] ?? issue.state) : stale ? t('采样已过期') : t('正常')}
              </span>
              <small>{when(issue?.at ?? Math.min(...items.map((x) => x.at)))}</small>
            </div>
          </div>
        )
      })}
    </>
  )
}

export function NASDashboard({ overview, go, refresh, onOpenConnections }: Props) {
  const mobile = useCompactLayout() && import.meta.env.MODE === 'fnos'
  const { traffic, history, error } = useDeviceTraffic()
  const [info, setInfo] = useState<Info>({})
  const [busy, setBusy] = useState<Action>()
  const [feedback, setFeedback] = useState('')
  const serial = useRef(0)
  const mounted = useRef(false)
  const load = useCallback(async () => {
    const id = ++serial.current
    const [ai, report, bark, resources] = await Promise.allSettled([
      request<AI>('/api/v1/ai-health'),
      request<Report>('/api/v1/checkup'),
      request<Bark>('/api/v1/bark'),
      request<Stats>('/api/v1/dashboard'),
    ])
    if (id !== serial.current) return
    setInfo((old) => {
      const prev = old.stats,
        next = value(resources)
      const cpu =
        prev &&
        next &&
        prev.cpu_us != null &&
        next.cpu_us != null &&
        next.at > prev.at &&
        next.cpu_us >= prev.cpu_us
          ? (next.cpu_us - prev.cpu_us) / (next.at - prev.at) / 10
          : undefined
      return { ai: value(ai), report: value(report), bark: value(bark), stats: next && { ...next, cpu } }
    })
  }, [])
  useEffect(() => {
    mounted.current = true
    const stop = watchVisibleRefresh(load, 15000)
    return () => {
      mounted.current = false
      serial.current++
      stop()
    }
  }, [load])
  const { stats, ai, report, bark } = info
  const feeds = overview?.providers.proxy_providers.filter((p) => p.vehicle_type.toUpperCase() === 'HTTP') ?? []
  const st = overview?.status,
    recovery = overview?.mihomo_recovery
  const running = st?.gateway === 'running' || st?.gateway === 'degraded'
  const active = running && traffic && !traffic.connection_error && !error ? traffic : null
  const ad = overview?.providers.rule_providers.find((x) => x.name === 'global-adblock')
  const bad = report?.scheduled.filter((x) => !['ok', 'disabled'].includes(x.state)) ?? []
  async function run(key: Action) {
    if (busy) return
    setBusy(key)
    setFeedback('')
    try {
      let message = t('操作完成')
      const post = { method: 'POST', body: '{}' }
      if (key === 'check') {
        await request('/api/v1/checkup/tests', post)
        if (mounted.current) go('checkup')
        return
      }
      if (key === 'backup') {
        await request('/api/v1/backups', post)
        message = t('已保存')
      }
      if (key === 'ai') {
        await request('/api/v1/ai-health/tests', post)
        message = t('AI 检查完成')
      }
      if (key === 'feeds') {
        const results = await Promise.allSettled(feeds.map((p) => api.refreshProvider(p.name)))
        message = `${t('订阅刷新成功')} ${results.filter((x) => x.status === 'fulfilled').length}/${feeds.length}`
      }
      if (key === 'nodes') {
        const list = (await api.proxyHealth()).proxies
          .filter((n) => n.probeable && !n.role && !n.selected)
          .map((n) => n.probe_id || n.name)
        if (!list.length) throw Error()
        let ok = 0
        for (let i = 0; i < list.length; i += 128) {
          const r = await api.testProxyHealth(list.slice(i, i + 128))
          ok += r.results.filter((x) => x.status === 'reachable').length
        }
        message = `${t('节点可达')} ${ok}/${list.length}`
      }
      if (mounted.current) {
        setFeedback(message)
        await Promise.all([refresh(), load()])
      }
    } catch (e) {
      setFeedback(
        (e as { code?: string }).code === 'busy'
          ? t('正在巡检或操作过于频繁，请稍后再试。')
          : t('操作未完成，请稍后重试。'),
      )
    } finally {
      setBusy(undefined)
    }
  }
  const latestRate = history.at(-1)
  const activeConnections = active
    ? active.totals.active_connections + active.gateway_local.active_connections + active.unclassified_connections
    : undefined
  const onlineDevices = active?.devices.filter((x) => x.online).length
  const heading = (name: string, page: Area) => (
    <header>
      <h2>{t(name)}</h2>
      <button className="nd-link" onClick={() => go(page)}>
        {t('查看详情')} ↗
      </button>
    </header>
  )
  const actionButtons = (
    <div className="nd-actions">
      <button
        className="nd-ghost nd-power"
        disabled={!st || (!running && st.gateway !== 'stopped' && st.runtime_state !== 'interrupted')}
        onClick={() =>
          go('network', st?.runtime_state === 'interrupted' ? 'control' : running ? 'bottom' : undefined)
        }
      >
        <Power size={14} aria-hidden="true" />
        <span>{t(st?.runtime_state === 'interrupted' ? '安全清理旧状态' : running ? '停止网关' : '启动网关')}</span>
      </button>
      {(Object.keys(actions) as Action[]).map((key) => {
        const Icon = actionIcons[key]
        return (
          <button
            className={key === 'check' ? 'primary nd-primary-action' : 'nd-ghost'}
            key={key}
            disabled={
              !!busy || (!running && key !== 'backup' && key !== 'check') || (key === 'feeds' && !feeds.length)
            }
            onClick={() => void run(key)}
          >
            <Icon size={14} aria-hidden="true" />
            <span>
              {t(actions[key])}
              {busy === key ? ' …' : ''}
            </span>
          </button>
        )
      })}
    </div>
  )
  return (
    <div className="nd">
      <header className="nd-head">
        <div className="nd-head-title">
          <div className="nd-head-line">
            <h1>{t(mobile ? '家庭网络' : '家庭网络总览')}</h1>
            {!mobile && (
              <span className={`nd-pill ${running ? 'ok' : 'muted'}`}>
                <i className="nd-dot" aria-hidden="true" />
                {t(running ? '正在运行' : st?.gateway ?? '—')}
              </span>
            )}
          </div>
          <small>
            {t(overview?.topology === 'same_lan' ? '旁路由模式' : '网关运行时间')} · {t('网关运行时间')}{' '}
            {running && stats?.started ? duration(Math.max(0, stats.at / 1000 - stats.started)) : '—'}
          </small>
        </div>
        {mobile ? (
          <svg className="m-router" viewBox="0 0 120 84" fill="none" aria-hidden="true">
            <defs>
              <linearGradient id="edge" x2=".2" y2="1">
                <stop stopColor="#d2e6ff" />
                <stop offset="1" stopColor="#749be7" />
              </linearGradient>
              <linearGradient id="lid" x2="1" y2="1">
                <stop stopColor="white" />
                <stop offset="1" stopColor="#d7e7ff" />
              </linearGradient>
            </defs>
            <ellipse cx="61" cy="69" rx="49" ry="11" fill="var(--blue)" opacity=".09" />
            <ellipse cx="61" cy="67" rx="39" ry="8" fill="var(--blue)" opacity=".15" />
            <path
              d="M19 47Q19 43 29 41L90 41Q102 42 102 48V59Q102 65 90 66L63 71Q58 72 52 71L29 66Q19 64 19 59Z"
              fill="url(#edge)"
            />
            <path
              d="M26 42 52 36Q61 34 70 36L96 42Q110 46 96 51L68 58Q58 60 49 57L26 51Q12 47 26 42Z"
              fill="url(#lid)"
              stroke="#fff"
            />
            <ellipse cx="60" cy="46" rx="19" ry="5" fill="#cee0fd" />
            <path
              d="M37 16Q60-2 83 16M44 24Q60 11 76 24M52 32Q60 25 68 32"
              stroke="var(--blue)"
              strokeWidth="5"
              strokeLinecap="round"
            />
            <circle cx="60" cy="40" r="3" fill="var(--blue)" />
            <path d="m29 57 12 3" stroke="#6285cc" strokeWidth="2" strokeLinecap="round" />
            <circle cx="86" cy="59" r="2.5" fill="#087859" />
          </svg>
        ) : (
          actionButtons
        )}
      </header>
      {feedback && (
        <div className="nd-feedback" role="status">
          {feedback}
        </div>
      )}
      {overview?.warnings.map((x) => (
        <div className="notice warn" key={x}>
          {x}
        </div>
      ))}
      {!!bad.length && (
        <button className="nd-alert" onClick={() => go('checkup')}>
          {t('订阅巡检需关注')} ·{' '}
          {bad
            .map((x) =>
              x.id
                .split('.')
                .map((k) => t(names[k] ?? k))
                .join(' · '),
            )
            .join(' / ')}{' '}
          →
        </button>
      )}
      {!mobile && (
        <div className="nd-kpi-strip">
          <button
            className="nd-kpi"
            onClick={() => (import.meta.env.MODE === 'fnos' ? go('usage') : onOpenConnections())}
          >
            <div className="nd-kpi-top">
              <span className="nd-kpi-icon blue">
                <ArrowDownToLine size={15} aria-hidden="true" />
              </span>
              <span>{t('下载')}</span>
              <span className="nd-kpi-arrow">↗</span>
            </div>
            <strong className="nd-kpi-num">{active && latestRate ? formatRate(latestRate.download) : '—'}</strong>
            <small>
              ↑ {t('上传')} {active && latestRate ? formatRate(latestRate.upload) : '—'}
            </small>
          </button>
          <button className="nd-kpi" onClick={() => onOpenConnections()}>
            <div className="nd-kpi-top">
              <span className="nd-kpi-icon violet">
                <Waypoints size={15} aria-hidden="true" />
              </span>
              <span>{t('活跃连接')}</span>
              <span className="nd-kpi-arrow">↗</span>
            </div>
            <strong className="nd-kpi-num">{activeConnections ?? '—'}</strong>
            <small>{t('实时流量')}</small>
          </button>
          <button className="nd-kpi" onClick={() => go('devices')}>
            <div className="nd-kpi-top">
              <span className="nd-kpi-icon teal">
                <MonitorSmartphone size={15} aria-hidden="true" />
              </span>
              <span>{t('在线设备')}</span>
              <span className="nd-kpi-arrow">↗</span>
            </div>
            <strong className="nd-kpi-num">{onlineDevices ?? '—'}</strong>
            <small>{t('设备')}</small>
          </button>
          <button className="nd-kpi" onClick={() => go('adblock')}>
            <div className="nd-kpi-top">
              <span className="nd-kpi-icon green">
                <ShieldCheck size={15} aria-hidden="true" />
              </span>
              <span>{t('今日拦截')}</span>
              <span className="nd-kpi-arrow">↗</span>
            </div>
            <strong className="nd-kpi-num">{stats?.blocked_today?.toLocaleString() ?? '—'}</strong>
            <small>{ad ? `${ad.rule_count.toLocaleString()} ${t('条规则')}` : t('广告过滤')}</small>
          </button>
        </div>
      )}
      <div className="nd-grid os-overview">
        <div className="os-traffic">
          <NetworkPulse
            analysis={import.meta.env.MODE === 'fnos' ? () => go('usage') : undefined}
            history={history}
            available={!!active}
            connections={activeConnections}
            open={() => onOpenConnections()}
          />
          {mobile && (
            <div className="os-stats">
              <button onClick={() => go('devices')}>
                <MonitorSmartphone />
                <span>
                  <b>{onlineDevices ?? '—'}</b>
                  <small>{t('在线设备')}</small>
                </span>
              </button>
              <button onClick={() => go('adblock')}>
                <ShieldCheck />
                <span>
                  <b>{stats?.blocked_today?.toLocaleString() ?? '—'}</b>
                  <small>{t('今日拦截')}</small>
                </span>
              </button>
            </div>
          )}
        </div>
        {mobile && (
          <section className="m-health section">
            <header>
              <h2>{t('网关状态')}</h2>
              <button className="nd-link" onClick={() => go('checkup')}>
                {t('网络体检')} →
              </button>
            </header>
            {(
              [
                [Activity, '代理内核', st?.mihomo?.split(' (')[0], 'diagnostics'],
                [Globe, 'DNS', st?.dhcp, 'network'],
                [Network, 'TUN', st?.tun, 'connectivity'],
                [
                  Layers,
                  '订阅节点',
                  overview ? String(feeds.reduce((sum, p) => sum + p.proxy_count, 0)) : undefined,
                  'sources',
                ],
              ] as const
            ).map(([Icon, label, text, to]) => (
              <button className="m-row" key={label} onClick={() => go(to)}>
                <span className="m-icon">
                  <Icon size={17} />
                </span>
                <strong>{t(label)}</strong>
                <small>{text ? t(text === 'running' ? '正在运行' : text === 'ready' ? '就绪' : text) : '—'}</small>
                <ChevronRight size={15} />
              </button>
            ))}
          </section>
        )}
        {!mobile && (
          <div className="nd-gateway">
            <header>
              <h2>{t('网关状态')}</h2>
              <button className="nd-link" onClick={() => go('checkup')}>
                {t('网络体检')} →
              </button>
            </header>
            <GatewayHealthCard overview={overview} nas />
          </div>
        )}
      </div>
      {mobile && (
        <section className="section m-ai">
          {heading('AI 服务', 'ai-health')}
          <ServiceRows ai={ai} />
        </section>
      )}
      {mobile && (
        <details className="section m-more">
          <summary>
            {t('接管模式')} · {t('配置状态')}
          </summary>
          <GatewayHealthCard overview={overview} nas />
        </details>
      )}
      {mobile && actionButtons}
      <DomainLookup />
      <div className="nd-grid">
        {!mobile && (
          <section className="section">
            {heading('AI 服务', 'ai-health')}
            <ServiceRows ai={ai} />
          </section>
        )}
        <section className="section">
          {heading('订阅与节点', 'diagnostics')}
          {feeds.map((p) => (
            <div className="nd-row" key={p.name}>
              <div>
                <b>{p.name}</b>
                <small>{p.updated_at ? new Date(p.updated_at).toLocaleString() : '—'}</small>
              </div>
              <div>
                <b>
                  {p.proxies.filter((n) => n.alive).length} / {p.proxy_count}
                </b>
                <small>{t('可用节点')}</small>
              </div>
            </div>
          ))}
          {!feeds.length && <p>{t('暂无订阅数据')}</p>}
          <div className="nd-row">
            <div>
              <button onClick={() => go('adblock')}>{t('广告过滤')} →</button>
              <small>{ad ? `${ad.rule_count} ${t('条规则')}` : '—'}</small>
            </div>
            <div>
              <b>{stats?.ad?.disabled ? t('未开启') : (stats?.ad?.hits ?? '—')}</b>
              <small>{t('本轮规则命中')}</small>
            </div>
          </div>
          <button onClick={() => go('policies')}>{t('节点与策略')} →</button>
        </section>
      </div>
      <div className="nd-grid">
        <section className="section">
          {heading('订阅分发定时巡检', 'checkup')}
          <Delivery report={report} />
        </section>
        <section className="section">
          {heading('网关与资源', 'connectivity')}
          <div className="nd-row">
            <b>{t('本地巡检')}</b>
            <span>
              {t(recoveryLabels[recovery?.local ?? ''] ?? recovery?.local ?? '—')} ·{' '}
              {t(recoveryLabels[recovery?.state ?? ''] ?? '—')}
            </span>
          </div>
          <div className="nd-row">
            <b>{t('最近自愈')}</b>
            <span>
              {recovery?.last_attempt
                ? `${t(states[recovery.last_reason ?? ''] ?? recoveryLabels[recovery.last_reason ?? ''] ?? recovery.last_reason ?? '')} · ${new Date(recovery.last_attempt).toLocaleString()}`
                : '—'}
            </span>
          </div>
          <div className="nd-row">
            <b>{t('容器 CPU · 单核基准')}</b>
            <span>{stats?.cpu != null ? `${stats.cpu.toFixed(1)}%` : '—'}</span>
          </div>
          <div className="nd-row">
            <b>{t('容器内存')}</b>
            <span>{stats?.memory != null ? formatBytes(stats.memory) : '—'}</span>
          </div>
          <div className="nd-row">
            <b>{t('最近体检')}</b>
            <span>{when(report?.manual?.[0]?.at)}</span>
          </div>
          <button onClick={() => go('backups')}>{t('配置历史')} →</button>
        </section>
      </div>
      <section className="section">
        {heading('最近通知', 'notifications')}
        {!bark?.events?.length && <p>{t(!bark ? '暂不可用' : bark.settings.enabled ? '暂无通知' : '未开启')}</p>}
        {bark?.events?.slice(0, 3).map((e, i) => (
          <div className="nd-row" key={i}>
            <div>
              {e.body}
              <small>{when(e.at)}</small>
            </div>
            <span className={`nd-pill ${e.status === 'accepted' ? 'ok' : e.status === 'failed' ? 'bad' : 'muted'}`}>
              {t(status[e.status] ?? e.status)}
            </span>
          </div>
        ))}
      </section>
      <DeviceTrafficPanel
        gateway={st?.gateway}
        traffic={traffic}
        history={history}
        error={error}
        onOpenConnections={onOpenConnections}
      />
    </div>
  )
}
