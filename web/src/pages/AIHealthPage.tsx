import {DecisionHistory,type Decision} from './DecisionHistory'
import { useCallback, useEffect, useRef, useState } from 'react'
import { api, request } from '../api'
import { PageHeader } from '../components/Common'
import { t } from '../i18n'
import { watchVisibleRefresh } from '../visibility'
import {LongRanks,type Day} from './LongRanks'
import { Quality, QualitySettings, Trend, type Rank, type Policy, type Period } from './AIQuality'
import './ai-health.css'

type Sample = { at: number; status: string; http?: number; tunnel_ms?: number; tls_ms?: number; first_ms?: number; chain?: string[]; provider?: string; rule?: string }
type Report = { progress?:number;daily?:Period[];hourly?:Period[]; id: string; group: string; host: string; latest?: Sample; count: number; reachable: number; failures: number; history?: Sample[] }
type Mode = { stable?:boolean;leaf?:string; current?:string;members?:string[]; selected: string; options: string[] | null; active: boolean; region?: string }
type Switch = {after_ms?:number; baseline?:number;candidate_ms?:number;score?:number; at: number; service: string; target: string; reason: string; region: string; from: string; to?: string; state: string }
export type Response = {decision_fault?:boolean;decisions?:Record<string,Decision[]>;long_term?:Record<string,Day[]>; policy?:Policy;ranking?:Record<string,Rank[]>; switch_blocked?: boolean; modes?: Record<string, Mode>; switches?: Switch[]; targets: Report[]; enabled: Record<string, boolean>; busy: boolean; warning: string }
export const labels: Record<string, string> = {
  optimize:'主动优选',slow:'持续慢响应', pending: '待核实', switched: '切换成功', rolled_back: '验证失败，已回退', unconfirmed: '切换结果待核实', no_candidate: '无可用备用节点',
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

function cooldown(events:Switch[]) {
  const recent=events.filter(x=>x.to&&Date.now()/1000-x.at<3600).sort((a,b)=>b.at-a.at)
  return Math.max(recent.length>=2?recent[1].at+3600:0,...events.map(e=>e.at+(e.to?1800:300)))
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
  const select = async (group: string, policy: string) => {
    ++serial.current
    setPending(true)
    try {
      await api.selectPolicy(group, policy)
      await load()
    } catch (e) { setError(e instanceof Error ? e.message : String(e)) }
    finally { setPending(false) }
  }
  const busy = pending || data?.busy
  const check = (id = '') => load('/tests', { method: 'POST', body: JSON.stringify({ id }) })
  return <>
    <PageHeader eyebrow="OpenSurge" title="AI 健康" description="默认只监控。选用智能切换后，同一入口连续 3 次故障才会验证同地区备用节点，不切换共享地区组。" action={<button className="primary" disabled={!running || busy || !data || !Object.values(data.enabled).some(Boolean)} onClick={() => void check()}>{t(busy ? '检查中…' : '检查已启用服务')}</button>} />
    {!running && <p role="status">{t('网关未就绪')}</p>}
    {error && <p role="alert">{error}</p>}
    {data?.switch_blocked && <p role="alert">{t('无法读写切换记录，自动切换已暂停')}</p>}
    {data?.warning && data.warning !== 'switches' && <p role="alert">{t(data.warning === 'settings' ? '设置读取失败，已暂停自动检查' : '部分历史未能读取或保存')}</p>}
    <p className="ai-note">{t('24 小时响应率只统计收到 HTTP 响应的比例，包括验证和拒绝请求。实际账号和模型可用性需另行确认。')}</p>
    {data?.policy && <QualitySettings policy={data.policy} providers={[...new Set(Object.values(data.ranking??{}).flat().map(n=>n.provider))]} reload={()=>void load()} />}
    {data?.decision_fault&&<p role="alert">{t('部分历史未能读取或保存')}</p>}
    {data && Object.entries(data.enabled).map(([group, enabled]) => {
      const mode = data.modes?.[group]
      const events = data.switches?.filter(e => e.service === group && Date.now() / 1000 - e.at < 86400) ?? []
      return <section className="section ai-group" key={group}>
      <header><h2>{group}</h2><label><input type="checkbox" checked={enabled} disabled={busy} onChange={() => void load('/settings', { method: 'PUT', body: JSON.stringify({ group, enabled: !enabled }) })} /> {t('自动检查')}</label></header>
      {mode && <div className="ai-mode">
        <p>{t('当前策略')}：<strong>{mode.selected}</strong> · {t(!mode.region ? '仅监控' : !enabled || !mode.active || data.switch_blocked ? '自动切换暂停' : '已启用故障切换')}</p>
        {mode.active && mode.leaf && <p><span className={mode.stable?'pill ok':'pill'}>{t(mode.stable?'独立出口':'跟随地区测速')}</span> <strong>{mode.leaf}</strong></p>}
        {mode.active && enabled && !data.switch_blocked && <p>{t(mode.stable?'普通测速不会切换此出口。AI 健康检查仍可按策略换路。':'等待普通测速和 AI 入口确认健康后，独立选择当前节点。')}</p>}
        {mode.options?.filter(option => option !== mode.selected).map(option => <button key={option} disabled={busy || !running || !enabled || data.switch_blocked} onClick={() => void select(group, option)}>{option}</button>)}
        {mode.region && <button disabled={busy || !running} onClick={() => void select(group, mode.region!)}>{t('退出智能切换')} · {mode.region}</button>}
        {!!mode.options?.length && <p>{t('点击选项会立即更改该服务的策略。暂停自动检查将暂停故障切换；退出则恢复普通地区组。')}</p>}
      </div>}
      <DecisionHistory rows={data.decisions?.[group]}/>
      <LongRanks days={data.long_term?.[group]??[]}/>
      {mode?.active && mode.current && <Quality group={group} ranks={data.ranking?.[group]??[]} current={mode.current} members={mode.members??[]} busy={!!busy||!running} targets={data.targets.filter(x=>x.group===group&&!x.id.startsWith('extra-'))} until={cooldown(events)}/>}
      {!!events.length && <details className="ai-events"><summary>{t('近 24 小时切换记录')} · {events.length}</summary>
        {events.map(e => <p key={e.at}><time>{new Date(e.at * 1000).toLocaleString()}</time> · {data.targets.find(x => x.id === e.target)?.host ?? e.target} · {t(labels[e.reason] ?? e.reason)} · {e.region} · {e.from}{e.to && ` → ${e.to}`} · <strong>{t(labels[e.state] ?? e.state)}</strong>{e.to && ` · ${t('候选预检')} ${e.score??'—'}/100 · ${ms(e.candidate_ms)}`}{e.state==='switched'&&!!e.after_ms&&<b> · {t('实际复测')} {e.baseline?`${ms(e.baseline)} → ${ms(e.after_ms)} (−${(100*(1-e.after_ms/e.baseline)).toFixed(1)}%)`:ms(e.after_ms)}</b>}</p>)}
      </details>}
      {data.targets.filter(x => x.group === group).map(x => <article key={x.id}>
        <div className="ai-row"><div><strong>{x.host}</strong>
          <p>{t('24 小时响应率')} {x.count ? `${(100 * x.reachable / x.count).toFixed(1)}% (${x.reachable}/${x.count})` : '—'} · {t('连续无响应')} {x.failures}</p>
          {mode?.active&&enabled&&!x.id.startsWith('extra-') && <p>{t('定时切换进度')} {x.progress??0}/3 · {t('慢响应需连续超过 3 秒，备用两次至少快 30%')}</p>}
          {x.daily && <details><summary>{t('入口可用率趋势')}</summary><p>{t('从早到晚，按预期入口响应统计，灰色表示没有样本。')}</p><Trend title={t('近 24 小时')} periods={x.hourly}/><Trend title={t('近 7 天')} periods={x.daily}/></details>}
          <button disabled={busy || !running} onClick={() => void check(x.id)}>{t('立即检查')}</button>
          <button disabled={pending || !x.count} aria-expanded={detail === x.id} onClick={() => { setDetail(detail === x.id ? '' : x.id); setLimit(30) }}>{t(detail === x.id ? '收起记录' : '查看记录')}</button>
        </div>
        {x.latest ? <div>{enabled && running && Date.now() / 1000 - x.latest.at > 150 && <span className="pill bad">{t('记录已过期')}</span>}<Result sample={x.latest} /></div> : <p>{t('暂无检查记录')}</p>}
        </div>
        {detail === x.id && x.history && <div className="ai-history">{x.history.slice(0, limit).map((row, index) => <Result key={`${row.at}-${index}`} sample={row} />)}{limit < x.history.length && <button onClick={() => setLimit(limit + 30)}>{t('加载更多')}</button>}</div>}
      </article>)}
    </section>})}
  </>
}
