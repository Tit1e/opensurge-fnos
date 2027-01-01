import { useState } from 'react'
import { t } from '../i18n'
type Candidate = { name: string; provider: string; ms: number; streak: number; reasons: string[] | null }
export type Decision = {
  at: number
  current: string
  baseline: number
  target: string
  fallback?: string
  result: string
  candidates: Candidate[] | null
}
export const reasons: Record<string, string> = {
  fast: '当前响应低于 800 ms',
  gain: '改善不足 40%',
  streak: '等待连续三轮达标',
  samples: '有效样本不足',
  reliability: '候选成功率较低',
  media: '候选媒体评分较低',
  cooldown: '切换冷却中',
  baseline: '当前出口缺少有效基准',
  denied: '访问受限',
  limited: '请求被限流',
  connection_error: '连接失败',
  server_error: '服务端错误',
  unknown: '结果待核实',
  keep: '保持当前节点',
  none: '没有符合条件的候选',
  interrupted: '检查已中断',
  recheck: '候选复核未通过',
  other_fault: '优先处理其他入口故障',
  storage: '切换记录保存失败',
  route_changed: '出口已变化或无法核实',
  switched: '切换成功',
  rolled_back: '验证失败，已回退',
  unconfirmed: '切换结果待核实',
}
const label = (v: string) => t(reasons[v] ?? v)
const ms = (n: number) => (n > 0 ? `${n} ms` : '—')
function Round({ row }: { row: Decision }) {
  const list = row.candidates ?? []
  const best = row.baseline > 0 ? list.filter((x) => x.ms > 0).sort((a, b) => a.ms - b.ms)[0] : undefined
  return (
    <div style={{ borderTop: '1px solid var(--border)', padding: '10px 0', lineHeight: 1.7 }}>
      <strong>
        {new Date(row.at * 1000).toLocaleString()} · {label(row.result)}
      </strong>
      <div>
        {row.target} {row.fallback && `· ${t('备用目标')} (GitHub ${label(row.fallback)})`}
      </div>
      <div>
        {t('当前节点')} · {row.current} · {ms(row.baseline)}
      </div>
      {list.map((x) => (
        <div
          key={x.provider + '/' + x.name}
          style={{ marginTop: 6, paddingLeft: 10, borderLeft: '2px solid var(--border)' }}
        >
          <div>
            {best === x && <b style={{ color: 'var(--action)' }}>{t('最快候选')} · </b>}
            {x.provider} · {x.name}
          </div>
          <div>
            {ms(x.ms)}{' '}
            {x.ms > 0 && row.baseline > 0 && `· ${t('性能改善')} ${((1 - x.ms / row.baseline) * 100).toFixed(1)}%`}{' '}
            · {t('连续达标')} {x.streak}/3
          </div>
          <small>{x.reasons?.map(label).join(' · ')}</small>
        </div>
      ))}
    </div>
  )
}
export function DecisionHistory({ rows, group }: { rows?: Decision[] | null; group?: string }) {
  const [count, setCount] = useState(5)
  return (
    <details style={{ overflowWrap: 'anywhere', fontSize: 14, minWidth: 0, paddingBlock: 8 }}>
      <summary style={{ cursor: 'pointer' }}>
        {group && `${group} · `}
        {t('近 24 小时主动优选')} · {rows?.length ? label(rows[0].result) : t('等待后台采样')}
      </summary>
      {rows?.slice(0, count).map((row, i) => (
        <Round key={`${row.at}-${i}`} row={row} />
      ))}
      {!!rows && rows.length > count && (
        <button type="button" onClick={() => setCount(count + 10)}>
          {t('查看更多记录')}
        </button>
      )}
    </details>
  )
}
