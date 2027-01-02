import { useEffect, useState } from 'react'
import { request } from '../api'
import { PageHeader } from '../components/Common'
import { t } from '../i18n'
import './ai-health.css'

type History = { revision:string;keep:number;copies:{id:string;at:number;size:number;valid:boolean}[] }
export function BackupsPage(){
  const [state,setState]=useState<History>()
  const [busy,setBusy]=useState(false)
  const [message,setMessage]=useState('')
  async function run(action:'list'|'save'|'restore'|'keep',id=''){
    if(action==='restore'&&!window.confirm(t('恢复前会自动保存当前配置。运行中的网关可能短暂断开；修改网络拓扑需先停止网关。继续吗？'))) return
    setBusy(true);setMessage('')
    try {
      const result=await request<History>('/api/v1/backups',action==='list'?undefined:action==='keep'?{method:'PUT',body:JSON.stringify({keep:Number(id)})}:{method:'POST',headers:{'If-Match':`"${state?.revision}"`},body:JSON.stringify({id})})
      setState(result);if(action!=='list') setMessage(action==='restore'?t('已恢复配置'):t('已保存'))
    }catch(e){setMessage(e instanceof Error?e.message:String(e))}finally{setBusy(false)}
  }
  useEffect(()=>{void run('list')},[])
  return <><PageHeader eyebrow="OpenSurge" title="配置备份" description="保存主配置、已应用的导入文件、设备策略、广告过滤设置、全局附加配置和 DNS 草稿。不包含登录凭据、实时连接或 Docker 镜像。" action={<button className="primary" disabled={busy} onClick={()=>void run('save')}>{t('立即备份')}</button>}/>
    {message&&<p role="status">{message}</p>}
    {state&&<section className="section ai-group"><header><h2>{t('配置历史')}</h2><label>{t('保留份数')} <select disabled={busy} value={state.keep} onChange={e=>void run('keep',e.target.value)}>{[5,10,20,50,100].map(n=><option key={n}>{n}</option>)}</select></label></header>
      <p>{t('内容相同的快照合并，下一次备份时按份数轮换。独立的升级归档不受影响。')}</p>
      <button disabled={busy} onClick={()=>void run('list')}>{t('刷新列表')}</button>
      {state.copies.map(c=><article key={c.id}><header><div><strong>{new Date(c.at).toLocaleString()}</strong> · {Math.ceil(c.size/1024)} KiB<p>{c.id.slice(0,12)} <span className={`os-pill ${!c.valid?'bad':c.id===state.revision?'ok':'muted'}`}>{t(!c.valid?'校验失败':c.id===state.revision?'当前配置':'校验通过')}</span></p></div><button disabled={busy||!c.valid||c.id===state.revision} onClick={()=>void run('restore',c.id)}>{t('恢复此版本')}</button></header></article>)}
    </section>}
  </>
}
