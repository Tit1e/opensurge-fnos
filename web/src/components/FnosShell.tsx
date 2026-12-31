import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Drawer } from 'vaul'
import { motion, MotionConfig } from 'motion/react'
import { Toaster, toast } from 'sonner'
import {
  Activity,
  ArrowLeftRight,
  Bell,
  Boxes,
  Cable,
  CircleGauge,
  CloudDownload,
  DatabaseBackup,
  House,
  Menu,
  MonitorSmartphone,
  Moon,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  Radio,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Sun,
  X,
  type LucideIcon,
} from 'lucide-react'
import { useCompactLayout } from '../hooks/useCompactLayout'
import type { Theme } from '../hooks/useTheme'
import { t } from '../i18n'
import { StatusDot } from './Common'
import type { AppShellProps } from './AppShell'

const icons: Record<string, LucideIcon> = {
  dashboard: House,
  network: Network,
  sources: Boxes,
  devices: MonitorSmartphone,
  policies: ArrowLeftRight,
  connections: Cable,
  connectivity: Radio,
  adblock: ShieldCheck,
  checkup: CircleGauge,
  'ai-health': Sparkles,
  notifications: Bell,
  backups: DatabaseBackup,
  updates: CloudDownload,
  diagnostics: Activity,
  settings: SlidersHorizontal,
}
const tabs = ['dashboard', 'policies', 'devices', 'adblock', 'settings']

export function Sheet({ title, children, close }: { title: string; children: ReactNode; close: () => void }) {
  return (
    <Drawer.Root
      handleOnly
      autoFocus
      open
      onOpenChange={(value) => {
        if (!value) close()
      }}
      repositionInputs={false}
    >
      <Drawer.Portal>
        <Drawer.Overlay className="os-shade" />
        <Drawer.Content className="os-sheet" aria-describedby={undefined}>
          <Drawer.Handle />
          <div className="os-sheet-head">
            <Drawer.Title>{title}</Drawer.Title>
            <Drawer.Close aria-label={t('关闭')}>
              <X size={20} />
            </Drawer.Close>
          </div>
          <div className="os-sheet-body">{children}</div>
        </Drawer.Content>
      </Drawer.Portal>
    </Drawer.Root>
  )
}

function usePull(enabled: boolean) {
  const [distance, setDistance] = useState(0)
  useEffect(() => {
    if (!enabled) return
    let start: number | undefined,
      delta = 0
    const reset = () => {
      start = undefined
      delta = 0
      setDistance(0)
    }
    const down = (e: TouchEvent) => {
      reset()
      if (
        window.scrollY <= 0 &&
        e.touches.length === 1 &&
        !(e.target as Element).closest('button,input,textarea,select,[role=dialog],.nd-plot')
      )
        start = e.touches[0].clientY
    }
    const move = (e: TouchEvent) => {
      if (start === undefined) return
      if (window.scrollY > 0 || e.touches.length !== 1) return reset()
      delta = Math.max(0, e.touches[0].clientY - start)
      setDistance(Math.min(90, delta))
    }
    const up = () => {
      if (delta >= 80) {
        window.dispatchEvent(new Event('opensurge:refresh'))
        toast(t('正在刷新…'), { duration: 1400 })
      }
      reset()
    }
    document.addEventListener('touchstart', down, { passive: true })
    document.addEventListener('touchmove', move, { passive: true })
    document.addEventListener('touchcancel', reset)
    document.addEventListener('touchend', up)
    return () => {
      document.removeEventListener('touchstart', down)
      document.removeEventListener('touchmove', move)
      document.removeEventListener('touchcancel', reset)
      document.removeEventListener('touchend', up)
    }
  }, [enabled])
  return distance
}

export function FnosShell<Page extends string>({
  page,
  nav,
  status,
  statusLabel,
  onNavigate,
  footer,
  overlays,
  children,
  theme,
  onTheme,
}: AppShellProps<Page> & { theme: Theme; onTheme: () => void }) {
  const compact = useCompactLayout()
  const [open, setOpen] = useState(false)
  const [rail, setRail] = useState(false)
  const previous = useRef(page)
  const distance = usePull(compact && !open && page === 'dashboard')
  useEffect(() => {
    setOpen(false)
    if (previous.current !== page && page !== 'connections' && page !== 'policies' && !location.hash)
      window.scrollTo({ top: 0 })
    previous.current = page
  }, [page, compact])
  const navigate = (id: string) => {
    const item = nav.find((n) => n.id === id)
    if (item && onNavigate(item.id)) setOpen(false)
  }
  const active = open || !tabs.includes(page) ? 'settings' : page
  const brand = (
    <div className="os-brand">
      <img src="/opensurge-icon.png" alt="" />
      <strong>OpenSurge</strong>
      <small>fnOS</small>
    </div>
  )
  const appearance = (
    <button className="os-icon" aria-label={t(theme === 'light' ? '深色模式' : '浅色模式')} onClick={onTheme}>
      {theme === 'light' ? <Moon size={18} /> : <Sun size={18} />}
    </button>
  )
  const links = (
    <nav className="os-links" aria-label={t('页面导航')}>
      {nav.map(({ id, label }) => {
        const Icon = icons[id]
        return (
          <button
            key={id}
            title={t(label)}
            aria-label={t(label)}
            aria-current={id === page ? 'page' : undefined}
            onClick={() => navigate(id)}
          >
            <Icon size={18} />
            <span>{t(label)}</span>
          </button>
        )
      })}
    </nav>
  )
  return (
    <MotionConfig reducedMotion="user">
      <div className={'app-shell os-shell' + (!compact && rail ? ' os-rail' : '')}>
        {compact ? (
          <>
            <header className="os-top">
              {brand}
              {appearance}
              <button className="os-state" onClick={() => navigate('checkup')}>
                <StatusDot status={status} />
                {statusLabel}
              </button>
              <button className="os-icon" aria-label={t('打开导航')} onClick={() => setOpen(true)}>
                <Menu size={19} />
              </button>
            </header>
            {open && (
              <Sheet title={t('设置')} close={() => setOpen(false)}>
                {footer}
                {links}
              </Sheet>
            )}
            <nav className="os-tabs" aria-label={t('快捷导航')}>
              {tabs.map((id, j) => {
                const Icon = icons[id]
                return (
                  <button
                    key={id}
                    aria-current={id === active ? 'page' : undefined}
                    onClick={() => (id === 'settings' ? setOpen(true) : navigate(id))}
                  >
                    {id === active && (
                      <motion.span
                        layoutId="tab-highlight"
                        transition={{ type: 'spring', stiffness: 420, damping: 36 }}
                      />
                    )}
                    <Icon size={20} />
                    <b>{t(['总览', '策略', '设备', '防护', '设置'][j])}</b>
                  </button>
                )
              })}
            </nav>
          </>
        ) : (
          <aside className="os-side">
            <div className="os-side-head">
              {brand}
              <button
                className="os-icon"
                aria-label={t(rail ? '展开侧栏' : '收起侧栏')}
                onClick={() => setRail(!rail)}
              >
                {rail ? <PanelLeftOpen size={19} /> : <PanelLeftClose size={19} />}
              </button>
            </div>
            {links}
            {rail ? (
              <button className="os-icon" aria-label={t('设置')} onClick={() => setRail(false)}>
                <SlidersHorizontal />
              </button>
            ) : (
              footer
            )}
          </aside>
        )}
        {distance > 0 && compact && !open && page === 'dashboard' && (
          <div className="os-pull">{t(distance >= 80 ? '松开刷新' : '下拉刷新')}</div>
        )}
        <main className="workspace" data-page={page}>
          {children}
        </main>
        {overlays}
        <Toaster theme={theme} position="top-center" />
      </div>
    </MotionConfig>
  )
}
