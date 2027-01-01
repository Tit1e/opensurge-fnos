import { Curve } from 'recharts'
import { useState } from 'react'
import { t } from '../i18n'
import { formatRate } from '../trafficFormat'
import { trafficChartMaximum } from '../trafficChart'
import type { TrafficHistoryPoint } from '../types'

const clock = (ms: number) => new Date(ms).toLocaleTimeString()
export function NetworkPulse({
  analysis,
  history,
  available,
  connections,
  open,
}: {
  analysis?:()=>void
  connections?: number
  open?: () => void
  history: TrafficHistoryPoint[]
  available: boolean
}) {
  const [cursor, setCursor] = useState<number>()
  const [metric, setMetric] = useState<'download' | 'upload'>('download')
  const latest = history.at(-1)
  const end = latest ? Date.parse(latest.sampled_at) : 0
  const peak = trafficChartMaximum(history.map((x) => x[metric]))
  const points = history.map((x) => ({
    ...x,
    at: Date.parse(x.sampled_at),
    x: 100 * (1 + (Date.parse(x.sampled_at) - end) / 60000),
  }))
  // 保持真实时间轴，采样中断的区段不连线。
  const curve = points.flatMap((p, i) => {
    const point = { x: p.x, y: 100 - (p[metric] * 100) / peak }
    return i && p.at - points[i - 1].at > 5000 ? [{ x: null, y: null }, point] : [point]
  })
  const active =
    cursor === undefined
      ? undefined
      : points.reduce<(typeof points)[number] | undefined>(
          (a, b) => (!a || Math.abs(b.x - cursor) < Math.abs(a.x - cursor) ? b : a),
          undefined,
        )
  const series = ['download', 'upload'] as const
  return (
    <section className="section nd-pulse">
      <header>
        <h2>{t('实时流量')}</h2>
        {analysis?<button onClick={analysis}>{t('流量分析')} →</button>:<small>{t('近 60 秒')}</small>}
      </header>
      <div className="nd-rates">
        {series.map((key) => (
          <button key={key} aria-pressed={metric === key} onClick={() => setMetric(key)}>
            <small>{key === 'download' ? `↓ ${t('下载')}` : `↑ ${t('上传')}`}</small>
            <strong>
              {available && latest ? (
                <>
                  {formatRate(latest[key]).split(' ')[0]} <span>{formatRate(latest[key]).split(' ')[1]}</span>
                </>
              ) : (
                '—'
              )}
            </strong>
          </button>
        ))}
        {open && (
          <button onClick={open}>
            <small>{t('活跃连接')} ↗</small>
            <strong>{connections ?? '—'}</strong>
          </button>
        )}
      </div>
      <div
        className="nd-plot"
        role="group"
        aria-label={t('左右方向键查看流量样本')}
        tabIndex={0}
        onPointerMove={(e) => {
          const rect = e.currentTarget.getBoundingClientRect()
          setCursor(((e.clientX - rect.left) * 100) / rect.width)
        }}
        onPointerLeave={() => setCursor(undefined)}
        onBlur={() => setCursor(undefined)}
        onFocus={() => setCursor(100)}
        onKeyDown={(e) => {
          if (['ArrowRight', 'ArrowLeft'].includes(e.key)) {
            e.preventDefault()
            const index = active ? points.indexOf(active) : points.length - 1
            setCursor(
              points[Math.max(0, Math.min(points.length - 1, index + (e.key === 'ArrowRight' ? 1 : -1)))]?.x,
            )
          }
        }}
      >
        <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
          {[0, 50, 100].map((y) => (
            <line key={y} x2="100" y1={y} y2={y} stroke="var(--edge)" vectorEffect="non-scaling-stroke" />
          ))}
          <defs>
            <linearGradient id="rate-fill" x2="0" y2="1">
              <stop stopColor="var(--download)" stopOpacity=".24" />
              <stop offset="1" stopColor="var(--download)" stopOpacity="0" />
            </linearGradient>
          </defs>
          <Curve points={curve} baseLine={100} fill="url(#rate-fill)" stroke="none" />
          <Curve
            points={curve}
            stroke="var(--download)"
            fill="none"
            strokeWidth={2}
            vectorEffect="non-scaling-stroke"
          />
        </svg>
        <small>{formatRate(peak)}</small>
        <small>0</small>
        {active && (
          <div className="nd-cursor" style={{ left: `${active.x}%` }}>
            <output style={active.x > 50 ? { right: 5 } : { left: 5 }}>
              {clock(active.at)}
              <br />↓ {formatRate(active.download)}
              <br />↑ {formatRate(active.upload)}
            </output>
          </div>
        )}
      </div>
      <footer>
        <small>{latest ? clock(end - 60000) : '—'}</small>
        <small>{latest ? clock(end) : t('等待采样')}</small>
      </footer>
      <details>
        <summary>{t('流量采样明细')}</summary>
        <div>
          <table>
            <thead>
              <tr>
                <th>{t('时间')}</th>
                <th>{t('下载')}</th>
                <th>{t('上传')}</th>
              </tr>
            </thead>
            <tbody>
              {points.map((p) => (
                <tr key={p.at}>
                  <td>{clock(p.at)}</td>
                  <td>{formatRate(p.download)}</td>
                  <td>{formatRate(p.upload)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </section>
  )
}
