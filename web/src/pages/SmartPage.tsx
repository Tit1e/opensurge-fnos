import { DecisionHistory, type Decision, reasons } from './DecisionHistory'
import { formatRate } from '../trafficFormat'
import { useState, useEffect, useRef } from 'react'
import { request } from '../api'
import { watchVisibleRefresh } from '../visibility'
import { t } from '../i18n'
import { LongRanks, type Day } from './LongRanks'
import './smart.css'

type Mode = 'manual' | 'monitor' | 'managed'
type Group = {
  decisions?: Decision[]
  fallback?: string
  current?: string
  media?: Record<string, { speed: number; score: number; observed: number; samples: number; at: number }>

  service: string
  mode: Mode
  selected: string
  previous?: string
  leaf: string
  region: string
  regions: string[] | null
  state: string
  target: string
  ms: number
  pending: number
  at: number
  optimize: boolean
  days: Day[] | null
  events: { at: number; reason: string; state: string; from: string; to: string; after_ms?: number }[] | null
}
type Report = {
  decision_fault?: boolean
  ai_decisions?: Record<string, Decision[]>
  groups: Group[]
  fault: boolean
}
const modes = { manual: '手动模式', monitor: '仅监控', managed: '智能托管' }
const labels: Record<string, string> = {
  ...reasons,
  manual: '手动模式',
  paused: '托管暂停',
  ok: '可达',
  unknown: '结果待核实',
  connection_error: '连接失败',
  initial: '独立出口',
  failure: '入口故障',
  slow: '持续慢响应',
  optimize: '主动优选',
  pending: '待核实',
  switched: '切换成功',
  rolled_back: '验证失败，已回退',
  unconfirmed: '切换结果待核实',
}
const templates: Record<string, string> = {
  选择代理: '通用型',
  常用代理: '日常浏览型',
  AI: '其他 AI',
  Netflix: '流媒体型',
  海外流媒体: '流媒体型',
}
function SmartGroup({ group: g, save, busy }: { group: Group; save: (value: object) => void; busy: boolean }) {
  const [mode, setMode] = useState(g.mode),
    [region, setRegion] = useState(g.region || g.regions?.[0] || ''),
    [opt, setOpt] = useState(g.optimize)
  const metrics = g.current ? g.media?.[g.current] : undefined
  const changed =
    mode !== g.mode || (mode === 'managed' && (opt !== g.optimize || region !== g.region || g.state === 'paused'))
  return (
    <section className="section smart-card">
      <div className="m-between">
        <h2>{g.service}</h2>
        <span className="pill">{t(templates[g.service])}</span>
      </div>
      <p>
        {t('当前出口')} · <b>{g.leaf || g.selected || '—'}</b>
      </p>
      <p className="smart-meta">
        {t(modes[g.mode])} · {t(labels[g.state] || '等待后台采样')} {g.ms > 0 && `${g.ms} ms`}{' '}
        {g.fallback && ` · GitHub ${t(reasons[g.fallback])} · ${t('备用目标')}`}
        {g.at > 0 && ` · ${g.target} · ${new Date(g.at * 1000).toLocaleTimeString()}`}
      </p>
      {g.state === 'paused' && <p>{t('当前选择与托管范围不符，已停止自动操作。')}</p>}
      <div className="m-seg">
        {(Object.keys(modes) as Mode[]).map((m) => (
          <button key={m} aria-pressed={m === mode} onClick={() => setMode(m)}>
            {t(modes[m])}
          </button>
        ))}
      </div>
      {mode === 'managed' && (
        <>
          <div className="m-between">
            <label>
              {t('候选范围')}{' '}
              <select value={region} onChange={(e) => setRegion(e.target.value)}>
                {g.regions?.map((r) => (
                  <option key={r}>{r}</option>
                ))}
              </select>
            </label>
            <label>
              <input type="checkbox" checked={opt} onChange={(e) => setOpt(e.target.checked)} />
              {t('主动优选')}
            </label>
          </div>
          <p>{t('连续三次故障或慢响应后验证备用节点，切换后复测，失败尝试回退。')}</p>
        </>
      )}
      {changed && (
        <>
          <p>
            {mode === 'managed'
              ? t('保存会立即接管此组，影响新连接。')
              : g.mode === 'managed' && g.previous && g.state !== 'paused'
                ? `${t('恢复原选择')} · ${g.previous}`
                : t('此模式不会自动切换节点。')}
          </p>
          <button
            className="primary"
            disabled={busy || (mode === 'managed' && !g.regions?.includes(region))}
            onClick={() => save({ service: g.service, mode, region, optimize: opt, expected: g.selected })}
          >
            {t('保存并应用')}
          </button>
        </>
      )}
      {g.media && (
        <details className="smart-media">
          <summary>
            {t('流媒体质量')} · {metrics ? `${metrics.score}/100` : t('等待后台采样')}
          </summary>
          <p>{t('入口可达与响应占 60 分，合成测速占 30 分，实际传输最多加 10 分。无样本项不计分。')}</p>
          <p>{t('每组每小时最多两次 256 KiB 下载。探测只确认服务入口，不代表可播放或地区解锁。')}</p>
          {Object.entries(g.media)
            .sort((a, b) => b[1].score - a[1].score)
            .map(([id, v]) => {
              const d = g.days?.find((x) => x.id === id)
              return (
                <div key={id} className="ins-row">
                  <strong>
                    {d?.name} · {v.score}/100
                  </strong>
                  <p>
                    {t('合成测速')} {v.speed ? formatRate(v.speed) : '—'} · {t('实际传输')}{' '}
                    {v.samples ? formatRate(v.observed) : '—'}
                  </p>
                </div>
              )
            })}
        </details>
      )}
      {(g.optimize || !!g.decisions?.length) && <DecisionHistory rows={g.decisions} />}
      <LongRanks days={g.days ?? []} />
      <details>
        <summary>
          {t('近 24 小时切换记录')} · {g.events?.length ?? 0}
        </summary>
        {g.events?.map((e) => (
          <p key={e.at}>
            {new Date(e.at * 1000).toLocaleString()} · {t(labels[e.reason])} · {e.from} → {e.to} ·{' '}
            {t(labels[e.state])} {e.after_ms ? `${e.after_ms} ms` : ''}
          </p>
        ))}
      </details>
    </section>
  )
}
export function SmartPage() {
  const [data, setData] = useState<Report>(),
    [busy, setBusy] = useState(false),
    [message, setMessage] = useState('')
  const version = useRef(0)
  async function load() {
    const id = ++version.current
    try {
      const x = await request<Report>('/api/v1/smart')
      if (id === version.current) setData(x)
    } catch {
      if (id === version.current) setMessage('暂时无法连接控制服务。')
    }
  }
  useEffect(() => {
    if (!busy) return watchVisibleRefresh(load, 15000)
  }, [busy])
  async function save(body: object) {
    version.current++
    setBusy(true)
    try {
      await request('/api/v1/smart', { method: 'PUT', body: JSON.stringify(body) })
      setMessage('已保存')
    } catch {
      setMessage('检测进行中或策略已变化，请核对后重试。')
    } finally {
      setBusy(false)
    }
  }
  return (
    <>
      <div className="m-heading">
        <div>
          <h1>{t('智能策略')}</h1>
          <small>{t('仅监控会采样但不会切换。手动模式停止专属探测。')}</small>
        </div>
      </div>
      {message && (
        <p role="status" className="notice">
          {t(message)}
        </p>
      )}
      {(data?.fault || data?.decision_fault) && <p role="alert">{t('部分历史未能读取或保存')}</p>}
      {data?.groups.map((g) => (
        <SmartGroup
          key={[g.service, g.mode, g.region, g.selected, g.optimize].join('/')}
          group={g}
          save={save}
          busy={busy || data.fault}
        />
      ))}
      {data?.ai_decisions && (
        <section className="panel">
          <h2>{t('AI 健康')}</h2>
          {Object.entries(data.ai_decisions).map(([group, rows]) => (
            <DecisionHistory key={group} group={group} rows={rows} />
          ))}
        </section>
      )}
    </>
  )
}
