// @vitest-environment jsdom
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { it, expect, vi, afterEach } from 'vitest'
import { aggregate } from './LongRanks'
import { UsagePage } from './UsagePage'
import { request } from '../api'
import { activateLanguage } from '../i18n'
vi.mock('../api', () => ({ request: vi.fn() }))
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})
it('separates providers, weights by samples, and withholds low confidence scores', () => {
  const a = {
    name: 'same',
    id: '1',
    day: Math.floor(Date.now() / 1000),
    service: 'GPT',
    provider: 'a',
    samples: 5,
    ok: 5,
    sum: 1000,
    measured: 5,
  }
  const list = [
    a,
    { ...a, provider: 'b', samples: 1, ok: 0, sum: 0, measured: 0 },
    { ...a, day: a.day - 9 * 86400 },
  ]
  expect(aggregate(list, 7, false).map((x) => x.score)).toEqual([99, null])
  expect(aggregate(list, 30, true)[0].samples).toBe(10)
  expect(a.samples).toBe(5)
})
it('changes windows and preserves unknown traffic', async () => {
  activateLanguage('zh-Hans')
  const user = userEvent.setup()
  vi.mocked(request).mockImplementation(async (path) => ({
    span: String(path).split('=')[1],
    usage: {
      total: { up: 100, down: 100 },
      seconds: 60,
      devices: { unclassified: { up: 100, down: 100 } },
      routes: { unknown: { up: 100, down: 100 } },
    },
    names: {},
    points: [],
  }))
  render(<UsagePage />)
  await screen.findByText('设备排行')
  expect(screen.getAllByText('未归属')).toHaveLength(2)
  await user.click(screen.getByText('本月'))
  await waitFor(() => expect(request).toHaveBeenCalledWith('/api/v1/usage?span=month'))
})
