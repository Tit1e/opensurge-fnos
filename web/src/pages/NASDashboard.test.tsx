// @vitest-environment jsdom
import { cleanup, render, screen, fireEvent } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { request } from '../api'
import { activateLanguage } from '../i18n'
import { NASDashboard } from './NASDashboard'
import { NetworkPulse } from './NetworkPulse'
import type { Overview } from '../types'
vi.mock('../api', () => ({ request: vi.fn(), api: {} }))
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})
it('shows independent data on partial failure and separates observed exits from predictions', async () => {
  activateLanguage('zh-Hans')
  const go = vi.fn()
  vi.mocked(request).mockImplementation(async (path) => {
    if (path === '/api/v1/checkup/tests') return { manual: [], scheduled: [] }
    if (path === '/api/v1/checkup') return { scheduled: [{ id: 'tunnel', state: 'disconnected', at: 10 }] }
    if (path === '/api/v1/route-lookup')
      return {
        host: 'api.example.org',
        at: 20,
        preview: { policy: 'GPT', kind: 'RuleSet' },
        predicted: { chain: ['GPT', 'JP'] },
        observed: [{ chain: ['GPT', 'US'] }],
        live_available: true,
        count: 1,
      }
    throw Error('offline')
  })
  const overview = {
    warnings: [],
    status: { gateway: 'running' },
    providers: { proxy_providers: [], rule_providers: [] },
  } as unknown as Overview
  render(<NASDashboard go={go} refresh={vi.fn()} onOpenConnections={vi.fn()} overview={overview} />)
  await screen.findByText('隧道无可用连接')
  expect(vi.mocked(request).mock.calls.every((c) => !c[1])).toBe(true)
  const input = screen.getByLabelText('查询域名')
  await userEvent.type(input, 'api.example.org{Enter}')
  await screen.findByText('GPT → JP')
  expect(screen.getByText('GPT → US')).toBeTruthy()
  await userEvent.clear(input)
  expect(screen.queryByText('GPT → US')).toBeNull()
  await userEvent.click(screen.getByText('一键体检'))
  expect(request).toHaveBeenCalledWith('/api/v1/checkup/tests', { method: 'POST', body: '{}' })
  expect(go).toHaveBeenCalledWith('checkup')
})
it('shows only measured traffic and allows keyboard inspection', () => {
  activateLanguage('zh-Hans')
  const history = [1, 3].map((i) => ({
    sampled_at: new Date(i * 1000).toISOString(),
    download: i * 1000,
    upload: 0,
    devices: {},
  }))
  render(<NetworkPulse available history={history} />)
  const plot = screen.getByRole('group', { name: '左右方向键查看流量样本' })
  fireEvent.focus(plot)
  fireEvent.keyDown(plot, { key: 'ArrowLeft' })
  expect(plot.querySelector('output')?.textContent).toContain('1 kB/s')
  expect(plot.querySelector('path')?.getAttribute('d')).toMatch(/^M9[0-9]/)
  const upload = screen.getByRole('button', { name: /上传/ })
  fireEvent.click(upload)
  expect(upload.getAttribute('aria-pressed')).toBe('true')
  expect(plot.querySelector('path')?.getAttribute('d')).toMatch(/^M9[0-9].*,100/)
})
