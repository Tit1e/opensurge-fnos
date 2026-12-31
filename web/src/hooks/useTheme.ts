import { useEffect, useState, type SetStateAction } from 'react'

export type Theme = 'dark' | 'light'
export type ThemePreference = Theme | 'system'
const key = 'opensurge-theme'
const valid = (value: unknown): value is ThemePreference =>
  value === 'dark' || value === 'light' || value === 'system'
const systemTheme = (): Theme =>
  typeof window.matchMedia === 'function' && window.matchMedia('(prefers-color-scheme: light)').matches
    ? 'light'
    : 'dark'

function initialPreference(): ThemePreference {
  try {
    const stored = window.localStorage.getItem(key)
    return valid(stored) ? stored : 'system'
  } catch {
    return 'system'
  }
}

// Native windows share an origin. Preserve explicit choices, and keep following
// macOS when the user chooses System instead of freezing its current appearance.
export function useTheme(enabled = true) {
  const [preference, setPreference] = useState<ThemePreference>(initialPreference)
  const [system, setSystem] = useState(systemTheme)
  const theme = preference === 'system' ? system : preference
  useEffect(() => {
    if (!enabled) return
    document.documentElement.dataset.theme = theme
    if (import.meta.env.MODE === 'fnos') {
      document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]').forEach((meta) => {
        meta.content = theme === 'dark' ? '#0e1016' : '#e2efff'
      })
    }
    try {
      window.localStorage.setItem(key, preference)
      window.dispatchEvent(new Event('opensurge:appearance'))
    } catch {
      /* 隐私浏览仍可切换当前外观 */
    }
  }, [theme, preference, enabled])
  useEffect(() => {
    const sync = () => setPreference(initialPreference())
    window.addEventListener('opensurge:appearance', sync)
    const media = window.matchMedia?.('(prefers-color-scheme: light)')
    const appearanceChanged = () => setSystem(systemTheme())
    const changed = (event: StorageEvent) => {
      if (event.key === key && valid(event.newValue)) setPreference(event.newValue)
    }
    media?.addEventListener('change', appearanceChanged)
    window.addEventListener('storage', changed)
    return () => {
      window.removeEventListener('opensurge:appearance', sync)
      media?.removeEventListener('change', appearanceChanged)
      window.removeEventListener('storage', changed)
    }
  }, [])
  const setTheme = (value: SetStateAction<Theme>) =>
    setPreference(typeof value === 'function' ? value(theme) : value)
  return [theme, setTheme, preference, setPreference] as const
}
