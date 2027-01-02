import { Moon, Sun } from 'lucide-react'
import * as Switch from '@radix-ui/react-switch'
import type { Theme, ThemePreference } from '../../hooks/useTheme'
import { t } from '../../i18n'

export function Appearance({
  preference,
  theme,
  change,
}: {
  preference: ThemePreference
  theme: Theme
  change: (value: ThemePreference) => void
}) {
  return (
    <div className="os-appearance">
      <label className="flex items-center justify-between gap-2">
        {t('跟随系统')}
        <Switch.Root
          className="os-switch"
          checked={preference === 'system'}
          onCheckedChange={(v) => change(v ? 'system' : theme)}
        >
          <Switch.Thumb />
        </Switch.Root>
      </label>
      <div className="flex gap-2" role="group" aria-label={t('外观')}>
        {(['light', 'dark'] as const).map((v) => (
          <button key={v} aria-pressed={preference === v} onClick={() => change(v)}>
            {v === 'light' ? <Sun size={16} aria-hidden /> : <Moon size={16} aria-hidden />}
            {t(v === 'light' ? '浅色模式' : '深色模式')}
          </button>
        ))}
      </div>
    </div>
  )
}
