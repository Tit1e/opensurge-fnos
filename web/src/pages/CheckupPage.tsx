import { useEffect, useRef, useState } from 'react'
import { request } from '../api'
import { PageHeader } from '../components/Common'
import { t } from '../i18n'
import { watchVisibleRefresh } from '../visibility'
import './ai-health.css'

type Item = { id:string; state:string; at:number; ms?:number; code?:number; count?:number; route?:string; expiry?:number; failures?:number }
export type Report = { manual:Item[] | null; scheduled:Item[] }
export const names:Record<string,string> = {
  gateway:'网关与内核', lan:'TUN 与两级 DNS', ipv4:'IPv4 转发', adblock:'广告拦截规则与规则集', providers:'内核订阅与规则集',
  settings:'订阅分发监控', tunnel:'Cloudflare Tunnel', certificate:'公网证书', local:'本地 Sub-Store', config:'主配置',
  compare:'与本地比对', provider:'内核更新', iphone:'iPhone', mac:'Mac', baidu:'百度', bilibili:'哔哩哔哩', google:'Google', github:'GitHub',
  ai:'AI 近期样本', backup:'同地区备用', chatgpt:'ChatGPT', openai:'OpenAI', claude:'Claude', anthropic:'Anthropic', antigravity:'Antigravity',
}
export const states:Record<string,string> = {
  ok:'正常', unknown:'证据不足', disabled:'未配置', invalid_config:'配置或权限异常', invalid_link:'本地分享地址不匹配',
  inactive:'网关未运行', core:'内核异常', dns_core:'内核 DNS 无响应', dns_front:'前端 DNS 无响应', tun_missing:'TUN 未就绪', off:'未开启',
  missing:'未找到有效拦截配置', stale:'更新超时或节点为空', unavailable:'暂不可用', disconnected:'隧道无可用连接',
  expiring:'证书将在七天内到期', bad_body:'内容无效或超限', bad_config:'主配置或二级地址异常', different:'节点内容不一致',
  mismatch:'分流与预期不符', unconfirmed:'已响应，路径未确认', challenge:'站点验证', response:'收到非预期响应', ai_error:'近期入口异常', alternative:'备用入口可达',
  timeout:'请求超时', connection_error:'连接失败', tls_error:'TLS 握手失败', dns_error:'域名解析失败', http_error:'HTTP 状态异常',
  proxy:'代理', direct:'直连', reject:'拒绝',
}
function advice(rows:Item[]) {
  const find = (id:string) => rows.find(x=>x.id===id)
  const notes:string[]=[]
  const failed = (x:Item) => !['ok','unknown','disabled','alternative','unconfirmed','challenge','response'].includes(x.state)
  if(rows.some(x=>['gateway','lan','ipv4'].includes(x.id)&&failed(x))) notes.push('先检查网关、TUN、转发和本地 DNS，再判断外网故障。')
  else {
    const down = (id:string) => ['timeout','connection_error','dns_error','tls_error'].includes(find(id)?.state ?? '')
    if(['google','github','baidu','bilibili'].every(down)) notes.push('四个目标均未连通，请检查混合端口、上游网络和解析。')
    else if(['google','github'].every(down)&&['baidu','bilibili'].every(id=>find(id)?.state==='ok')) notes.push('国内直连正常，两个代理目标均失败。请检查代理策略和出口节点。')
    else if(['google','github','baidu','bilibili'].some(down)) notes.push('部分目标连接失败，请在连通性页面复测相关站点。')
  }
  if(rows.some(x=>x.state==='mismatch')) notes.push('检查规则顺序和策略组选择，国内目标预期直连，Google 和 GitHub 预期代理。')
  if(rows.some(x=>x.state==='alternative')) notes.push('同地区备用节点有响应，建议复测当前出口。体检未切换节点。')
  else if(rows.some(x=>x.state==='ai_error')) notes.push('请在 AI 健康查看近期失败记录并复测备用节点。')
  if(rows.some(x=>x.id.startsWith('local.')&&failed(x))) notes.push('本地订阅有异常，请核对 Sub-Store、分享地址和上游响应。')
  else if(rows.some(x=>x.state==='stale')) notes.push('检查内核拉取记录和订阅更新间隔。')
  if(rows.some(x=>x.id==='tunnel'&&failed(x))) notes.push('检查 cloudflared 和本机就绪端口，外网更新可能受影响。')
  else if(rows.some(x=>/^(iphone\.|mac\.|certificate)/.test(x.id)&&failed(x))) notes.push('核对公网域名、证书、只读下载服务和对应设备密钥。')
  return notes
}
function stateTone(state: string) {
  if (state === 'ok') return 'ok'
  if (['disabled', 'unknown', 'off', 'inactive'].includes(state)) return 'muted'
  if (['alternative', 'unconfirmed', 'challenge', 'response', 'expiring', 'stale'].includes(state)) return 'wait'
  return 'bad'
}
function Results({rows}:{rows:Item[]}){
  return <>{advice(rows).map(note=><p key={note}><strong>{t(note)}</strong></p>)}
    {rows.map(x=><article key={x.id}>
      <header><strong>{x.id.split('.').map(k=>t(names[k]??k)).join(' · ')}</strong><span className={`os-pill ${stateTone(x.state)}`}>{t(states[x.state]??x.state)}</span></header>
      <p>{[x.route&&t(states[x.route]),x.code&&`HTTP ${x.code}`,x.ms&&`${x.ms} ms`,x.count&&`${x.count} ${t(x.id==='tunnel'?'条连接':x.id==='adblock'?'条规则':'个节点')}`,x.failures&&`${t('连续异常')} × ${x.failures}`,x.id==='certificate'&&x.expiry&&`${t('到期时间')} ${new Date(x.expiry*1000).toLocaleDateString()}`,new Date(x.at*1000).toLocaleString()].filter(Boolean).join(' · ')}</p>
    </article>)}
  </>
}
export function CheckupPage(){
  const [report,setReport]=useState<Report>()
  const [busy,setBusy]=useState(false)
  const [error,setError]=useState('')
  const sequence=useRef(0), testing=useRef(false)
  async function load(test=false){
    if(testing.current)return
    const id=++sequence.current
    if(test){testing.current=true;setBusy(true)}
    try{
      const result=await request<Report>(test?'/api/v1/checkup/tests':'/api/v1/checkup',test?{method:'POST',body:'{}'}:undefined)
      if(sequence.current===id){setReport(result);setError('')}
    }catch(e){if(sequence.current===id)setError((e as {code?:string})?.code==='busy'?'正在巡检或操作过于频繁，请稍后再试。':'未能获取体检结果，请稍后重试。')}
    finally{if(test){testing.current=false;setBusy(false)}}
  }
  useEffect(()=>watchVisibleRefresh(()=>load(),15000),[])
  return <><PageHeader eyebrow="OpenSurge" title="网络体检" description="只读检查，不切换节点、不重启服务。公网回测由飞牛发起，无法代表手机蜂窝网络。" action={<button className="primary" disabled={busy} onClick={()=>void load(true)}>{t(busy?'体检中…':'一键体检')}</button>}/>
    {error&&<p role="alert">{t(error)}</p>}
    <section className="section ai-group"><h2>{t('最近一次手动体检')}</h2>
      <p>{t('通过混合端口检查分流。广告项核对配置，AI 使用三分钟内的定时样本，入口响应不代表账号可用。')}</p>
      {report?.manual?.length?<Results rows={report.manual}/>:<p>{t('尚无体检记录')}</p>}
    </section>
    <section className="section ai-group"><h2>{t('订阅分发定时巡检')}</h2>
      <p>{t('本地和隧道每分钟检查，公网主配置每五分钟检查，二级订阅每十分钟检查，每半小时比对节点。连续三次异常和两次恢复通过 Bark 订阅开关提醒。')}</p>
      {report?.scheduled[0]?.state==='disabled'&&<p>{t('请由管理员在宿主机配置 delivery.json。')}</p>}
      <Results rows={report?.scheduled??[]}/>
    </section></>
}
