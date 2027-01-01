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

it('shows comparable candidates and independent progress for AI groups', async () => {
  activateLanguage('zh-Hans')
  vi.mocked(request).mockResolvedValue({
    groups: [],
    ai_decisions: {
      GPT: [
        {
          at: 1,
          target: 'openai',
          result: 'keep',
          current: 'A',
          baseline: 245,
          candidates: [
            { name: 'B', provider: 'lab', ms: 300, streak: 0, reasons: ['fast'] },
            { name: 'C', provider: 'lab', ms: 168, streak: 0, reasons: ['fast', 'gain'] },
          ],
        },
      ],
    },
  })
  render(<SmartPage />)
  await userEvent.click(await screen.findByText(/GPT · 近 24/))
  expect(screen.getByText(/31.4%/)).toBeTruthy()
  expect(screen.getByText(/最快候选/).parentElement?.textContent).toContain('lab · C')
  expect(screen.getByText(/改善不足/)).toBeTruthy()
})
