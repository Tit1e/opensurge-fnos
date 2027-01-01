// @vitest-environment jsdom
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { api, request } from '../api'
import { AIHealthPage } from './AIHealthPage'
import { activateLanguage } from '../i18n'

vi.mock('../api', () => ({ request: vi.fn(), api: { selectPolicy: vi.fn() } }))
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

it('only opts into smart routing after an explicit click and can restore the region', async () => {
  activateLanguage('zh-Hans')
  const user = userEvent.setup()
  const smart = '智能切换 · Claude · US 美国'
  const mode = { selected: 'US 美国', options: [smart], active: false }
  vi.mocked(request).mockResolvedValueOnce({ ...response, modes: { Claude: mode } }).mockResolvedValue({ ...response, modes: { Claude: { ...mode, region: 'US 美国', selected: smart, active: true } } })
  render(<AIHealthPage running />)
  const button = await screen.findByRole('button', { name: smart })
  expect(api.selectPolicy).not.toHaveBeenCalled()
  await user.click(button)
  expect(api.selectPolicy).toHaveBeenCalledWith('Claude', smart)
  await user.click(await screen.findByRole('button', { name: /退出智能切换/ }))
  expect(api.selectPolicy).toHaveBeenLastCalledWith('Claude', 'US 美国')
})

it('shows the verified node and distinguishes regional selection without changing the route',async()=>{
  activateLanguage('zh-Hans')
  const mode={selected:'智能切换 · Claude · US 美国',region:'US 美国',active:true,options:[],leaf:'US node',stable:true}
  vi.mocked(request).mockResolvedValue({...response,modes:{Claude:mode}})
  render(<AIHealthPage running />)
  expect(await screen.findByText('独立出口')).toBeTruthy()
  expect(screen.getByText('US node')).toBeTruthy()
  expect(api.selectPolicy).not.toHaveBeenCalled()
})
