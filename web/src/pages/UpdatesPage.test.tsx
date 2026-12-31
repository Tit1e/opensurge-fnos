// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { request } from '../api'
import { UpdatesPage } from './UpdatesPage'
vi.mock('../api', () => ({ request: vi.fn() }))
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})
const data = {
  current: 'v0.4.7',
  arch: 'amd64',
  checked: 1,
  release: { tag_name: 'v0.4.8', file: 'opensurge_0.4.8_x86.fpk', body: '<b>release</b>' },
  tunnel: { at: 1, state: 'ok', failures: 0 },
  newer: true,
}
it('renders notes as text and only links to the checked version', async () => {
  vi.mocked(request).mockResolvedValue(data)
  render(<UpdatesPage />)
  expect((await screen.findByText('校验并下载安装包')).getAttribute('href')).toBe(
    '/api/v1/updates/download?tag=v0.4.8',
  )
  expect(screen.getByText('<b>release</b>')).toBeTruthy()
  expect(screen.getByText('状态已过期')).toBeTruthy()
  await userEvent.setup().click(screen.getByText('检查更新'))
  expect(request).toHaveBeenCalledWith('/api/v1/updates/check', { method: 'POST' })
})
it('never offers installation after a failed check', async () => {
  vi.mocked(request).mockResolvedValue({ ...data, failed: true })
  render(<UpdatesPage />)
  expect(await screen.findByText('检查失败，请稍后重试。')).toBeTruthy()
  expect(screen.queryByText('校验并下载安装包')).toBeNull()
})
