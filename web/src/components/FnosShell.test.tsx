// @vitest-environment jsdom
import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { FnosShell } from './FnosShell'
import { Appearance } from './ui/Appearance'
import { activateLanguage } from '../i18n'
import { useTheme } from '../hooks/useTheme'
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  localStorage.clear()
})
function mount(compact: boolean) {
  activateLanguage('zh-Hans')
  vi.stubGlobal('matchMedia', (q: string) => ({
    matches: compact && q.includes('900px'),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    addListener: vi.fn(),
    removeListener: vi.fn(),
  }))
  const go = vi.fn(() => false)
  function App() {
    const [theme, setTheme, pref, change] = useTheme()
    return (
      <FnosShell
        page="dashboard"
        status="running"
        theme={theme}
        onTheme={() => setTheme(theme === 'dark' ? 'light' : 'dark')}
        onNavigate={go}
        statusLabel="运行中"
        nav={['dashboard', 'devices', 'adblock', 'policies', 'updates'].map((id) => ({ id, label: id, icon: '' }))}
        footer={<Appearance preference={pref} theme={theme} change={change} />}
        overlays={null}
      >
        content
      </FnosShell>
    )
  }
  render(<App />)
  return go
}
it('keeps rejected navigation on the current tab and supports system appearance in settings', async () => {
  const go = mount(true),
    user = userEvent.setup()
  const tabs = within(screen.getByRole('navigation', { name: '快捷导航' }))
  await user.click(tabs.getByText('设备'))
  expect(go).toHaveBeenCalledWith('devices')
  expect(tabs.getByText('总览').parentElement?.getAttribute('aria-current')).toBe('page')
  await user.click(screen.getByLabelText('浅色模式'))
  expect(document.documentElement.dataset.theme).toBe('light')
  await user.click(tabs.getByText('设置'))
  const dialog = within(await screen.findByRole('dialog'))
  await user.click(dialog.getByRole('switch'))
  expect(localStorage.getItem('opensurge-theme')).toBe('system')
  await user.click(dialog.getByText('updates'))
  expect(go).toHaveBeenCalledWith('updates')
  expect(screen.getByRole('dialog')).toBeTruthy()
})
it('keeps named desktop navigation available when collapsed', async () => {
  const go = mount(false)
  await userEvent.click(screen.getByLabelText('收起侧栏'))
  await userEvent.click(screen.getByLabelText('updates'))
  expect(go).toHaveBeenCalledWith('updates')
  expect(screen.getByLabelText('展开侧栏')).toBeTruthy()
})
