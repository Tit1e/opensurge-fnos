import { useEffect, useState } from 'react'
import { request } from '../api'
import { t } from '../i18n'

export type Rank = { id: string; name: string; provider: string; score: number; count: number; ok: number; delay: number; jitter: number; rate: number; until: number; samples: number; first: number; failures: number }
export type Policy = { optimize?:boolean; max_rate: number; prefer: string }
export type Period = { total: number; ok: number }
export function Trend({ periods, title }: { periods?: Period[]; title: string }) {
  if (!periods) return null
  return <div className="ai-trend"><span>{title}</span>{periods.map((p,i) => {
    const percent = p.total ? Math.round(100 * p.ok / p.total) : -1
    return <span key={i} title={`${i+1} · ${p.ok}/${p.total}`} style={{ background: percent < 0 ? '#89928e28' : percent < 75 ? '#dd805f66' : '#32ae8455' }}>{percent < 0 ? '—' : `${percent}%`}</span>
  })}</div>
}
export function QualitySettings({ policy, providers, reload }: { policy: Policy; providers: string[]; reload: () => void }) {
  const [draft,setDraft] = useState(policy)
  const [message,setMessage] = useState('')
  async function save() {
    try { await request('/api/v1/ai-health/policy',{method:'PUT',body:JSON.stringify(draft)}); setMessage(t('已保存')); reload() }
    catch { setMessage(t('保存失败，请稍后重试')) }
  }
  return <details className="section ai-group"><summary>{t('智能备用节点偏好')}</summary>
    <p>{t('只影响智能切换的同地区候选，不改变手选节点。优先机场加 5 分，倍率上限为 0 时不限制，未标注倍率的节点保留。')}</p>
    <label><input type="checkbox" checked={!!draft.optimize} onChange={e=>setDraft({...draft,optimize:e.target.checked})}/>{t('同地区主动优选')}</label>
    <p>{t('仅用于已开启智能切换的服务。约每 10 分钟比较至多 3 个候选，当前耗时至少 800 ms 且连续 3 轮改善至少 40% 才尝试切换。')}</p>
    <div className="ai-prefs"><label>{t('优先机场')} <select value={draft.prefer} onChange={e => setDraft({...draft,prefer:e.target.value})}><option value="">{t('不指定')}</option>{providers.map(n=><option key={n}>{n}</option>)}</select></label>
    <label>{t('倍率上限')} <input type="number" min="0" max="100" step="0.1" value={draft.max_rate} onChange={e=>setDraft({...draft,max_rate:Number(e.target.value)})}/></label>
    <button onClick={()=>void save()}>{t('保存偏好')}</button><span role="status">{message}</span></div>
  </details>
}
export function Quality({ group, ranks, current, members, targets, until, busy }: { group:string; ranks:Rank[];current:string;members:string[];targets:{id:string;host:string}[];until:number;busy:boolean }) {
  const [now,setNow]=useState(Date.now()/1000)
  const [probe,setProbe]=useState('')
  const [result,setResult]=useState('')
  const [target,setTarget]=useState(targets[0]?.id)
  useEffect(()=>{if(until<=Date.now()/1000)return; const id=setInterval(()=>setNow(Date.now()/1000),1000);return ()=>clearInterval(id)},[until])
  useEffect(()=>setResult(''),[current])
  const active=ranks.find(r=>r.id===current)
  const list=ranks.filter(r=>members.includes(r.id))
  async function test(id:string){
    setProbe(id);setResult('')
    try {
      const {node,provider,result:v}=await request<{node:string;provider:string;result:{ip?:string;country?:string;code:number;ms:number;challenge:boolean}}>('/api/v1/ai-health/probe',{method:'POST',body:JSON.stringify({group,id:target,probe:id})})
      setResult(`${node} · ${provider} · `+(id==='exit' ? (v.ip ? `${v.ip} · ${v.country??'—'}`:t('出口查询失败')) : v.code>0 ? `HTTP ${v.code} · ${v.ms} ms ${v.challenge?t('人机验证'):''}`:t('探测失败')))
    }catch{setResult(t('探测未完成，请确认策略或稍后重试'))}finally{setProbe('')}
  }
  return <div className="ai-mode">
    <p>{active && `${active.name} · ${active.provider} · ${active.score}/100 · `}{until>now ? `${t('冷却剩余')} ${Math.ceil(until-now)} s` : t('无切换冷却')}</p>
    <button disabled={busy||!!probe} onClick={()=>void test('exit')}>{t('查询出口 IP 和国家（Cloudflare）')}</button>
    {result && <p role="status">{result}</p>}
    <details className="ai-events"><summary>{t('同地区节点评分与独立测试')} · {list.length}</summary>
      <p>{t('按近 24 小时通用测速和服务样本评分。无服务样本时采用中性估计。独立测试不切换节点。')}</p>
      <select aria-label={t('测试入口')} value={target} onChange={e=>setTarget(e.target.value)}>{targets.map(x=><option key={x.id} value={x.id}>{x.host}</option>)}</select>
      {list.map(n=><article key={n.id}><b>{n.score}/100 · {n.name}</b> · {n.provider} · {n.rate ? `${n.rate}×`:'—'} {n.until>0 && <strong>{t('隔离中')}</strong>}
        <p>{t('测速成功')} {n.ok}/{n.count} · {n.delay||'—'} ms · {t('波动')} {n.jitter} ms · {t('服务样本')} {n.samples} · TTFB {n.first||'—'} ms · {t('失败')} {n.failures}</p>
        {n.id!==current && <button disabled={busy||!!probe} onClick={()=>void test(n.id)}>{probe===n.id?t('检查中…'):t('测试备用')}</button>}</article>)}
    </details>
  </div>
}
