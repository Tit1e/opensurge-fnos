import { useState } from 'react'
import { t } from '../i18n'
export type Day = {
  day: number
  service: string
  id: string
  name: string
  provider: string
  ok: number
  samples: number
  measured: number
  sum: number
}
export function aggregate(days: Day[], windowSize: number, provider: boolean) {
  const today = Math.floor((Date.now() / 1000 + 28800) / 86400) * 86400 - 28800
  const map = new Map<string, Day>()
  for (const x of days) {
    if (x.day < today - (windowSize - 1) * 86400) continue
    const k = provider ? x.provider : JSON.stringify([x.provider, x.id, x.name])
    const v = map.get(k)
    if (!v) map.set(k, { ...x })
    else {
      v.ok += x.ok
      v.samples += x.samples
      v.sum += x.sum
      v.measured += x.measured
    }
  }
  return [...map.entries()]
    .map(([key, v]) => {
      const avg = v.measured ? Math.round(v.sum / v.measured) : 0
      const score =
        v.samples < 5 ? null : Math.round((80 * v.ok) / v.samples + (avg ? 20 * Math.max(0, 1 - avg / 5000) : 0))
      return { ...v, key, avg, score }
    })
    .sort((a, b) => (b.score ?? -1) - (a.score ?? -1) || b.samples - a.samples)
}
export function LongRanks({ days }: { days: Day[] }) {
  const [period, setPeriod] = useState(7),
    [provider, setProvider] = useState(false)
  const rows = aggregate(days, period, provider)
  return (
    <details className="ins-ranks">
      <summary>
        {t('长期质量排行')} · {rows.length}
      </summary>
      <div className="m-between">
        <div>
          {[7, 30].map((n) => (
            <button key={n} aria-pressed={period === n} onClick={() => setPeriod(n)}>
              {n} {t('天')}
            </button>
          ))}
        </div>
        <div>
          {[false, true].map((v) => (
            <button key={String(v)} aria-pressed={v === provider} onClick={() => setProvider(v)}>
              {t(v ? '机场' : '节点')}
            </button>
          ))}
        </div>
      </div>
      <p>{t('仅比较已测入口。可达率占 80 分，响应耗时占 20 分。少于 5 次暂不评分，机场按样本汇总。')}</p>
      {!rows.length && <p>{t('等待后台采样')}</p>}
      {rows.map((x) => (
        <div key={x.key} className="ins-row">
          <div className="m-between">
            <strong>{provider ? x.provider : x.name}</strong>
            <b>{x.score === null ? '—' : x.score + '/100'}</b>
          </div>
          <small>
            {!provider && x.provider + ' · '}
            {((100 * x.ok) / x.samples).toFixed(1)}% · {x.avg ? x.avg + ' ms' : '—'} · {x.ok}/{x.samples}{' '}
            {t('可达')}
          </small>
        </div>
      ))}
    </details>
  )
}
