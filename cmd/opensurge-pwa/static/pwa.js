;(() => {
  const offline = document.querySelector('main#offline')
  const selector = 'script[type="module"][src^="/assets/"]'
  const current = document.querySelector(selector)?.getAttribute('src')
  const banner = document.createElement('button')
  banner.style.cssText =
    'position:fixed;z-index:2147483647;bottom:calc(16px + env(safe-area-inset-bottom));left:50%;transform:translateX(-50%);width:max-content;max-width:90%;padding:12px 18px;border:0;border-radius:14px;background:#14543e;color:white;font:15px/1.5 system-ui;box-shadow:0 4px 18px #0003'
  let disconnected = false,
    checking = false,
    updated = false,
    failed = false
  function show() {
    if (offline) return
    banner.textContent = disconnected
      ? '连接中断，点按重试'
      : updated
        ? '发现新版本，保存修改后点按刷新'
        : failed
          ? '离线功能不可用，点按关闭'
          : ''
    if (banner.textContent) document.body.append(banner)
    else banner.remove()
  }
  async function check() {
    if (checking || document.hidden) return
    checking = true
    const controller = new AbortController()
    const timer = setTimeout(() => controller.abort(), 8000)
    try {
      const response = await fetch('/', {
        cache: 'no-store',
        credentials: 'omit',
        redirect: 'error',
        signal: controller.signal,
      })
      if (!response.ok) throw Error()
      const html = new DOMParser().parseFromString(await response.text(), 'text/html')
      const next = html.querySelector(selector)?.getAttribute('src')
      if (!next) throw Error()
      if (offline) {
        location.replace(location.pathname === '/offline.html' ? '/' : location.pathname)
        return
      }
      disconnected = false
      updated = Boolean(current && next !== current)
    } catch {
      disconnected = true
    } finally {
      clearTimeout(timer)
      checking = false
      show()
    }
  }
  banner.onclick = () => {
    if (disconnected) return check()
    if (updated) return location.reload()
    failed = false
    show()
  }
  if (offline) offline.querySelector('button').onclick = check
  else if (window.isSecureContext && 'serviceWorker' in navigator) {
    navigator.serviceWorker.register('/sw.js', { scope: '/', updateViaCache: 'none' }).catch(() => {
      failed = true
      show()
    })
  } else {
    failed = true
    show()
  }
  window.addEventListener('offline', () => {
    disconnected = true
    show()
  })
  window.addEventListener('online', check)
  document.addEventListener('visibilitychange', check)
  let ticks = 0
  setInterval(() => {
    if (offline || disconnected || ++ticks % 6 === 0) check()
  }, 5000)
})()
