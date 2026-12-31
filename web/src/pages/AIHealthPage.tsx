import { useCallback, useEffect, useRef, useState } from 'react'
import { request } from '../api'
import { PageHeader } from '../components/Common'
import { t } from '../i18n'
import { watchVisibleRefresh } from '../visibility'
import './ai-health.css'

type Sample = { at: number; status: string; http?: number; tunnel_ms?: number; tls_ms?: number; first_ms?: number; chain?: string[]; provider?: string; rule?: string }
type Report = { id: string; group: string; host: string; latest?: Sample; count: number; reachable: number; failures: number; history?: Sample[] }
type Response = { targets: Report[]; enabled: Record<string, boolean>; busy: boolean; warning: string }
const labels: Record<string, string> = {
  ok: '入口正常', auth_required: '可达 · 需要认证', edge_only: '仅确认入口可达', challenge: '人机验证', forbidden: '访问被拒绝',
  region: '地区限制', limited: '请求受限', server_error: '服务端异常', redirect: '入口重定向', unexpected: '非预期响应',
  timeout: '请求超时', tls_error: 'TLS 错误', dns_error: 'DNS 错误', connection_error: '连接失败',
  busy: '检查进行中或间隔不足 10 秒', offline: '网关未就绪', no_targets: '没有启用的服务', interrupted: '检查已中断',
}
const ms = (value?: number) => value ? `${value} ms` : '—'
function Result({ sample }: { sample: Sample }) {
  const slow = (sample.first_ms ?? 0) > 2000
  const tone = !sample.http || sample.http >= 500 ? 'bad' : !slow && ['ok', 'auth_required'].includes(sample.status) ? 'ok' : ''
  return <div className="ai-result">
    <div><span className={`pill ${tone}`}>{t(labels[sample.status] ?? sample.status)} {sample.http || ''}</span> {slow && t('响应较慢')} <time>{new Date(sample.at * 1000).toLocaleString()}</time></div>
    <div>{t('代理隧道')} {ms(sample.tunnel_ms)} · TLS {ms(sample.tls_ms)} · {t('首字节')} <b>{ms(sample.first_ms)}</b></div>
    <div>{sample.chain?.length ? sample.chain.join(' → ') : t('未捕获出口链')} {sample.provider && ` · ${sample.provider}`} {sample.rule && ` · ${sample.rule}`}</div>
  </div>
}

export function AIHealthPage({ running }: { running: boolean }) {
  const [data, setData] = useState<Response>()
  const [detail, setDetail] = useState('')
  const [limit, setLimit] = useState(30)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const serial = useRef(0)
  const load = useCallback(async (path = '', init?: RequestInit) => {
    const id = ++serial.current
    if (init) setPending(true)
    try {
      const response = await request<Response>(`/api/v1/ai-health${path}?detail=${encodeURIComponent(detail)}`, init)
      if (id === serial.current) { setData(response); setError('') }
    } catch (e) {
      const message = e instanceof Error ? e.message : String(e)
      if (id === serial.current) setError(t(labels[message] ?? message))
    } finally { if (init) setPending(false) }
  }, [detail])
  useEffect(() => {
    if (!pending) return watchVisibleRefresh(() => load(), 15000, false)
  }, [load, pending])
  useEffect(() => { void load() }, [load])
  const busy = pending || data?.busy
  const check = (id = '') => load('/tests', { method: 'POST', body: JSON.stringify({ id }) })
  return <>
    <PageHeader eyebrow="OpenSurge" title="AI 健康" description="每 60 秒通过当前出口检查公开入口。只监控，不切换节点，不调用模型。" action={<button className="primary" disabled={!running || busy || !data || !Object.values(data.enabled).some(Boolean)} onClick={() => void check()}>{t(busy ? '检查中…' : '检查已启用服务')}</button>} />
    {!running && <p role="status">{t('网关未就绪')}</p>}
    {error && <p role="alert">{error}</p>}
    {data?.warning && <p role="alert">{t(data.warning === 'settings' ? '设置读取失败，已暂停自动检查' : '部分历史未能读取或保存')}</p>}
    <p className="ai-note">{t('24 小时响应率只统计收到 HTTP 响应的比例，包括验证和拒绝请求。实际账号和模型可用性需另行确认。')}</p>
    {data && Object.entries(data.enabled).map(([group, enabled]) => <section className="section ai-group" key={group}>
      <header><h2>{group}</h2><label><input type="checkbox" checked={enabled} disabled={busy} onChange={() => void load('/settings', { method: 'PUT', body: JSON.stringify({ group, enabled: !enabled }) })} /> {t('自动检查')}</label></header>
      {data.targets.filter(x => x.group === group).map(x => <article key={x.id}>
        <div className="ai-row"><div><strong>{x.host}</strong>
          <p>{t('24 小时响应率')} {x.count ? `${(100 * x.reachable / x.count).toFixed(1)}% (${x.reachable}/${x.count})` : '—'} · {t('连续无响应')} {x.failures}</p>
          <button disabled={busy || !running} onClick={() => void check(x.id)}>{t('立即检查')}</button>
          <button disabled={pending || !x.count} aria-expanded={detail === x.id} onClick={() => { setDetail(detail === x.id ? '' : x.id); setLimit(30) }}>{t(detail === x.id ? '收起记录' : '查看记录')}</button>
        </div>
        {x.latest ? <div>{enabled && running && Date.now() / 1000 - x.latest.at > 150 && <span className="pill bad">{t('记录已过期')}</span>}<Result sample={x.latest} /></div> : <p>{t('暂无检查记录')}</p>}
        </div>
        {detail === x.id && x.history && <div className="ai-history">{x.history.slice(0, limit).map(row => <Result key={row.at} sample={row} />)}{limit < x.history.length && <button onClick={() => setLimit(limit + 30)}>{t('加载更多')}</button>}</div>}
      </article>)}
    </section>)}
  </>
}
