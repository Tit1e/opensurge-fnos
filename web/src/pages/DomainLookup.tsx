import { useState, type FormEvent } from 'react'
import { request } from '../api'
import { t } from '../i18n'

type Path = {
  chain: string[] | null
  rule?: string
  payload?: string
  start?: string
  provider?: string
  delay?: number
  score?: number
}
type Result = {
  host: string
  at: number
  preview?: { position?: number; kind: string; payload?: string; policy: string }
  predicted?: Path
  observed: Path[]
  count: number
  live_available: boolean
}
function Evidence({ path }: { path: Path }) {
  return (
    <div className="nd-evidence">
      {path.rule && (
        <small>
          {[path.rule, path.payload, path.start && new Date(path.start).toLocaleString()]
            .filter(Boolean)
            .join(' · ')}
        </small>
      )}
      <strong>{path.chain?.join(' → ') || t('未捕获出口链')}</strong>
      <small>
        {[
          path.provider,
          path.delay && `${t('最近测速')} ${path.delay} ms`,
          path.score != null && `${t('服务评分')} ${path.score}/100`,
        ]
          .filter(Boolean)
          .join(' · ')}
      </small>
    </div>
  )
}
export function DomainLookup() {
  const [host, setHost] = useState('')
  const [result, setResult] = useState<Result>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function search(event: FormEvent) {
    event.preventDefault()
    if (busy || !host.trim()) return
    setBusy(true)
    setResult(undefined)
    setError('')
    try {
      setResult(
        await request<Result>('/api/v1/route-lookup', {
          method: 'POST',
          body: JSON.stringify({ host: host.trim() }),
        }),
      )
    } catch (e) {
      setError(
        (e as { code?: string }).code === 'domain'
          ? '仅输入域名，去掉协议、端口和路径。'
          : '无法读取路由，请检查内核状态。',
      )
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className="section nd-lookup">
      <form onSubmit={search}>
        <h2>{t('域名路由查询')}</h2>
        <input
          value={host}
          maxLength={254}
          aria-label={t('查询域名')}
          inputMode="url"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          placeholder="api.openai.com"
          disabled={busy}
          onChange={(e) => {
            setHost(e.target.value)
            setResult(undefined)
            setError('')
          }}
        />
        <button className="primary" disabled={busy || !host.trim()}>
          {t(busy ? '查询中…' : '查询路由')}
        </button>
      </form>
      {error && <p role="alert">{t(error)}</p>}
      {result && (
        <div aria-live="polite">
          <p>
            {result.host} · {new Date(result.at * 1000).toLocaleTimeString()}
          </p>
          <div className="nd-paths">
            <div>
              <b>{t('规则预测')}</b>
              {result.preview && result.predicted ? (
                <>
                  <p>
                    {[
                      result.preview.position && `#${result.preview.position}`,
                      result.preview.kind,
                      result.preview.payload,
                      result.preview.policy,
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </p>
                  <Evidence path={result.predicted} />
                </>
              ) : (
                <p>{t('无法预测此规则')}</p>
              )}
              <p>{t('按 TUN TCP 443 匹配，不访问目标。设备、IP 和进程规则可能改变实际出口。')}</p>
            </div>
            <div>
              <b>
                {t('实际活跃连接')} {result.live_available && `(${result.count})`}
              </b>
              {!result.live_available ? (
                <p>{t('暂时无法获取连接')}</p>
              ) : result.count === 0 ? (
                <p>{t('暂无匹配连接。访问该域名后可重新查询。')}</p>
              ) : (
                result.observed.map((x, i) => <Evidence path={x} key={i} />)
              )}
              {result.count > result.observed.length && <p>{t('最多展示八条连接')}</p>}
            </div>
          </div>
        </div>
      )}
    </section>
  )
}
