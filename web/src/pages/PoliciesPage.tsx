import { mobileHealth } from '../mobileHealth'
import { useCompactLayout } from '../hooks/useCompactLayout'
import { Gauge, Server } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { api } from '../api'
import { Empty, PageHeader } from '../components/Common'
import type { ConnectionRefreshSuggestion } from '../components/ConnectionRefreshPrompts'
import { OutletSummary } from '../components/OutletSummary'
import { PolicyGroupHealthCard } from '../components/PolicyGroupHealthCard'
import { PolicyGroupNav } from '../components/PolicyGroupNav'
import { usePolicyWorkspace } from '../hooks/usePolicyWorkspace'
import { groupMembers } from '../proxyHealth'
import { policyDisplayName, policyMemberLabel } from '../policyDisplay'
import type { LocalRouting, Overview, ProxyGroup, ProxyHealthEntry } from '../types'
import { t } from '../i18n'

export type PolicyScope = 'all' | 'global' | 'device'

export type PoliciesViewState = {
  search: string
  scope: PolicyScope
  activeGroup: string | null
}

type PoliciesPageProps = {
  overview: Overview | null
  onChanged: () => Promise<void>
  viewState: PoliciesViewState
  onViewStateChange: (patch: Partial<PoliciesViewState>) => void
  restoreScrollY: number | null
  onScrollPositionChange: (scrollY: number) => void
  onSuggestConnectionRefresh?: (suggestion: ConnectionRefreshSuggestion) => void
}

// 分类仅用于移动端显示，所有匹配和切换仍使用原始组名与探测 ID。
const advanced = ['自动选择', '手动选择', '漏网之鱼', 'GLOBAL', 'JP 日本', 'US 美国', 'HK 香港']
const category = (name: string) =>
  advanced.includes(name)
    ? '高级策略'
    : name.startsWith('device/')
      ? '设备策略'
      : /gpt|claude|antigravity|\bai\b/i.test(name)
        ? 'AI 服务'
        : /流媒体|netflix|youtube|disney|影音/i.test(name)
          ? '影音娱乐'
          : '通用分流'
const categories = ['通用分流', 'AI 服务', '影音娱乐', '设备策略', '高级策略']
const emptyGroups: ProxyGroup[] = []

export function PoliciesPage({
  overview,
  onChanged,
  viewState,
  onViewStateChange,
  restoreScrollY,
  onScrollPositionChange,
  onSuggestConnectionRefresh,
}: PoliciesPageProps) {
  const mobile = useCompactLayout() && import.meta.env.MODE === 'fnos'
  const { search, scope, activeGroup } = viewState
  const refreshKey = JSON.stringify([
    overview?.revision,
    overview?.status.gateway,
    overview?.status.mihomo,
    overview?.desired_digest,
    overview?.applied_digest,
    overview?.desired_profile_digest,
    overview?.applied_profile_digest,
    overview?.policies,
  ])
  const {
    snapshot,
    byName,
    testing,
    loading,
    error,
    refresh,
    test,
    select: selectWorkspacePolicy,
  } = usePolicyWorkspace(refreshKey)
  const groupRefs = useRef(new Map<string, HTMLElement>())
  const controlsRef = useRef<HTMLDivElement | null>(null)
  const navigationTargetRef = useRef<string | null>(activeGroup)
  const navigationUnlockTimerRef = useRef<number | null>(null)
  const initialRestoreGroup = useRef(activeGroup)
  const initialRestoreScrollY = useRef(restoreScrollY)
  const initialRestoreDone = useRef(false)
  const activeGroupRef = useRef(activeGroup)
  activeGroupRef.current = activeGroup
  const groups = snapshot?.groups ?? emptyGroups
  const filteredGroups = useMemo(() => {
    const query = search.trim().toLowerCase()
    return groups.flatMap((group) => {
      const device = group.name.startsWith('device/')
      if (!mobile && ((scope === 'global' && device) || (scope === 'device' && !device))) return []
      // Resolve duplicate names before searching. Filtering must not make
      // a later member selectable or test nodes hidden from the view.
      const members = groupMembers(group)
      const wholeGroup =
        !query ||
        group.name.toLowerCase().includes(query) ||
        policyDisplayName(group.name, byName.get(group.name)).toLowerCase().includes(query)
      const options = wholeGroup
        ? members
        : members.filter(
            ({ name, key }) =>
              name.toLowerCase().includes(query) ||
              policyMemberLabel(name, byName.get(key)).toLowerCase().includes(query),
          )
      return wholeGroup || options.length ? [{ group, members, options }] : []
    })
  }, [groups, scope, search, byName, mobile])
  const [categoryFilter, setCategoryFilter] = useState('')
  const visibleGroups = useMemo(
    () =>
      mobile
        ? categories.flatMap((label) =>
            categoryFilter && categoryFilter !== label
              ? []
              : filteredGroups.filter((x) => category(x.group.name) === label),
          )
        : filteredGroups,
    [mobile, categoryFilter, filteredGroups],
  )
  const groupNames = useMemo(() => visibleGroups.map(({ group }) => group.name), [visibleGroups])
  const visibleNames = useMemo(
    () => [...new Set(visibleGroups.flatMap(({ options }) => options.map((member) => member.key)))],
    [visibleGroups],
  )
  const testableNames = useMemo(
    () => visibleNames.filter((name) => byName.get(name)?.probeable),
    [visibleNames, byName],
  )
  const reachable = visibleNames.filter((name) => byName.get(name)?.status === 'reachable').length
  const tested = visibleNames.filter((name) => {
    const status = byName.get(name)?.status
    return status && status !== 'untested' && status !== 'not_applicable'
  }).length

  const select = async (group: string, policy: string) => {
    const previous = groups.find((item) => item.name === group)?.selected
    const updated = await selectWorkspacePolicy(group, policy)
    const deviceID = deviceIDFromPolicyGroup(group)
    if (updated.mode === 'running' && previous !== policy) {
      const selected = updated.groups.find((item) => item.name === group)
      const selection = policyMemberLabel(policy, byName.get(selected?.selected_probe_id || policy))
      onSuggestConnectionRefresh?.(
        deviceID
          ? { key: `device:${deviceID}`, scope: 'device', deviceID, subject: deviceID, selection }
          : {
              key: `policy_group:${group}`,
              scope: 'policy_group',
              group,
              subject: policyDisplayName(group, byName.get(group)),
              selection,
            },
      )
    }
    try {
      await onChanged()
    } catch {
      /* The selection succeeded; overview refresh is best-effort. */
    }
  }

  const registerGroup = useCallback(
    (name: string) => (node: HTMLElement | null) => {
      if (node) groupRefs.current.set(name, node)
      else groupRefs.current.delete(name)
    },
    [],
  )

  const navigateToGroup = useCallback(
    (name: string) => {
      const target = groupRefs.current.get(name)
      if (!target) return
      const reducedMotion =
        typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
      navigationTargetRef.current = name
      activeGroupRef.current = name
      if (navigationUnlockTimerRef.current !== null) window.clearTimeout(navigationUnlockTimerRef.current)
      navigationUnlockTimerRef.current = window.setTimeout(
        () => {
          navigationTargetRef.current = null
          navigationUnlockTimerRef.current = null
        },
        reducedMotion ? 100 : 1200,
      )
      onViewStateChange({ activeGroup: name })
      target.scrollIntoView?.({ behavior: reducedMotion ? 'auto' : 'smooth', block: 'start' })
    },
    [onViewStateChange],
  )

  useEffect(
    () => () => {
      if (navigationUnlockTimerRef.current !== null) window.clearTimeout(navigationUnlockTimerRef.current)
    },
    [],
  )

  useLayoutEffect(() => {
    if (!snapshot || initialRestoreDone.current) return
    initialRestoreDone.current = true
    if (mobile) {
      window.scrollTo({ top: initialRestoreScrollY.current ?? 0 })
      return
    }
    const name = initialRestoreGroup.current
    const target = name ? groupRefs.current.get(name) : undefined
    if (target) {
      target.scrollIntoView?.({ behavior: 'auto', block: 'start' })
      navigationUnlockTimerRef.current = window.setTimeout(() => {
        navigationTargetRef.current = null
        navigationUnlockTimerRef.current = null
      }, 250)
    } else if (initialRestoreScrollY.current !== null)
      window.scrollTo?.({ top: initialRestoreScrollY.current, behavior: 'auto' })
  }, [snapshot])

  useEffect(() => {
    if (!snapshot) return
    if (activeGroup && !groupNames.includes(activeGroup)) onViewStateChange({ activeGroup: null })
  }, [snapshot, activeGroup, groupNames, onViewStateChange])

  useEffect(() => {
    if (!snapshot) return
    let frame = 0
    const syncActiveGroup = () => {
      frame = 0
      onScrollPositionChange(window.scrollY)
      if (mobile) return
      const marker = Math.min(180, Math.max(96, window.innerHeight * 0.2))
      const atPageBottom =
        window.scrollY > 0 && window.scrollY + window.innerHeight >= document.documentElement.scrollHeight - 2
      const lockedGroup = navigationTargetRef.current
      const lockedElement = lockedGroup ? groupRefs.current.get(lockedGroup) : undefined
      const controlsBottom = controlsRef.current?.getBoundingClientRect().bottom ?? marker
      const lockedTop = lockedElement?.getBoundingClientRect().top
      const reachedLockedGroup = lockedTop !== undefined && Math.abs(lockedTop - controlsBottom - 8) <= 12
      if (lockedGroup && lockedElement && !reachedLockedGroup && !atPageBottom) {
        if (lockedGroup !== activeGroupRef.current) onViewStateChange({ activeGroup: lockedGroup })
        return
      }
      if (lockedGroup && (reachedLockedGroup || atPageBottom)) {
        navigationTargetRef.current = null
        if (navigationUnlockTimerRef.current !== null) window.clearTimeout(navigationUnlockTimerRef.current)
        navigationUnlockTimerRef.current = null
      }
      let nextGroup: string | null = null
      for (const name of groupNames) {
        const element = groupRefs.current.get(name)
        if (!element) continue
        if (element.getBoundingClientRect().top <= marker) nextGroup = name
        else break
      }
      if (!nextGroup && activeGroupRef.current && groupNames.includes(activeGroupRef.current)) {
        const activeElement = groupRefs.current.get(activeGroupRef.current)
        const activeRect = activeElement?.getBoundingClientRect()
        if (activeRect && activeRect.top < window.innerHeight && activeRect.bottom > controlsBottom)
          nextGroup = activeGroupRef.current
      }
      const lastGroup = groupNames.at(-1)
      const lastElement = lastGroup ? groupRefs.current.get(lastGroup) : undefined
      if (atPageBottom && lastGroup && lastElement && lastElement.getBoundingClientRect().top < window.innerHeight)
        nextGroup = lastGroup
      if (nextGroup !== activeGroupRef.current) onViewStateChange({ activeGroup: nextGroup })
    }
    const scheduleSync = () => {
      if (!frame) frame = window.requestAnimationFrame(syncActiveGroup)
    }
    syncActiveGroup()
    window.addEventListener('scroll', scheduleSync, { passive: true })
    window.addEventListener('resize', scheduleSync)
    return () => {
      window.cancelAnimationFrame(frame)
      window.removeEventListener('scroll', scheduleSync)
      window.removeEventListener('resize', scheduleSync)
    }
  }, [snapshot, groupNames, onScrollPositionChange, onViewStateChange, mobile])

  const groupCard = ({ group, members, options }: (typeof filteredGroups)[number]) => (
    <PolicyGroupHealthCard
      key={group.name}
      group={group}
      members={members}
      options={options}
      healthByName={byName}
      testing={testing}
      onTest={test}
      onSelect={(policy) => select(group.name, policy)}
      articleRef={registerGroup(group.name)}
      navigationActive={group.name === activeGroup}
    />
  )
  const health = mobileHealth(testableNames, byName)
  return (
    <>
      {mobile ? (
        <>
          <div className="m-heading">
            <div>
              <h1>{t('策略与节点')}</h1>
              <small>
                {visibleGroups.length} {t('个策略组')} · {health.ids.length} {t('个节点')}
              </small>
            </div>
            <button
              className="primary m-action"
              disabled={!health.ids.length || testing.size > 0}
              onClick={() => void test(health.ids)}
            >
              <Gauge size={16} />
              {t(testing.size ? '检测中…' : search || categoryFilter ? '检测筛选结果' : '检测全部')}
            </button>
          </div>
          <section className="m-list m-metrics">
            <div className="m-between">
              <h2>{t('节点健康')}</h2>
              <small>
                {snapshot
                  ? t(snapshot.mode === 'running' ? '运行中配置' : '待启动配置')
                  : loading
                    ? t('加载中…')
                    : '—'}
              </small>
            </div>
            <div className="m-values">
              {[
                ['可达', health.reachable],
                ['不可达', health.unavailable],
                ['最低延迟', health.minimum ? health.minimum + ' ms' : '—'],
              ].map(([key, val]) => (
                <div key={key}>
                  <small>{t(String(key))}</small>
                  <b>{snapshot ? val : '—'}</b>
                </div>
              ))}
            </div>
            {snapshot && !!(health.timeout + health.untested) && (
              <small>
                {t('超时')} {health.timeout} · {t('未检测')} {health.untested}
              </small>
            )}
          </section>
        </>
      ) : (
        <PageHeader
          eyebrow="POLICIES"
          title="策略与节点健康"
          description="查看当前配置的策略组、节点选择与延迟；未启动网关时也可以提前选择出口。"
          action={
            <div className="policy-header-actions">
              {snapshot && (
                <span className={`effect-badge ${snapshot.mode === 'running' ? 'live' : ''}`}>
                  {t(snapshot.mode === 'running' ? '运行中配置' : '待启动配置')}
                </span>
              )}
              <button
                className="primary"
                type="button"
                disabled={!testableNames.length || testableNames.some((name) => testing.has(name))}
                onClick={() => void test(testableNames)}
              >
                {testing.size ? t('正在检测 {{count}} 个节点…', { count: testing.size }) : t('检测当前视图')}
              </button>
            </div>
          }
        />
      )}
      <LocalMacGlobalPolicy
        running={overview?.status.gateway === 'running'}
        healthByName={byName}
        testing={testing}
        onTest={test}
        onChanged={async () => {
          await onChanged()
          await refresh()
        }}
        onSuggestConnectionRefresh={onSuggestConnectionRefresh}
      />
      {mobile ? (
        <div ref={controlsRef}>
          <input
            className="m-search"
            type="search"
            aria-label={t('搜索策略组或节点')}
            placeholder={t('搜索策略组或节点')}
            value={search}
            onChange={(event) => onViewStateChange({ search: event.target.value })}
          />
          <div className="m-seg">
            {['', ...categories].map((c) => (
              <button
                key={c}
                aria-pressed={c === categoryFilter}
                onClick={() => {
                  setCategoryFilter(c)
                  onViewStateChange({ activeGroup: null })
                }}
              >
                {t(c || '全部')}
              </button>
            ))}
          </div>
        </div>
      ) : (
        <>
          <section className="policy-health-overview" aria-label={t('节点健康概览')}>
            <div>
              <small>{t('当前视图')}</small>
              <strong>{filteredGroups.length}</strong>
              <span>{t('个策略组')}</span>
            </div>
            <div>
              <small>{t('已检测')}</small>
              <strong>{tested}</strong>
              <span>{t('个出口')}</span>
            </div>
            <div>
              <small>{t('当前可达')}</small>
              <strong>{reachable}</strong>
              <span>{t('个出口')}</span>
            </div>
            <div className="health-legend">
              <span>
                <i className="legend-dot excellent" />
                {t('快速')}
              </span>
              <span>
                <i className="legend-dot good" />
                {t('可用')}
              </span>
              <span>
                <i className="legend-dot slow" />
                {t('较慢')}
              </span>
              <span>
                <i className="legend-dot unreachable" />
                {t('不可达')}
              </span>
            </div>
          </section>
          <div className="policy-controls-sticky" ref={controlsRef}>
            <section className="policy-toolbar">
              <label className="policy-search">
                <span className="sr-only">{t('搜索策略组或节点')}</span>
                <input
                  type="search"
                  value={search}
                  placeholder={t('搜索策略组或节点')}
                  onChange={(event) => onViewStateChange({ search: event.target.value })}
                />
              </label>
              <div className="segmented" role="group" aria-label={t('策略组范围')}>
                {(
                  [
                    ['global', '全局策略'],
                    ['device', '设备策略'],
                    ['all', '全部'],
                  ] as const
                ).map(([value, label]) => (
                  <button
                    type="button"
                    key={value}
                    aria-pressed={scope === value}
                    onClick={() => onViewStateChange({ scope: value })}
                  >
                    {t(label)}
                  </button>
                ))}
              </div>
            </section>
            <PolicyGroupNav
              groups={groupNames}
              activeGroup={activeGroup}
              onNavigate={navigateToGroup}
              displayName={(name) => policyDisplayName(name, byName.get(name))}
            />
          </div>
        </>
      )}
      {error && (
        <div className="notice warn" role="alert">
          {t('策略配置暂不可用：{{error}}', { error })}{' '}
          <button type="button" disabled={loading} onClick={() => void refresh()}>
            {t('重试')}
          </button>
        </div>
      )}
      {mobile ? (
        categories.map((label) => {
          const entries = visibleGroups.filter((x) => category(x.group.name) === label)
          if (label === '高级策略' && entries.length)
            return (
              <details
                key={label + Boolean(search || categoryFilter)}
                open={!!(search || categoryFilter)}
                className="smart-advanced"
              >
                <summary>
                  {t(label)} · {entries.length}
                </summary>
                <div className="m-list">{entries.map(groupCard)}</div>
              </details>
            )
          return entries.length ? (
            <section key={label}>
              <h2 className="m-caption">
                {t(label)} · {entries.length}
              </h2>
              <div className="m-list">{entries.map(groupCard)}</div>
            </section>
          ) : null
        })
      ) : (
        <section className="policy-health-list">{filteredGroups.map(groupCard)}</section>
      )}
      {!snapshot && loading && <p role="status">{t('正在准备策略配置…')}</p>}
      {snapshot && !visibleGroups.length && (
        <Empty
          text={t(
            groups.length
              ? '当前筛选没有匹配的策略组或节点'
              : '当前配置还没有策略组；可以导入 mihomo YAML，也可以只在“全局附加配置”中添加节点与策略组。',
          )}
        />
      )}
      <p className="evidence-note">
        <strong>{t('检测范围：')}</strong>
        {t(
          '延迟由网关 Mac 上的 mihomo 访问探测地址得到；它不代表某台下游设备的 DHCP、DNS 或 TUN 路径已经完成端到端验收。',
        )}
      </p>
    </>
  )
}

function LocalMacGlobalPolicy({
  running,
  healthByName,
  testing,
  onTest,
  onChanged,
  onSuggestConnectionRefresh,
}: {
  running: boolean
  healthByName: Map<string, ProxyHealthEntry>
  testing: Set<string>
  onTest: (names: string[]) => Promise<void>
  onChanged: () => Promise<void>
  onSuggestConnectionRefresh?: (suggestion: ConnectionRefreshSuggestion) => void
}) {
  const mobile = useCompactLayout() && import.meta.env.MODE === 'fnos'
  const [routing, setRouting] = useState<LocalRouting | null>(null)
  const [error, setError] = useState('')
  const requestVersion = useRef(0)

  const refresh = useCallback(async () => {
    const version = ++requestVersion.current
    if (!running) {
      setRouting(null)
      setError('')
      return
    }
    try {
      const updated = await api.localRouting()
      if (version === requestVersion.current) {
        setRouting(updated)
        setError('')
      }
    } catch (cause) {
      if (version === requestVersion.current) setError(cause instanceof Error ? cause.message : String(cause))
    }
  }, [running])

  useEffect(() => {
    void refresh()
    return () => {
      requestVersion.current += 1
    }
  }, [refresh])

  const select = async (policy: string) => {
    if (!routing) return
    const updated = await api.setLocalRouting(routing.mode, policy)
    setRouting(updated)
    if (
      updated.mode === 'global' &&
      routing.global_group?.selected !== updated.global_group?.selected &&
      updated.global_group
    ) {
      onSuggestConnectionRefresh?.({
        key: 'gateway_local',
        scope: 'gateway_local',
        subject: t('Mac 本机'),
        selection: policyMemberLabel(
          updated.global_group.selected,
          healthByName.get(updated.global_group.selected_probe_id || updated.global_group.selected),
        ),
      })
    }
    await onChanged()
  }

  if (mobile)
    return (
      <section className="m-list m-local">
        <div className="m-between">
          <span className="m-icon">
            <Server size={18} />
          </span>
          <span className="m-fill">
            <strong>{t('NAS 本机出口')}</strong>
            <small>{t('仅影响本机')}</small>
          </span>
          {running && routing?.global_group ? (
            <OutletSummary
              title={t('本机全局出口')}
              ariaLabel={t('本机全局出口')}
              group={routing.global_group}
              healthByName={healthByName}
              testing={testing}
              onTest={onTest}
              onSelect={select}
            />
          ) : (
            <small>{t(running ? '正在读取…' : '启动网关后可用')}</small>
          )}
        </div>
        {error && (
          <p className="notice warn" role="alert">
            {error}
          </p>
        )}
      </section>
    )
  return (
    <section className="policy-local-mac" aria-labelledby="policy-local-mac-title">
      <div className="policy-local-mac-copy">
        <div className="source-head">
          <div>
            <small>{t('THIS MAC')}</small>
            <h2 id="policy-local-mac-title">{t('本机全局策略组')}</h2>
          </div>
        </div>
        <p>{t('设备页选择“固定出口”时使用；更换策略不会改变下游设备。')}</p>
      </div>
      <div className="policy-local-mac-outlet">
        <div className="policy-local-mac-outlet-row">
          <span className="effect-badge live">{t('仅影响本机')}</span>
          {running && routing?.global_group ? (
            <OutletSummary
              title={t('本机全局出口')}
              ariaLabel={t('本机全局策略组 当前策略 {{selected}}', { selected: routing.global_group.selected })}
              group={routing.global_group}
              healthByName={healthByName}
              testing={testing}
              onTest={onTest}
              onSelect={select}
            />
          ) : (
            <button className="outlet-summary unavailable" type="button" disabled>
              <span className="outlet-summary-copy">
                <small>{t('本机全局出口')}</small>
                <strong>{t(running ? '正在读取…' : '启动网关后可用')}</strong>
              </span>
            </button>
          )}
        </div>
        {error && (
          <div className="notice warn" role="alert">
            {error}
          </div>
        )}
      </div>
    </section>
  )
}

function deviceIDFromPolicyGroup(group: string) {
  const [namespace, deviceID, slot] = group.split('/')
  return namespace === 'device' && deviceID && slot ? deviceID : ''
}
