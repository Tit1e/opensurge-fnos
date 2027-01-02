import { useEffect, useState } from 'react'
import { request } from '../api'
import { PageHeader } from '../components/Common'
import { t } from '../i18n'
import { watchVisibleRefresh } from '../visibility'
import './ai-health.css'

type Status = {
  current: string
  arch: string
  checked: number
  failed: boolean
  newer: boolean
  release: null | { tag_name: string; body: string; published_at: string; file: string; sha256: string }
  tunnel: { state: string; at: number; last: number; failures: number }
}
const tunnelLabels: Record<string, string> = {
  ok: '正常',
  unknown: '证据不足',
  observing: '观察中',
  paused: '已暂停',
  limited: '达到重启限制',
  failed: '恢复失败',
  recovered: '已恢复',
  restarting: '恢复中',
}
const date = (at: number) => new Date(at * 1000).toLocaleString()
export function UpdatesPage() {
  const [data, setData] = useState<Status>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState(false)
  useEffect(() => {
    if (busy) return
    let active = true
    const stop = watchVisibleRefresh(async () => {
      try {
        const value = await request<Status>('/api/v1/updates')
        if (active) {
          setData(value)
          setError(false)
        }
      } catch {
        if (active) setError(true)
      }
    }, 30000)
    return () => {
      active = false
      stop()
    }
  }, [busy])
  async function check() {
    setBusy(true)
    try {
      setData(await request<Status>('/api/v1/updates/check', { method: 'POST' }))
      setError(false)
    } catch {
      setError(true)
    } finally {
      setBusy(false)
    }
  }
  const r = data?.release
  const tunnel = data?.tunnel
  return (
    <>
      <PageHeader
        eyebrow="OpenSurge"
        title="系统更新"
        description="每天检查一次 GitHub 正式版。启用 Bark 网络通知后提醒新版本。"
        action={
          <button className="primary" disabled={busy} onClick={() => void check()}>
            {t(busy ? '检查中…' : '检查更新')}
          </button>
        }
      />
      {error && <p role="alert">{t('暂时无法连接控制服务。')}</p>}
      {data && (
        <section className="section ai-group" style={{ overflowWrap: 'anywhere' }}>
          <header>
            <h2>
              {t('当前版本')} {data.current}
            </h2>
            <span className="pill">Linux · {data.arch}</span>
          </header>
          <p role="status">
            {t(
              data.failed
                ? '检查失败，请稍后重试。'
                : !r
                  ? '等待首次检查'
                  : data.newer
                    ? '发现新版本'
                    : data.current === r.tag_name
                      ? '已是最新正式版'
                      : '当前版本领先公开版',
            )}
          </p>
          {!!data.checked && (
            <small>
              {t('上次检查')} · {date(data.checked)}
            </small>
          )}
          {r && (
            <article>
              <h3>
                {t('GitHub 正式版')} {r.tag_name}
              </h3>
              {r.published_at && <p>{new Date(r.published_at).toLocaleString()}</p>}
              {r.body && <p style={{ whiteSpace: 'pre-wrap' }}>{r.body}</p>}
              <a
                href={`https://github.com/Tit1e/opensurge-fnos/releases/tag/${r.tag_name}`}
                target="_blank"
                rel="noreferrer"
              >
                {t('查看更新日志')} ↗
              </a>
              {data.newer && !data.failed && (
                <>
                  <p>{r.file}</p>
                  <p>SHA256 · {r.sha256}</p>
                  <a download={r.file} href={`/api/v1/updates/download?tag=${r.tag_name}`}>
                    {t('校验并下载安装包')}
                  </a>
                  <p>{t('安装会短暂中断网络。请先完整备份并准备同版镜像，再到飞牛应用中心手动安装。')}</p>
                  {data.arch === 'amd64' && (
                    <details>
                      <summary>{t('已部署升级工具的管理员')}</summary>
                      <p>{t('在 NAS 终端执行并确认，将启动双盘备份和升级监护。')}</p>
                      <code>sudo /usr/bin/python3 -IB /usr/local/sbin/opensurge-online-upgrade {r.tag_name}</code>
                    </details>
                  )}
                </>
              )}
            </article>
          )}
        </section>
      )}
      {tunnel && (
        <section className="section ai-group">
          <header>
            <h2>Cloudflare Tunnel · {t('自动恢复')}</h2>
            <span
              className={`os-pill ${
                !tunnel.at
                  ? 'muted'
                  : Date.now() / 1000 - tunnel.at > 180
                    ? 'wait'
                    : tunnel.state === 'ok' || tunnel.state === 'recovered'
                      ? 'ok'
                      : tunnel.state === 'failed' || tunnel.state === 'limited'
                        ? 'bad'
                        : 'wait'
              }`}
            >
              {t(
                !tunnel.at
                  ? '未配置'
                  : Date.now() / 1000 - tunnel.at > 180
                    ? '状态已过期'
                    : (tunnelLabels[tunnel.state] ?? '证据不足'),
              )}
            </span>
          </header>
          <p>{t('仅检查订阅隧道。连续三次本地就绪检查失败后尝试重启，每小时最多两次。手动停止后不会拉起。')}</p>
          {!!tunnel.at && (
            <p>
              {t('上次检查')} · {date(tunnel.at)} · {t('连续失败')} {tunnel.failures}
            </p>
          )}
          {!!tunnel.last && (
            <p>
              {t('上次自动重启')} · {date(tunnel.last)}
            </p>
          )}
        </section>
      )}
    </>
  )
}
