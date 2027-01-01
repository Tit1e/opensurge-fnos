const cacheName = 'opensurge-public-v2'
const files = [
  '/offline.html',
  '/pwa.js',
  '/icon-180.png',
  '/icon-192.png',
  '/icon-512.png',
  '/manifest.webmanifest',
]
self.addEventListener('install', (event) =>
  event.waitUntil(
    (async () => {
      const cache = await caches.open(cacheName)
      await cache.addAll(files.map((path) => new Request(path, { credentials: 'omit', cache: 'reload' })))
      await self.skipWaiting()
    })(),
  ),
)
self.addEventListener('activate', (event) =>
  event.waitUntil(
    (async () => {
      for (const name of await caches.keys())
        if (name.startsWith('opensurge-public-') && name !== cacheName) await caches.delete(name)
      await self.clients.claim()
    })(),
  ),
)
self.addEventListener('fetch', (event) => {
  const r = event.request,
    url = new URL(r.url)
  if (r.method !== 'GET' || url.origin !== self.location.origin || url.search || r.headers.has('Authorization'))
    return
  if (files.includes(url.pathname)) {
    event.respondWith(caches.match(r).then((hit) => hit || fetch(r, { credentials: 'omit' })))
  } else if (
    r.mode === 'navigate' &&
    /^\/(dashboard|smart|usage|settings|network|devices|policies|connections|sources|ai-health|connectivity|diagnostics|backups|adblock|notifications|updates|checkup)?$/.test(
      url.pathname,
    )
  ) {
    event.respondWith(
      fetch(r)
        .then((res) => (res.status >= 502 ? caches.match('/offline.html') : res))
        .catch(() => caches.match('/offline.html')),
    )
  } else if (/^\/assets\/[\w.-]+-[\w-]{8}\.(js|css)$/.test(url.pathname)) {
    event.respondWith(
      (async () => {
        const cache = await caches.open(cacheName).catch(() => null)
        if (!cache) return fetch(r, { credentials: 'omit' })
        const hit = await cache.match(url.href)
        if (hit) return hit
        const res = await fetch(r, { credentials: 'omit' })
        if (
          res.status === 200 &&
          !res.redirected &&
          /^(text\/css|text\/javascript|application\/javascript)\b/i.test(res.headers.get('Content-Type') || '')
        ) {
          try {
            await cache.put(url.href, res.clone())
            const assets = (await cache.keys()).filter((k) => new URL(k.url).pathname.startsWith('/assets/'))
            if (assets.length > 24) await cache.delete(assets[0])
          } catch {
            /* 缓存空间不足不影响联网访问 */
          }
        }
        return res
      })(),
    )
  }
})
