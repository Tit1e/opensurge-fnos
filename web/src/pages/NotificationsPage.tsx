import { useCallback, useEffect, useRef, useState } from 'react'
import { request } from '../api'
import { PageHeader } from '../components/Common'
import { t } from '../i18n'
import { watchVisibleRefresh } from '../visibility'
import './ai-health.css'

type Settings = Record<'smart' | 'devices' | 'enabled' | 'subscriptions' | 'network' | 'ai', boolean>
export type Snapshot = { paired: boolean; settings: Settings; events: { at: number; status: string; body: string }[] }
const categories = { smart:'智能策略切换与回退', devices:'新设备首次活跃提醒', enabled: '启用 Bark 推送', subscriptions: '订阅更新异常与恢复', ai: 'AI 切换、回退与无可用备用节点', network: '网络自愈、备份与恢复' } as const
export const status: Record<string, string> = { pending: '排队或重试中', accepted: 'Bark 已接受', failed: '发送失败', cancelled: '已取消' }

export function NotificationsPage() {
  const [data, setData] = useState<Snapshot>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const active = useRef(false)
  const load = useCallback(async (change?: Settings | 'test') => {
    if (active.current) return
    active.current = true
    setBusy(true)
    try {
      const response = await request<Snapshot>(change === 'test' ? '/api/v1/bark/test' : '/api/v1/bark', change === 'test' ? { method: 'POST' } : change ? { method: 'PUT', body: JSON.stringify(change) } : undefined)
      setData(response)
      if (change) setError('')
    } catch (e) { setError(e instanceof Error ? e.message : String(e)) }
    finally { active.current = false; setBusy(false) }
  }, [])
  useEffect(() => { void load(); return watchVisibleRefresh(() => load(), 10000, false) }, [load])
  return <>
    <PageHeader eyebrow="Bark" title="消息通知" description="通过 api.day.app 向 iPhone 发送简短通知，不包含节点名、订阅地址或原始日志。" action={<button className="primary" disabled={busy || !data?.paired || !data.settings.enabled} onClick={() => void load('test')}>{t('发送测试通知')}</button>} />
    {error && <p role="alert">{error}</p>}
    {data && <>
      <section className="section ai-group">
        <header><h2>Bark</h2><span className="pill">{t(data.paired ? '已配置设备密钥' : '未配置设备密钥')}</span></header>
        {!data.paired && <p>{t('请通过 SSH 将 Bark 设备密钥写入以下文件，权限设为 0600。不要填写完整链接。')} <code>/vol2/@appdata/opensurge/state/store/bark-device-key</code></p>}
        {(Object.keys(categories) as (keyof Settings)[]).map(k => <article key={k}><label><input type="checkbox" checked={!!data.settings[k]} disabled={busy || (k === 'enabled' ? !data.paired && !data.settings.enabled : !data.settings.enabled)} onChange={e => void load({ ...data.settings, [k]: e.target.checked })} /> {t(categories[k])}</label></article>)}
        <p>{t('每分钟检查 stash 和 qsm。超过两个更新周期未刷新或节点为空，连续三次异常才提醒；连续两次正常后通知恢复。')}</p>
      </section>
      <section className="section ai-group"><h2>{t('本次运行的通知记录')}</h2>
        <p>{t('最多保留 50 条。Bark 接受请求不代表手机已收到，请以手机为准。')}</p>
        {!data.events.length && <p>{t('暂无通知记录')}</p>}
        {data.events.map((e, i) => <article className="ai-result" key={`${e.at}-${i}`}><header><time>{new Date(e.at * 1000).toLocaleString()}</time><span className={`os-pill ${e.status === 'accepted' ? 'ok' : e.status === 'failed' ? 'bad' : 'muted'}`}>{t(status[e.status] ?? e.status)}</span></header><div>{e.body}</div></article>)}
      </section>
    </>}
  </>
}
