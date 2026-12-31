// @vitest-environment jsdom
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { request } from '../api'
import { activateLanguage } from '../i18n'
import { NotificationsPage } from './NotificationsPage'

vi.mock('../api', () => ({ request: vi.fn() }))
afterEach(() => { cleanup(); vi.resetAllMocks() })
const settings = { enabled: false, ai: true, subscriptions: true, network: true }
it('prevents enabling without device pairing', async () => {
  activateLanguage('zh-Hans')
  vi.mocked(request).mockResolvedValue({ settings, paired: false, events: [] })
  render(<NotificationsPage />)
  await screen.findByText('未配置设备密钥')
  expect((screen.getByLabelText('启用 Bark 推送') as HTMLInputElement).disabled).toBe(true)
})
it('only sends a test after explicit activation and click', async () => {
  activateLanguage('zh-Hans')
  const user = userEvent.setup()
  vi.mocked(request).mockResolvedValueOnce({ settings, paired: true, events: [] }).mockResolvedValue({ settings: { ...settings, enabled: true }, paired: true, events: [] })
  render(<NotificationsPage />)
  await user.click(await screen.findByLabelText('启用 Bark 推送'))
  expect(request).toHaveBeenCalledWith('/api/v1/bark', { method: 'PUT', body: JSON.stringify({ ...settings, enabled: true }) })
  await user.click(screen.getByText('发送测试通知'))
  await waitFor(() => expect(request).toHaveBeenCalledWith('/api/v1/bark/test', { method: 'POST' }))
})
