import type { ProxyHealthEntry } from './types'

// 同一出口可能被多个组引用。按探测 ID 计数，排除可探测的嵌套策略组和直连动作。
export function mobileHealth(keys: string[], byName: Map<string, ProxyHealthEntry>) {
  const ids = [...new Set(keys)].filter((key) => {
    const x = byName.get(key)
    return (
      x?.probeable &&
      !/^(selector|select|urltest|url-test|fallback|loadbalance|load-balance|direct|reject|pass|compatible|relay)$/i.test(
        x.type,
      )
    )
  })
  const items = ids.map((k) => byName.get(k)!)
  const reachable = items.filter((x) => x.status === 'reachable')
  const times = reachable.flatMap((x) => (x.delay_ms ? [x.delay_ms] : []))
  return {
    ids,
    reachable: reachable.length,
    timeout: items.filter((x) => x.status === 'timeout').length,
    unavailable: items.filter((x) => ['unreachable', 'error'].includes(x.status)).length,
    untested: items.filter((x) => x.status === 'untested' || x.status === 'available_on_demand').length,
    minimum: times.length ? Math.min(...times) : null,
  }
}
