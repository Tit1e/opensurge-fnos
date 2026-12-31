import { useState } from 'react'
import { ChevronRight, MonitorSmartphone, Search } from 'lucide-react'
import { useDeviceTraffic } from '../hooks/useDeviceTraffic'
import { t } from '../i18n'
import { formatRate } from '../trafficFormat'
import type { DeviceTrafficRow } from '../types'

type Item = { id: string; name: string; ip: string; mac: string; detail: string; attention: boolean }
export function MobileDevices({
  items,
  select,
  register,
}: {
  items: Item[]
  select: (id: string) => void
  register: (d: DeviceTrafficRow) => void
}) {
  const [filter, setFilter] = useState('全部'),
    [search, setSearch] = useState('')
  const { traffic, error } = useDeviceTraffic()
  const live = traffic && !traffic.connection_error && !error ? traffic.devices : []
  const byId = new Map(live.filter((r) => r.device_id).map((r) => [r.device_id, r]))
  const rows: Array<Item & { sample?: DeviceTrafficRow }> = items.map((item) => ({
    ...item,
    sample: byId.get(item.id),
  }))
  for (const r of live)
    if (
      !r.device_id &&
      r.ip &&
      !items.some((d) => d.ip === r.ip || (d.mac && d.mac.toLowerCase() === r.mac?.toLowerCase()))
    )
      rows.push({
        id: '',
        ip: r.ip,
        name: r.name || r.hostname || r.ip,
        mac: r.mac,
        detail: t('未登记'),
        attention: false,
        sample: r,
      })
  const matches = rows.filter((r) =>
    [r.name, r.ip, r.mac, r.id].some((x) => x?.toLowerCase().includes(search.trim().toLowerCase())),
  )
  const filters = [
    ['全部', matches],
    ['在线', matches.filter((r) => r.sample?.online)],
    ['离线', matches.filter((r) => r.sample?.online === false)],
    ['需关注', matches.filter((r) => r.attention)],
  ] as const
  const visible = filters
    .find(([label]) => label === filter)![1]
    .slice()
    .sort((a, b) => (b.sample?.download_rate ?? -1) - (a.sample?.download_rate ?? -1))
  return (
    <>
      <label className="m-searchbox">
        <Search size={17} />
        <input
          type="search"
          aria-label={t('搜索设备、IP 或 MAC')}
          value={search}
          placeholder={t('搜索设备、IP 或 MAC')}
          onChange={(e) => setSearch(e.target.value)}
        />
      </label>
      <div className="m-seg">
        {filters.map(([label, rows]) => (
          <button key={label} aria-pressed={label === filter} onClick={() => setFilter(label)}>
            {t(label)} {rows.length}
          </button>
        ))}
      </div>
      <h2 className="m-caption">
        {t('按下载速率排序')} · {t('{{count}} 台设备', { count: visible.length })}
      </h2>
      <div className="m-list">
        {visible.map((r) => (
          <button
            key={r.id ? 'id:' + r.id : 'ip:' + r.ip}
            className="m-row"
            onClick={() => (r.id ? select(r.id) : register(r.sample!))}
          >
            <span className="m-icon">
              <MonitorSmartphone size={18} />
            </span>
            <span className="m-fill">
              <strong>{r.name}</strong>
              <small>
                {r.ip} · {r.detail}
              </small>
            </span>
            <small className={r.sample?.online ? 'm-delay' : ''}>
              {!r.sample
                ? '—'
                : r.sample.online
                  ? r.sample.download_rate
                    ? formatRate(r.sample.download_rate)
                    : t('在线')
                  : t('离线')}
            </small>
            <ChevronRight size={15} />
          </button>
        ))}
        {!visible.length && <p className="empty">{t('没有符合条件的设备')}</p>}
      </div>
    </>
  )
}
