import { useCompactLayout } from '../hooks/useCompactLayout'
import { Sheet } from '../components/FnosShell'
import { SlidersHorizontal, Timer, ListChecks, ShieldCheck, ChevronRight, Check } from 'lucide-react'
import * as Switch from '@radix-ui/react-switch'
import { useEffect, useRef, useState } from 'react'
import { api, request, RequestError } from '../api'
import { PageHeader } from '../components/Common'
import { t } from '../i18n'
import { watchVisibleRefresh } from '../visibility'
import './adblock.css'

type Entry = { domain: string; allow: boolean; suffix: boolean; note: string; until: number; disabled: boolean }
type Settings = {
  enabled: boolean
  pause: number
  sources: string[]
  feed: string
  entries: Entry[]
  devices: Record<string, string>
}
type Hit = { day: string; at: number; domain: string; ip: string; source: string }
type Status = {
  revision: string
  settings: Settings
  active: boolean
  now: number
  dates: string[]
  history: { days: Record<string, number> | null; recent: Hit[] | null }
  sources: Record<string, { count: number; updated: number; failed: boolean; attempt: number }>
}
const names: Record<string, string> = {
  'global-adblock': 'MetaCubeX',
  'anti-ad': 'anti-AD',
  adrules: 'AdRules',
  'custom-feed': '自定义规则源',
  custom: '黑名单',
}
const presets = [['global-adblock'], ['global-adblock', 'anti-ad'], ['global-adblock', 'anti-ad', 'adrules']]
const levels = ['基础', '均衡', '强力', '自定义']
const sections = ['拦截记录', '黑白名单', '设备例外', '规则源']
const when = (at: number) => new Date(at * 1000).toLocaleString()
const now = () => Math.floor(Date.now() / 1000)
const endpoint = '/api/v1/adblock'
function rank(rows: Hit[], field: 'domain' | 'ip') {
  const counts = new Map<string, number>()
  for (const r of rows) if (r[field]) counts.set(r[field], (counts.get(r[field]) ?? 0) + 1)
  return Array.from(counts)
    .sort((a, b) => b[1] - a[1])
    .slice(0, 5)
}
function Trend({ data }: { data: Status }) {
  const [day, setDay] = useState('')
  const points = data.dates.map((date) => ({ date, n: data.history.days?.[date] ?? 0 }))
  const chosen = points.find((p) => p.date === day) ?? points[6]
  const max = Math.max(1, ...points.map((p) => p.n))
  return (
    <section className="section ad-summary">
      <div>
        <small>{chosen === points[6] ? t('今日拦截') : chosen.date}</small>
        <strong>{chosen.n.toLocaleString()}</strong>
        <p>
          {t('昨日')} · {points[5].n.toLocaleString()}
        </p>
        <p>
          {t('近七天')} · {points.reduce((n, p) => n + p.n, 0).toLocaleString()}
        </p>
      </div>
      <div className="ad-trend" role="group" aria-label={t('近七天拦截次数')}>
        {points.map(({ date, n }) => (
          <div
            key={date}
            role="button"
            aria-pressed={chosen.date === date}
            onClick={() => setDay(date)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault()
                setDay(date)
              }
            }}
            tabIndex={0}
            title={`${date} · ${n}`}
            aria-label={`${date} · ${n}`}
          >
            <b>{n}</b>
            <span>
              <i style={{ height: `${(n * 100) / max}%` }} />
            </span>
            <small>{date.slice(5)}</small>
          </div>
        ))}
      </div>
    </section>
  )
}
export function AdblockPage({device=''}:{device?:string}={}) {
  const mobile = useCompactLayout() && import.meta.env.MODE === 'fnos'
  const [panel, setPanel] = useState('')
  const [hit, setHit] = useState<Hit>()
  const [full, setFull] = useState(false)
  const [data, setData] = useState<Status>()
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState('')
  const [offline, setOffline] = useState(false)
  const [section, setSection] = useState(device?2:0)
  const [query, setQuery] = useState('')
  const [source, setSource] = useState('')
  const [date, setDate] = useState('')
  const [limit, setLimit] = useState(40)
  const [hosts, setHosts] = useState('')
  const [allow, setAllow] = useState(true)
  const [suffix, setSuffix] = useState(false)
  const [note, setNote] = useState('')
  const [edit, setEdit] = useState<Entry>()
  const [feed, setFeed] = useState<string>()
  const [ip, setIP] = useState('')
  const [devices, setDevices] = useState<Record<string, string>>({})
  const seq = useRef(0)
  const editingRev = useRef('')
  const [pause, setPause] = useState(15)
  async function load() {
    const token = ++seq.current
    try {
      const next = await request<Status>(endpoint)
      if (seq.current === token) {
        setData(next)
        setOffline(false)
      }
    } catch {
      if (seq.current === token) setOffline(true)
    }
  }
  useEffect(() => {
    if (busy) return
    const stop = watchVisibleRefresh(load, 5000)
    return () => {
      seq.current++
      stop()
    }
  }, [busy])
  useEffect(() => {
    if (section !== 2 && section !== 0) return
    let active = true
    void api
      .devices()
      .then((d) => {
        if (!active) return
        const map: Record<string, string> = {}
        for (const x of d.observed_devices ?? []) if (!x.mac_conflict) map[x.ip] = x.ip
        for (const x of d.devices ?? []) if (x.ipv4) map[x.ipv4] = x.id
        setDevices(map)
      })
      .catch(() => {})
    return () => {
      active = false
    }
  }, [section])
  const a = data?.settings
  async function save(change: Partial<Settings>, revision = data?.revision) {
    if (!a || busy) return false
    seq.current++
    setBusy(true)
    setNotice('')
    try {
      const result = await request<Pick<Status, 'settings' | 'revision'>>(endpoint, {
        method: 'PUT',
        headers: { 'If-Match': `"${revision}"` },
        body: JSON.stringify({ ...a, ...change }),
      })
      setData((x) => x && { ...x, ...result })
      setNotice('已保存，内核将在数秒内应用。')
      return true
    } catch (e) {
      setNotice(
        e instanceof RequestError && e.status === 409
          ? '设置已变化，请刷新后重新编辑。'
          : '保存失败，请检查域名、重复项、地址或规则源。',
      )
      return false
    } finally {
      setBusy(false)
    }
  }
  async function refresh(id: string) {
    setBusy(true)
    setNotice('')
    try {
      await request(endpoint + '/refresh', { method: 'POST', body: JSON.stringify({ source: id }) })
      setNotice('规则已更新')
    } catch {
      setNotice('更新失败或操作过快，请稍后重试。')
    } finally {
      setBusy(false)
    }
  }
  function clear() {
    setHosts('')
    setNote('')
    setEdit(undefined)
    editingRev.current = ''
  }
  async function submit() {
    if (!a) return
    const domains = [
      ...new Set(
        hosts
          .split(/[\s,，]+/)
          .filter(Boolean)
          .map((x) => x.toLowerCase().replace(/\.$/, '')),
      ),
    ]
    if (!domains.length) return
    const entries = a.entries.filter(
      (x) => !edit || x.domain !== edit.domain || x.suffix !== edit.suffix || x.allow !== edit.allow,
    )
    for (const domain of domains)
      entries.push({ domain, suffix, allow, note, disabled: edit?.disabled ?? false, until: 0 })
    if (await save({ entries }, editingRev.current || data?.revision)) clear()
  }
  async function release(domain: string, minutes: number) {
    if (!a) return
    const previous = a.entries.find((e) => e.allow && !e.suffix && e.domain === domain)
    if (previous && !previous.disabled && !previous.until && minutes) {
      setNotice('此域名已永久放行。')
      return
    }
    const entries = a.entries.filter((e) => e !== previous)
    entries.push({
      domain,
      allow: true,
      suffix: false,
      disabled: false,
      note: previous?.note ?? '',
      until: minutes ? (data?.now ?? now()) + minutes * 60 : 0,
    })
    await save({ entries })
  }
  const header = (
    <PageHeader eyebrow="OpenSurge" title="广告过滤" description="域名级过滤。放行后继续按原有规则分流。" />
  )
  if (!data || !a)
    return (
      <>
        {header}
        <p role="status">{t(offline ? '暂时无法连接控制服务。' : '加载中…')}</p>
      </>
    )
  const paused = a.pause > data.now
  const history = (data.history.recent ?? []).slice().reverse()
  const rows = history.filter(
    (r) =>
      (!source || r.source === source) &&
      (!date || r.day === date) &&
      [r.domain, r.ip, devices[r.ip]].some((x) => x?.toLowerCase().includes(query.toLowerCase())),
  )
  const level = presets.findIndex((p) => p.length === a.sources.length && p.every((id) => a.sources.includes(id)))
  const addresses = [...new Set([device,...Object.keys(devices), ...Object.keys(a.devices)])].filter(Boolean)
  function setDevice(address: string, mode: string) {
    const next = { ...a!.devices }
    if (mode) next[address] = mode
    else delete next[address]
    void save({ devices: next })
  }
  return (
    <>
      {mobile ? (
        <div className="m-heading">
          <div>
            <h1>{t('广告防护')}</h1>
            <small>
              {t(paused ? '已暂停' : a.enabled ? '已开启' : '已关闭')} · {t(levels[level < 0 ? 3 : level])}
            </small>
          </div>
          <Switch.Root
            className="os-switch"
            aria-label={t('全局广告过滤')}
            checked={a.enabled}
            disabled={busy}
            onCheckedChange={(enabled) => void save({ enabled })}
          >
            <Switch.Thumb />
          </Switch.Root>
        </div>
      ) : (
        header
      )}
      <div className="ad-center">
        {(!data.active || offline) && (
          <div className="notice warn" role="alert">
            {t(offline ? '暂时无法连接控制服务。' : '未检测到可用的广告规则入口，请检查网关和内核。')}
          </div>
        )}
        {mobile ? (
          <>
            <Trend data={data} />
            <section className="m-list">
              <button className="m-row" onClick={() => setPanel('过滤模式')}>
                <span className="m-icon">
                  <SlidersHorizontal size={18} />
                </span>
                <strong>{t('过滤模式')}</strong>
                <small>{t(levels[level < 0 ? 3 : level])}</small>
                <ChevronRight size={16} />
              </button>
              <button
                className="m-row"
                disabled={busy || (!a.enabled && !paused)}
                onClick={() => (paused ? void save({ pause: 0 }) : setPanel('临时暂停'))}
              >
                <span className="m-icon tone-notifications">
                  <Timer size={18} />
                </span>
                <strong>{t(paused ? '立即恢复' : '临时暂停')}</strong>
                <small>{paused ? when(a.pause) : `${pause} ${t('分钟')}`}</small>
                <ChevronRight size={16} />
              </button>
              <button className="m-row" onClick={() => setSection(1)}>
                <span className="m-icon tone-checkup">
                  <ListChecks size={18} />
                </span>
                <strong>{t('黑白名单')}</strong>
                <small>{a.entries.length}</small>
                <ChevronRight size={16} />
              </button>
            </section>
            {panel && (
              <Sheet title={t(panel)} close={() => setPanel('')}>
                <div className="m-list">
                  {panel === '过滤模式'
                    ? levels.map((l, i) => (
                        <button
                          key={l}
                          className="m-row"
                          disabled={busy}
                          onClick={() => {
                            setPanel('')
                            if (i === 3) setSection(3)
                            else void save({ sources: presets[i] })
                          }}
                        >
                          <span className="m-fill">
                            <strong>{t(l)}</strong>
                            <small>
                              {
                                [
                                  'MetaCubeX',
                                  'MetaCubeX + anti-AD',
                                  'MetaCubeX + anti-AD + AdRules',
                                  t('自定义规则源'),
                                ][i]
                              }
                            </small>
                          </span>
                          {(level < 0 ? 3 : level) === i && <Check size={18} />}
                        </button>
                      ))
                    : [5, 15, 30, 60].map((n) => (
                        <button
                          key={n}
                          className="m-row"
                          disabled={busy}
                          onClick={() => {
                            setPause(n)
                            setPanel('')
                            void save({ pause: data.now + n * 60 })
                          }}
                        >
                          {n} {t('分钟')}
                        </button>
                      ))}
                </div>
                {panel === '过滤模式' && <p>{t('强力模式可能增加误拦截。首次启用的新规则源需等待下载。')}</p>}
              </Sheet>
            )}
          </>
        ) : (
          <>
            {' '}
            <section className="section ad-controls">
              <div className="ad-flex">
                <label>
                  <input
                    type="checkbox"
                    checked={a.enabled}
                    disabled={busy}
                    onChange={() => void save({ enabled: !a.enabled })}
                  />
                  {t('全局广告过滤')}
                </label>
                <span className="pill">{t(paused ? '已暂停' : a.enabled ? '已开启' : '已关闭')}</span>
                <span className="ad-space" />
                {paused ? (
                  <>
                    <small>
                      {t('自动恢复')} · {when(a.pause)}
                    </small>
                    <button disabled={busy} onClick={() => void save({ pause: 0 })}>
                      {t('立即恢复')}
                    </button>
                  </>
                ) : (
                  <>
                    <select aria-label={t('暂停时长')} value={pause} onChange={(e) => setPause(+e.target.value)}>
                      {[5, 15, 30, 60].map((n) => (
                        <option value={n} key={n}>
                          {n} {t('分钟')}
                        </option>
                      ))}
                    </select>
                    <button disabled={busy} onClick={() => void save({ pause: data.now + pause * 60 })}>
                      {t('临时暂停')}
                    </button>
                  </>
                )}
              </div>
              <div className="ad-flex ad-levels">
                {levels.map((x, i) => (
                  <button
                    key={x}
                    disabled={busy}
                    aria-pressed={(level < 0 ? 3 : level) === i}
                    onClick={() => (i === 3 ? setSection(3) : void save({ sources: presets[i] }))}
                  >
                    {t(x)}
                  </button>
                ))}
                <small>
                  {level < 0
                    ? t('自定义规则源')
                    : ['MetaCubeX', 'MetaCubeX + anti-AD', 'MetaCubeX + anti-AD + AdRules'][level]}
                </small>
              </div>
              <small>{t('强力模式可能增加误拦截。首次启用的新规则源需等待下载。')}</small>
            </section>
            <Trend data={data} />
          </>
        )}
        {(!mobile || section !== 0 || full) && (
          <>
            {' '}
            <div className="ad-flex ad-tabs">
              {sections.map((x, i) => (
                <button
                  key={x}
                  aria-pressed={section === i}
                  onClick={() => {
                    setSection(i)
                    setNotice('')
                  }}
                >
                  {t(x)}
                  {i === 1 && ` · ${a.entries.length}`}
                </button>
              ))}
            </div>
          </>
        )}
        {mobile && section === 0 && !full && (
          <div className="m-between">
            <h2>{t('最近拦截')}</h2>
            <button className="m-link" onClick={() => setFull(true)}>
              {t('全部记录')} <ChevronRight size={15} />
            </button>
          </div>
        )}
        {mobile && section === 0 && !full && (
          <div className="m-list">
            {history.slice(0, 5).map((x, i) => (
              <button key={i} className="m-row" onClick={() => setHit(x)}>
                <span className="m-icon">
                  <ShieldCheck size={18} />
                </span>
                <span className="m-fill">
                  <strong>{x.domain}</strong>
                  <small>
                    {devices[x.ip] || x.ip} · {when(x.at)}
                  </small>
                </span>
                <ChevronRight size={16} />
              </button>
            ))}
            {!history.length && <p>{t('暂无匹配的拦截记录')}</p>}
          </div>
        )}
        {mobile && hit && (
          <Sheet title={t('拦截记录')} close={() => setHit(undefined)}>
            <div className="m-list m-prefs">
              <strong>{hit.domain}</strong>
              <p>
                {hit.ip} · {t(names[hit.source] ?? hit.source)}
              </p>
              <p>{t('域名级过滤。放行后继续按原有规则分流。')}</p>
              <button
                className="m-action"
                disabled={busy}
                onClick={() => {
                  void release(hit.domain, 15)
                  setHit(undefined)
                }}
              >
                {t('放行 15 分钟')}
              </button>{' '}
              <button
                className="m-action"
                disabled={busy}
                onClick={() => {
                  void release(hit.domain, 0)
                  setHit(undefined)
                }}
              >
                {t('加入白名单')}
              </button>
            </div>
          </Sheet>
        )}
        {mobile && section === 0 && !full && (
          <div className="m-seg">
            {[2, 3].map((i) => (
              <button key={i} onClick={() => setSection(i)}>
                {t(sections[i])}
              </button>
            ))}
          </div>
        )}
        {mobile && (full || section !== 0) && (
          <button
            className="m-link"
            onClick={() => {
              setSection(0)
              setFull(false)
            }}
          >
            {t('返回防护概览')}
          </button>
        )}
        {notice && (
          <div role="status" className="notice">
            {t(notice)}
          </div>
        )}
        <fieldset hidden={mobile && section === 0 && !full} className="section ad-panel" disabled={busy}>
          {section === 0 && (
            <>
              <div className="ad-flex">
                <input
                  type="search"
                  value={query}
                  placeholder={t('搜索域名、设备或 IP')}
                  aria-label={t('搜索域名、设备或 IP')}
                  onChange={(e) => setQuery(e.target.value)}
                />
                <select aria-label={t('规则来源')} value={source} onChange={(e) => setSource(e.target.value)}>
                  <option value="">{t('全部来源')}</option>
                  {Object.keys(names).map((k) => (
                    <option key={k} value={k}>
                      {t(names[k])}
                    </option>
                  ))}
                </select>
                <select aria-label={t('日期')} value={date} onChange={(e) => setDate(e.target.value)}>
                  <option value="">{t('全部日期')}</option>
                  {data.dates.map((d) => (
                    <option key={d}>{d}</option>
                  ))}
                </select>
              </div>
              <p>
                {t('仅保存最近七天内最多 1000 条拦截。统计从启用新版内核开始。')} · {rows.length}
              </p>
              {!!rows.length && (
                <details>
                  <summary>{t('当前结果排行')}</summary>
                  <div className="ad-ranks">
                    {(['domain', 'ip'] as const).map((k) => (
                      <ol key={k}>
                        {rank(rows, k).map(([v, n]) => (
                          <li key={v}>
                            {k === 'ip' ? devices[v] || v : v} · {n}
                          </li>
                        ))}
                      </ol>
                    ))}
                  </div>
                </details>
              )}
              {rows.slice(0, limit).map((x, i) => (
                <article key={`${x.at}_${i}`}>
                  <div>
                    <b>{x.domain}</b>
                    <small>
                      {when(x.at)} · {devices[x.ip] && devices[x.ip] !== x.ip ? devices[x.ip] + ' · ' : ''}
                      {x.ip || '—'} · {t(names[x.source] ?? x.source)}
                    </small>
                  </div>
                  <div className="ad-flex">
                    <button onClick={() => void release(x.domain, 15)}>{t('放行 15 分钟')}</button>
                    <button onClick={() => void release(x.domain, 0)}>{t('加入白名单')}</button>
                  </div>
                </article>
              ))}
              {!rows.length && <p>{t('暂无匹配的拦截记录')}</p>}
              {rows.length > limit && <button onClick={() => setLimit(limit + 40)}>{t('显示更多')}</button>}
            </>
          )}
          {section === 1 && (
            <>
              <p>{t('白名单优先于黑名单。支持批量输入，每行一个域名。')}</p>
              <div className="ad-flex">
                <select
                  aria-label={t('名单类型')}
                  value={allow ? 'allow' : 'deny'}
                  onChange={(e) => setAllow(e.target.value === 'allow')}
                >
                  <option value="allow">{t('白名单')}</option>
                  <option value="deny">{t('黑名单')}</option>
                </select>
                <label>
                  <input type="checkbox" checked={suffix} onChange={(e) => setSuffix(e.target.checked)} />
                  {t('包含子域名')}
                </label>
                <input
                  placeholder={t('备注')}
                  aria-label={t('备注')}
                  value={note}
                  maxLength={64}
                  onChange={(e) => setNote(e.target.value)}
                />
              </div>
              <textarea
                rows={3}
                aria-label={t('域名列表')}
                placeholder="example.org"
                value={hosts}
                onChange={(e) => setHosts(e.target.value)}
              />
              <div className="ad-flex">
                <button disabled={!hosts.trim()} onClick={() => void submit()}>
                  {t(edit ? '保存为永久规则' : '添加规则')}
                </button>
                {edit && <button onClick={clear}>{t('取消')}</button>}
              </div>
              {a.entries.map((e, i) => (
                <article key={i}>
                  <div>
                    <b>
                      {e.suffix ? '+.' : ''}
                      {e.domain}
                    </b>
                    <small>
                      {t(e.allow ? '白名单' : '黑名单')} · {e.note}{' '}
                      {e.until > 0 && (e.until <= data.now ? t('已过期') : when(e.until))}
                    </small>
                  </div>
                  <div className="ad-flex">
                    <button
                      onClick={() =>
                        void save({
                          entries: a.entries.map((y) => (y === e ? { ...e, disabled: !e.disabled } : y)),
                        })
                      }
                    >
                      {t(e.disabled ? '启用' : '停用')}
                    </button>
                    <button
                      onClick={() => {
                        editingRev.current = data.revision
                        setEdit(e)
                        setAllow(e.allow)
                        setSuffix(e.suffix)
                        setHosts(e.domain)
                        setNote(e.note)
                      }}
                    >
                      {t('编辑')}
                    </button>
                    <button
                      onClick={() => {
                        if (window.confirm(t('删除这条规则？')))
                          void save({ entries: a.entries.filter((y) => y !== e) })
                      }}
                    >
                      {t('删除')}
                    </button>
                  </div>
                </article>
              ))}
            </>
          )}
          {section === 2 && (
            <>
              <p>{t('按局域网 IPv4 地址设置，请在主路由保留地址。临时暂停对所有设备生效。')}</p>
              <div className="ad-flex">
                <input
                  placeholder="192.168.1.20"
                  aria-label="IPv4"
                  value={ip}
                  onChange={(e) => setIP(e.target.value)}
                />
                <button disabled={!ip.trim()} onClick={() => setDevice(ip.trim(), 'off')}>
                  {t('添加免过滤地址')}
                </button>
              </div>
              {addresses.map((x) => (
                <article key={x}>
                  <div>
                    <b>{devices[x] || x}</b>
                    <small>{x}</small>
                  </div>
                  <select aria-label={x} value={a.devices[x] || ''} onChange={(e) => setDevice(x, e.target.value)}>
                    <option value="">{t('跟随全局')}</option>
                    <option value="on">{t('强制开启')}</option>
                    <option value="off">{t('单独关闭')}</option>
                  </select>
                </article>
              ))}
            </>
          )}
          {section === 3 && (
            <>
              <p>{t('规则每天自动更新。关闭规则源只停止匹配，不删除已有缓存。')}</p>
              {Object.entries(data.sources).map(([id, s]) => {
                const selected = a.sources.includes(id)
                return (
                  <article key={id}>
                    <div>
                      <label>
                        <input
                          type="checkbox"
                          checked={selected}
                          disabled={id === 'custom-feed' && !a.feed}
                          onChange={() =>
                            void save({
                              sources: selected ? a.sources.filter((x) => x !== id) : [...a.sources, id],
                            })
                          }
                        />
                        {t(names[id])}
                      </label>
                      <small>
                        {s.count} {t('条规则')} ·{' '}
                        {s.failed ? t('更新失败') : s.updated ? when(s.updated) : t('暂无更新记录')}
                      </small>
                      {selected && !!s.updated && (
                        <small>
                          {t('下次更新预计')} · {when(s.failed ? s.attempt + 3600 : s.updated + 86400)}
                        </small>
                      )}
                    </div>
                    <button disabled={!selected} onClick={() => void refresh(id)}>
                      {t('立即更新')}
                    </button>
                  </article>
                )
              })}
              <p>{t('自定义源仅支持公开 GitHub 纯域名文本。填写仓库路径，不要填写密钥。')}</p>
              <div className="ad-flex">
                <input
                  aria-label={t('规则源路径')}
                  placeholder="owner/repo/main/domains.txt"
                  value={feed ?? a.feed}
                  onChange={(e) => setFeed(e.target.value)}
                />
                <button
                  onClick={() =>
                    void save({
                      feed: feed?.trim() ?? a.feed,
                      ...(!feed?.trim() && feed !== undefined
                        ? { sources: a.sources.filter((x) => x !== 'custom-feed') }
                        : {}),
                    })
                  }
                >
                  {t('保存路径')}
                </button>
              </div>
            </>
          )}
        </fieldset>
      </div>
    </>
  )
}
