import { expect, it } from 'vitest'
import { mobileHealth } from './mobileHealth'
import type { ProxyHealthEntry } from './types'
it('counts physical probes once without treating groups and direct actions as nodes', () => {
  const entries = new Map<string, ProxyHealthEntry>()
  for (const [key, type, status] of [
    ['A', 'Vless', 'reachable'],
    ['B', 'Trojan', 'unreachable'],
    ['C', 'AnyTLS', 'timeout'],
    ['D', 'Selector', 'reachable'],
    ['E', 'URLTest', 'reachable'],
    ['F', 'Direct', 'reachable'],
    ['G', 'Vless', 'untested'],
  ] as const)
    entries.set(key, { type, name: 'same', probeable: true, udp: false, status, delay_ms: key === 'A' ? 50 : 1 })
  expect(mobileHealth([...entries.keys(), 'A', 'missing'], entries)).toEqual({
    ids: ['A', 'B', 'C', 'G'],
    reachable: 1,
    timeout: 1,
    unavailable: 1,
    untested: 1,
    minimum: 50,
  })
})
