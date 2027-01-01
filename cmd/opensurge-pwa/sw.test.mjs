import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import vm from 'node:vm'

test('仅缓存无凭据的公开文件，离线导航不返回控制台数据', async () => {
  const handlers = {}
  const saved = []
  const origin = 'https://nas.example.ts.net:8443'
  let mime = 'text/javascript'
  const cache = {
    match: async () => undefined,
    keys: async () => [],
    put: async (url) => saved.push(url),
    addAll: async (files) => {
      for (const file of files) {
        assert.equal(file.credentials, 'omit')
        assert.match(file.url, /^\/(offline\.html|pwa\.js|manifest\.webmanifest|icon-(180|192|512)\.png)$/)
        readFileSync(new URL('./static' + file.url, import.meta.url))
      }
      assert.equal(files.length, 6)
    },
  }
  vm.runInNewContext(readFileSync(new URL('./static/sw.js', import.meta.url), 'utf8'), {
    self: { location: { origin }, addEventListener: (key, fn) => (handlers[key] = fn), skipWaiting() {} },
    URL,
    Request: class {
      constructor(url, opts) {
        this.url = url
        Object.assign(this, opts)
      }
    },
    caches: { open: async () => cache, match: async (path) => path },
    fetch: async (req, opts) => {
      if (req.mode === 'navigate') throw Error()
      assert.equal(opts.credentials, 'omit')
      return new Response('asset', { headers: { 'Content-Type': mime } })
    },
  })
  let pending
  handlers.install({ waitUntil: (promise) => (pending = promise) })
  await pending
  function visit(path, opts = {}) {
    let result
    handlers.fetch({
      request: {
        url: new URL(path, origin).href,
        method: 'GET',
        headers: new Headers(),
        mode: 'navigate',
        ...opts,
      },
      respondWith: (promise) => (result = promise),
    })
    return result
  }
  for (const path of [
    '/api/v1/auth/session',
    '/api/v1/overview',
    '/enter',
    '/bootstrap',
    '/?token=x',
    '/assets/index-12345678.js?q=1',
    'https://example.org/pwa.js',
  ])
    assert.equal(visit(path), undefined)
  assert.equal(visit('/', { method: 'POST' }), undefined)
  assert.equal(visit('/pwa.js', { headers: new Headers({ authorization: 'test' }) }), undefined)
  assert.equal(await visit('/smart'), '/offline.html')
  assert.equal(await visit('/usage'), '/offline.html')
  assert.equal(await visit('/settings'), '/offline.html')
  assert.equal(await visit('/dashboard'), '/offline.html')
  await visit('/assets/index-12345678.js', { mode: 'cors' })
  mime = 'text/html'
  await visit('/assets/index-87654321.js', { mode: 'cors' })
  assert.deepEqual(saved, [origin + '/assets/index-12345678.js'])
})
