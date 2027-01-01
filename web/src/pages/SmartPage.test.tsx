// @vitest-environment jsdom
import { render, screen, cleanup, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi, afterEach } from 'vitest'
import { SmartPage } from './SmartPage'
import { request } from '../api'
import { activateLanguage } from '../i18n'
vi.mock('../api', () => ({ request: vi.fn() }))
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})
it('keeps monitoring until explicitly managed and saves only the selected group', async () => {
  activateLanguage('zh-Hans')
  vi.mocked(request).mockResolvedValue({
    groups: [
      {
        service: 'AI',
        mode: 'monitor',
        state: 'ok',
        selected: 'JP 日本',
        region: 'JP 日本',
        regions: ['JP 日本'],
        optimize: false,
      },
    ],
  })
  const user = userEvent.setup()
  render(<SmartPage />)
  await user.click(await screen.findByRole('button', { name: '智能托管' }))
  expect(request).toHaveBeenCalledTimes(1)
  await user.click(screen.getByText('保存并应用'))
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith('/api/v1/smart', {
      method: 'PUT',
      body: JSON.stringify({
        service: 'AI',
        mode: 'managed',
        region: 'JP 日本',
        optimize: false,
        expected: 'JP 日本',
      }),
    }),
  )
})
