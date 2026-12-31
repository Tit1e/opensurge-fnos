import { useState } from 'react'
import { t } from '../i18n'
import { formatRate } from '../trafficFormat'
import { trafficChartMaximum } from '../trafficChart'
import type { TrafficHistoryPoint } from '../types'

const clock = (ms: number) => new Date(ms).toLocaleTimeString()
export function NetworkPulse({ history, available }: { history: TrafficHistoryPoint[]; available: boolean }) {
  const [cursor, setCursor] = useState<number>()
  const latest = history.at(-1)
  const end = latest ? Date.parse(latest.sampled_at) : 0
  const peak = trafficChartMaximum(history.flatMap((x) => [x.upload, x.download]))
  const points = history.map((x) => ({
    ...x,
    at: Date.parse(x.sampled_at),
    x: 100 * (1 + (Date.parse(x.sampled_at) - end) / 60000),
  }))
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
        <small>{t('近 60 秒')}</small>
      </header>
      <div className="nd-rates">
        {series.map((key) => (
          <div key={key}>
            <small>
              <i className={key} />
              {key === 'download' ? `↓ ${t('下载')}` : `↑ ${t('上传')}`}
            </small>
            <strong>{available && latest ? formatRate(latest[key]) : '—'}</strong>
          </div>
        ))}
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
          {series.map((key) => (
            <path
              key={key}
              d={points
                .map(
                  (p, i) =>
                    `${!i || p.at - points[i - 1].at > 5000 ? 'M' : 'L'}${p.x},${100 - (p[key] * 100) / peak}`,
                )
                .join(' ')}
              stroke={`var(--${key})`}
              fill="none"
              strokeWidth="2"
              strokeDasharray={key === 'upload' ? '6 4' : undefined}
              vectorEffect="non-scaling-stroke"
            />
          ))}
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
