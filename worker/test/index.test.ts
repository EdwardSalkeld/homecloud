import { env, exports } from 'cloudflare:workers'
import { beforeEach, expect, test } from 'vitest'

const TOKEN = 'abcdefghijklmnopqrstuv'
const soon = () => String(Math.floor(Date.now() / 1000) + 60)

beforeEach(() => env.SHARED.delete([`temp/${TOKEN}`, `keep/${TOKEN}`]))

const put = (
  key: string,
  expiry: string | undefined,
  disposition = 'attachment; filename=a.txt',
  contentType = 'text/html',
) =>
  env.SHARED.put(key, 'hello world', {
    httpMetadata: { contentType, contentDisposition: disposition },
    customMetadata: expiry === undefined ? {} : { 'expires-at': expiry },
  })

const get = (path: string, init?: RequestInit) =>
  exports.default.fetch(new Request(`https://share.example.test${path}`, init))

test('serves a current link as a download', async () => {
  await put(`temp/${TOKEN}`, soon())
  const response = await get(`/${TOKEN}`)
  expect(response.status).toBe(200)
  expect(await response.text()).toBe('hello world')
  expect(response.headers.get('Content-Disposition')).toBe('attachment; filename=a.txt')
  expect(response.headers.get('Content-Length')).toBe('11')
  expect(response.headers.get('Cache-Control')).toContain('no-store')
  expect(response.headers.get('X-Content-Type-Options')).toBe('nosniff')
  expect(response.headers.get('Content-Security-Policy')).toContain('sandbox')
})

test.each(['text/html', 'image/svg+xml', 'text/xml', 'text/plainer', 'application/pdf'])(
  'never serves %s inline',
  async (type) => {
    await put(`temp/${TOKEN}`, soon(), 'inline', type)
    const { headers } = await get(`/${TOKEN}`)
    expect(headers.get('Content-Disposition')).toBe('attachment')
    expect(headers.get('Content-Type')).toBe(type)
  },
)

test('shows plain text on screen', async () => {
  await put(`temp/${TOKEN}`, soon(), 'attachment; filename=a.txt', 'text/plain')
  const { headers } = await get(`/${TOKEN}`)
  expect(headers.get('Content-Disposition')).toBe('inline; filename=a.txt')
  expect(headers.get('Content-Type')).toBe('text/plain; charset=utf-8')
  expect(headers.get('X-Content-Type-Options')).toBe('nosniff')
  expect(headers.get('Content-Security-Policy')).toContain('sandbox')
})

test('refuses an expired link', async () => {
  await put(`temp/${TOKEN}`, String(Math.floor(Date.now() / 1000) - 1))
  const response = await get(`/${TOKEN}`)
  expect(response.status).toBe(410)
  expect(await response.text()).not.toContain('hello')
})

test.each([undefined, '', 'soon', '-1', 'never', '9'.repeat(13)])(
  'refuses a temporary copy whose expiry is %j',
  async (expiry) => {
    await put(`temp/${TOKEN}`, expiry)
    expect((await get(`/${TOKEN}`)).status).toBe(404)
  },
)

test('serves a permanent copy only when it says so', async () => {
  await put(`keep/${TOKEN}`, 'never')
  expect((await get(`/${TOKEN}`)).status).toBe(200)
  await put(`keep/${TOKEN}`, undefined)
  expect((await get(`/${TOKEN}`)).status).toBe(404)
})

test('stops as soon as the copy is deleted', async () => {
  await put(`temp/${TOKEN}`, soon())
  await env.SHARED.delete(`temp/${TOKEN}`)
  expect((await get(`/${TOKEN}`)).status).toBe(404)
})

test.each(['/', '/short', `/temp/${TOKEN}`, `/${TOKEN}/`, `/${TOKEN}x`, `/%2e%2e${TOKEN}`])(
  'has nothing at %s',
  async (path) => {
    await put(`temp/${TOKEN}`, soon())
    expect((await get(path)).status).toBe(404)
  },
)

test('answers HEAD without a body and refuses other methods', async () => {
  await put(`temp/${TOKEN}`, soon())
  const head = await get(`/${TOKEN}`, { method: 'HEAD' })
  expect(head.status).toBe(200)
  expect(await head.text()).toBe('')
  expect((await get(`/${TOKEN}`, { method: 'DELETE' })).status).toBe(405)
})

test.each([
  ['bytes=0-4', 206, 'hello', 'bytes 0-4/11'],
  ['bytes=6-', 206, 'world', 'bytes 6-10/11'],
  ['bytes=-5', 206, 'world', 'bytes 6-10/11'],
  ['bytes=6-999', 206, 'world', 'bytes 6-10/11'],
  ['bytes=-999', 206, 'hello world', 'bytes 0-10/11'],
  ['bytes=11-', 416, '', 'bytes */11'],
  ['bytes=-0', 416, '', 'bytes */11'],
  ['bytes=5-2', 200, 'hello world', null],
  ['bytes=0-1,3-4', 200, 'hello world', null],
  ['nonsense', 200, 'hello world', null],
])('range %s', async (range, status, body, contentRange) => {
  await put(`temp/${TOKEN}`, soon())
  const response = await get(`/${TOKEN}`, { headers: { Range: range } })
  expect(response.status).toBe(status)
  expect(await response.text()).toBe(body)
  expect(response.headers.get('Content-Range')).toBe(contentRange)
})
