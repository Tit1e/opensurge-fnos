// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { request } from '../api'
import { AdblockPage } from './AdblockPage'
vi.mock('../api', () => ({
  api: { devices: async () => ({ devices: [{ ipv4: '192.168.1.11', id: 'phone' }] }) },
  request: vi.fn(),
  RequestError: class extends Error {},
}))
const start = 1800000000
beforeEach(() => {
  const data = {
    now: start,
    active: true,
    revision: 'abc',
    settings: { enabled: true, devices: {}, entries: [], feed: '', pause: 0, sources: ['global-adblock'] },
    sources: { 'global-adblock': { count: 900, updated: start } },
    history: {
      days: { '2026-12-07': 7 },
      recent: [{ domain: 'ads.example.org', at: start, source: 'global-adblock', ip: '192.168.1.11' }],
    },
    dates: Array.from({ length: 7 }, (_, i) => `2026-12-0${i + 1}`),
  }
  vi.mocked(request).mockImplementation(async (_, init) => {
    if (init?.method === 'PUT') data.settings = JSON.parse(String(init.body))
    return { ...data }
  })
  render(<AdblockPage />)
})
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})
function body() {
  const call = vi.mocked(request).mock.calls.find((x) => x[1]?.method === 'PUT')
  expect(call?.[1]?.headers).toEqual({ 'If-Match': '"abc"' })
  return JSON.parse(String(call?.[1]?.body))
}
it('shows the trend and temporarily allows the observed host only', async () => {
  const user = userEvent.setup()
  await user.click(await screen.findByText('放行 15 分钟'))
  expect(body().entries[0]).toMatchObject({
    domain: 'ads.example.org',
    allow: true,
    suffix: false,
    until: start + 900,
  })
  expect(screen.getByRole('group', { name: '近七天拦截次数' }).children.length).toBe(7)
})
it('uses the NAS clock for pause and keeps existing sources', async () => {
  const user = userEvent.setup()
  await user.click(await screen.findByText('临时暂停'))
  expect(body()).toMatchObject({ pause: start + 900, sources: ['global-adblock'] })
})
it('supports batch block entries and device overrides', async () => {
  const user = userEvent.setup()
  await user.click(await screen.findByText(/黑白名单/))
  await user.selectOptions(screen.getByLabelText('名单类型'), 'deny')
  await user.type(screen.getByLabelText('域名列表'), 'a.example.org{Enter}b.example.org')
  await user.click(screen.getByText('添加规则'))
  expect(body().entries.map((x: { domain: string }) => x.domain)).toEqual(['a.example.org', 'b.example.org'])
  await user.click(screen.getByText('设备例外'))
  await user.selectOptions(await screen.findByLabelText('192.168.1.11'), 'off')
  expect(
    JSON.parse(
      String(
        vi
          .mocked(request)
          .mock.calls.filter((c) => c[1]?.method === 'PUT')
          .at(-1)?.[1]?.body,
      ),
    ).devices,
  ).toEqual({ '192.168.1.11': 'off' })
})
