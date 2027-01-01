import { useState, useEffect } from 'react'
import { request } from '../api'
import { watchVisibleRefresh } from '../visibility'
import { t } from '../i18n'
import { formatBytes } from '../trafficFormat'
import './insights.css'

type Bytes = { up: number; down: number }
type Point = { at: number; total: Bytes; seconds: number }
type Report = {
  usage: Point & { routes: Record<string, Bytes>; devices: Record<string, Bytes> }
  names: Record<string, string>
  points: Point[]
  stale: boolean
  fault: boolean
  span: string
}
const spans = { today: '今日', '24h': '24 小时', '7d': '7 天', '30d': '30 天', month: '本月' }
const sum = (x: Bytes) => x.up + x.down
const label = (at: number, hours: boolean) =>
  new Date(at * 1000).toLocaleString('zh-CN', {
    timeZone: 'Asia/Shanghai',
    ...(hours ? { hour: '2-digit', minute: '2-digit', hour12: false } : { month: 'numeric', day: 'numeric' }),
  })
function Breakdown({
  title,
  items,
  name,
  total,
}: {
  title: string
  items: Record<string, Bytes>
  name: (id: string) => string
  total: number
}) {
  const sorted = Object.entries(items)
    .filter(([, v]) => sum(v) > 0)
    .sort((a, b) => sum(b[1]) - sum(a[1]))
  return (
    <section className="section insights">
      <h2>{t(title)}</h2>
      {sorted.map(([k, v]) => (
        <div className="ins-row" key={k}>
          <div className="m-between">
            <strong>{name(k)}</strong>
            <b>{formatBytes(sum(v))}</b>
          </div>
          <div className="ins-track">
            <i style={{ width: `${(sum(v) / total) * 100}%` }} />
          </div>
          <div className="m-between">
            <small>
              ↓ {formatBytes(v.down)} · ↑ {formatBytes(v.up)}
            </small>
            <small>{((sum(v) / total) * 100).toFixed(1)}%</small>
          </div>
        </div>
      ))}
      {!sorted.length && <p>{t('暂无流量样本')}</p>}
    </section>
  )
}
export function UsagePage() {
  const [span, setSpan] = useState('24h'),
    [data, setData] = useState<Report>(),
    [fault, setFault] = useState(false),
    [pos, setPos] = useState<number>()
  useEffect(() => {
    let active = true
    const stop = watchVisibleRefresh(async () => {
      try {
        const result = await request<Report>('/api/v1/usage?span=' + span)
        if (active) {
          setData(result)
          setFault(false)
        }
      } catch {
        if (active) setFault(true)
      }
    }, 30000)
    return () => {
      active = false
      stop()
    }
  }, [span])
  const report = data?.span === span ? data : undefined
  const series = report?.points ?? [],
    peak = Math.max(1, ...series.map((p) => sum(p.total))),
    point = series[pos ?? series.length - 1],
    b = report?.usage
  const providers = Object.fromEntries(Object.entries(b?.routes ?? {}).filter(([k]) => k.startsWith('provider:')))
  const proxy = Object.values(providers).reduce((acc, v) => ({ up: acc.up + v.up, down: acc.down + v.down }), {
    up: 0,
    down: 0,
  })
  const zero = { up: 0, down: 0 }
  return (
    <>
      <div className="m-heading">
        <div>
          <h1>{t('流量分析')}</h1>
          <small>{t('仅统计经过网关的流量')}</small>
        </div>
      </div>
      <div className="m-seg">
        {Object.entries(spans).map(([k, v]) => (
          <button
            key={k}
            aria-pressed={k === span}
            onClick={() => {
              setSpan(k)
              setPos(undefined)
              setFault(false)
            }}
          >
            {t(v)}
          </button>
        ))}
      </div>
      {(fault || report?.fault || report?.stale) && (
        <p className="notice warn" role="alert">
          {t(fault ? '暂时无法连接控制服务。' : report?.fault ? '流量历史读写失败' : '采样暂停，正在显示历史数据')}
        </p>
      )}
      {b && report ? (
        <>
          <section className="section insights">
            <small>{t('合计流量')}</small>
            <div className="ins-total">{formatBytes(sum(b.total))}</div>
            <small>
              ↓ {formatBytes(b.total.down)} · ↑ {formatBytes(b.total.up)} · {t('已采样')}{' '}
              {Math.floor(b.seconds / 60)} min
            </small>
            {series.length > 1 && point && (
              <>
                <div className="ins-bars">
                  {series.map((v, i) => (
                    <button
                      key={v.at}
                      aria-label={`${label(v.at, span === '24h')} · ${v.seconds ? formatBytes(sum(v.total)) : t('未采样')}`}
                      aria-pressed={point === v}
                      onClick={() => setPos(i)}
                    >
                      <i style={{ height: v.seconds ? `max(2px,${(sum(v.total) / peak) * 100}%)` : '0' }} />
                    </button>
                  ))}
                </div>
                <div className="m-between">
                  <small>{label(series[0].at, span === '24h')}</small>
                  <small>{label(series[series.length - 1].at, span === '24h')}</small>
                </div>
                <p aria-live="polite">
                  {label(point.at, span === '24h')} ·{' '}
                  {point.seconds
                    ? `↓ ${formatBytes(point.total.down)} · ↑ ${formatBytes(point.total.up)}`
                    : t('未采样')}
                </p>
              </>
            )}
            <p>{t('按小时或自然日汇总，空白表示未采样。短连接与无法识别的出口计入未归属。')}</p>
          </section>
          <Breakdown
            title="设备排行"
            items={b.devices}
            total={sum(b.total)}
            name={(k) =>
              k === 'gateway-local' ? t('NAS 本机') : k === 'unclassified' ? t('未归属') : report.names[k] || k
            }
          />
          <Breakdown
            title="出口分布"
            items={{ direct: b.routes.direct ?? zero, proxy, unknown: b.routes.unknown ?? zero }}
            total={sum(b.total)}
            name={(k) => t(k === 'direct' ? '直连' : k === 'proxy' ? '订阅代理' : '未归属')}
          />
          <Breakdown title="机场流量" items={providers} total={sum(b.total)} name={(k) => k.slice(9)} />
        </>
      ) : (
        !fault && <p>{t('加载中…')}</p>
      )}
    </>
  )
}
