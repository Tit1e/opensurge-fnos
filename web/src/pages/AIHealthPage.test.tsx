// @vitest-environment jsdom
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { request } from '../api'
import { AIHealthPage } from './AIHealthPage'
import { activateLanguage } from '../i18n'

vi.mock('../api', () => ({ request: vi.fn() }))
afterEach(() => { cleanup(); vi.resetAllMocks() })

const latest = { at: Math.floor(Date.now() / 1000), status: 'challenge', http: 403, first_ms: 451, chain: ['Claude', 'US', 'example'] }
const response = { enabled: { Claude: true }, targets: [{ group: 'Claude', id: 'claude', host: 'claude.ai', latest, count: 2, reachable: 1, failures: 0 }] }

it('separates challenges from timeouts and submits only fixed target IDs', async () => {
  activateLanguage('zh-Hans')
  const user = userEvent.setup()
  vi.mocked(request).mockResolvedValue(response)
  render(<AIHealthPage running />)
  await screen.findByText(/人机验证/)
  expect(screen.getByText(/Claude → US → example/)).toBeTruthy()
  expect(screen.getByText(/50.0%/)).toBeTruthy()
  await user.click(screen.getByText('立即检查'))
  expect(request).toHaveBeenCalledWith('/api/v1/ai-health/tests?detail=', { method: 'POST', body: '{"id":"claude"}' })
  vi.mocked(request).mockResolvedValue({ ...response, targets: [{ ...response.targets[0], history: [{ at: latest.at - 60, status: 'timeout' }] }] })
  await user.click(screen.getByText('查看记录'))
  await screen.findByText(/请求超时/)
  await user.click(screen.getByRole('checkbox'))
  await waitFor(() => expect(request).toHaveBeenCalledWith('/api/v1/ai-health/settings?detail=claude', { method: 'PUT', body: '{"group":"Claude","enabled":false}' }))
})

it('does not offer probes when the gateway is stopped', async () => {
  activateLanguage('zh-Hans')
  vi.mocked(request).mockResolvedValue(response)
  render(<AIHealthPage running={false} />)
  expect((await screen.findByText('立即检查') as HTMLButtonElement).disabled).toBe(true)
  expect(request).toHaveBeenCalledTimes(1)
})
