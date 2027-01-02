import { env, exports } from 'cloudflare:workers'
import { beforeEach, expect, test, vi } from 'vitest'
import { fileName } from '../src/preview.ts'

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

/** Fetches as a chat app does when a link is sent. */
const ask = (path: string) => get(path, { headers: { 'User-Agent': 'WhatsApp/2.24.1 i' } })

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

test.each([
  ['a visitor', `/${TOKEN}`, 'Mozilla/5.0'],
  ['a chat app', `/${TOKEN}`, 'WhatsApp/2.24.1 i'],
  ['a preview picture', `/${TOKEN}/file`, 'WhatsApp/2.24.1 i'],
])('refuses an expired link to %s', async (_, path, userAgent) => {
  await put(`temp/${TOKEN}`, String(Math.floor(Date.now() / 1000) - 1))
  const response = await get(path, { headers: { 'User-Agent': userAgent } })
  expect(response.status).toBe(410)
  const body = await response.text()
  expect(body).not.toContain('hello')
  expect(body).not.toContain('a.txt')
})

test.each([undefined, '', 'soon', '-1', 'never', '9'.repeat(13)])(
  'refuses a temporary copy whose expiry is %j',
  async (expiry) => {
    await put(`temp/${TOKEN}`, expiry)
    expect((await get(`/${TOKEN}`)).status).toBe(404)
    expect((await ask(`/${TOKEN}`)).status).toBe(404)
  },
)

test('serves a permanent copy only when it says so', async () => {
  await put(`keep/${TOKEN}`, 'never')
  expect((await get(`/${TOKEN}`)).status).toBe(200)
  const preview = await ask(`/${TOKEN}`)
  expect(preview.status).toBe(200)
  expect(await preview.text()).not.toContain('Available until')

  await put(`keep/${TOKEN}`, undefined)
  expect((await get(`/${TOKEN}`)).status).toBe(404)
  expect((await ask(`/${TOKEN}`)).status).toBe(404)
})

test('stops as soon as the copy is deleted', async () => {
  await put(`temp/${TOKEN}`, soon())
  await env.SHARED.delete(`temp/${TOKEN}`)
  expect((await get(`/${TOKEN}`)).status).toBe(404)
  expect((await ask(`/${TOKEN}`)).status).toBe(404)
})

test.each([
  '/',
  '/short',
  `/temp/${TOKEN}`,
  `/${TOKEN}/`,
  `/${TOKEN}x`,
  `/${TOKEN}/file/`,
  `/${TOKEN}/other`,
  `/%2e%2e${TOKEN}`,
])('has nothing at %s', async (path) => {
  await put(`temp/${TOKEN}`, soon())
  expect((await get(path)).status).toBe(404)
})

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

test('describes the file to a chat app', async () => {
  const expiry = String(Date.UTC(2099, 11, 31, 12) / 1000)
  await put(`temp/${TOKEN}`, expiry, 'attachment; filename="My quiz.pdf"', 'application/pdf')
  const response = await ask(`/${TOKEN}`)
  expect(response.status).toBe(200)
  expect(response.headers.get('Content-Type')).toBe('text/html; charset=utf-8')
  expect(response.headers.get('Content-Disposition')).toBeNull()
  expect(response.headers.get('Cache-Control')).toContain('no-store')
  expect(response.headers.get('Content-Security-Policy')).toContain('sandbox')
  const html = await response.text()
  expect(html).toContain('<meta property="og:title" content="My quiz.pdf">')
  expect(html).toContain(
    '<meta property="og:description" content="PDF · 11 B · Available until 31 December">',
  )
  expect(html).toContain('<meta property="og:image" content="https://share.example.test/card.png">')
  expect(html).not.toContain('hello world')
})

test('stops serving the download and preview at the advertised expiry', async () => {
  const expiresAt = Date.UTC(2099, 11, 31, 12)
  await put(`temp/${TOKEN}`, String(expiresAt / 1000))
  const now = vi.spyOn(Date, 'now').mockReturnValue(expiresAt - 1)
  try {
    const preview = await ask(`/${TOKEN}`)
    expect(preview.status).toBe(200)
    expect(await preview.text()).toContain('Available until 31 December')
    const download = await get(`/${TOKEN}`)
    expect(download.status).toBe(200)
    expect(await download.text()).toBe('hello world')

    now.mockReturnValue(expiresAt)
    expect((await get(`/${TOKEN}`)).status).toBe(410)
    expect((await ask(`/${TOKEN}`)).status).toBe(410)
  } finally {
    now.mockRestore()
  }
})

test('previews an image with the image itself', async () => {
  const pngSignature = Uint8Array.of(0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a)
  await env.SHARED.put(`temp/${TOKEN}`, pngSignature, {
    httpMetadata: { contentType: 'image/png', contentDisposition: 'attachment; filename=a.png' },
    customMetadata: { 'expires-at': soon() },
  })
  const html = await (await ask(`/${TOKEN}`)).text()
  expect(html).toContain(
    `<meta property="og:image" content="https://share.example.test/${TOKEN}/file">`,
  )
  const picture = await ask(`/${TOKEN}/file`)
  expect(picture.headers.get('Content-Type')).toBe('image/png')
  expect(new Uint8Array(await picture.arrayBuffer())).toEqual(pngSignature)
})

test('uses the card for an image too large for chat apps', async () => {
  await env.SHARED.put(`temp/${TOKEN}`, new Uint8Array(600_001), {
    httpMetadata: { contentType: 'image/jpeg', contentDisposition: 'attachment; filename=a.jpg' },
    customMetadata: { 'expires-at': soon() },
  })
  const html = await (await ask(`/${TOKEN}`)).text()
  expect(html).toContain('content="https://share.example.test/card.png"')
})

test.each([
  'WhatsApp/2.24.1 i',
  'TelegramBot (like TwitterBot)',
  'Slackbot-LinkExpanding 1.0 (+https://api.slack.com/robots)',
  'Mozilla/5.0 (Macintosh) AppleWebKit/601.2.4 facebookexternalhit/1.1 Facebot Twitterbot/1.0',
])('gives a preview to %s', async (userAgent) => {
  await put(`temp/${TOKEN}`, soon())
  const response = await get(`/${TOKEN}`, { headers: { 'User-Agent': userAgent } })
  expect(await response.text()).toContain('og:title')
})

test.each(['Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) Safari/604.1', 'curl/8', ''])(
  'gives the file itself to %j',
  async (userAgent) => {
    await put(`temp/${TOKEN}`, soon())
    const response = await get(`/${TOKEN}`, { headers: { 'User-Agent': userAgent } })
    expect(await response.text()).toBe('hello world')
  },
)

test('escapes the name', async () => {
  const attack = '"><script>alert(1)</script>'
  await env.SHARED.put(`temp/${TOKEN}`, 'hello', {
    httpMetadata: {
      contentType: 'text/plain',
      contentDisposition: `attachment; filename*=utf-8''${encodeURIComponent(attack)}`,
    },
    customMetadata: { 'expires-at': soon() },
  })
  const html = await (await ask(`/${TOKEN}`)).text()
  expect(html).not.toContain('<script')
  expect(html).toContain('<title>&quot;&gt;&lt;script&gt;')
})

test.each([
  ['attachment; filename=a.pdf', 'a.pdf'],
  ['attachment; filename="My \\"best\\" quiz.pdf"', 'My "best" quiz.pdf'],
  ["attachment; filename*=utf-8''caf%C3%A9%20menu.pdf", 'café menu.pdf'],
  ["attachment; filename*=utf-8''%E9.pdf", 'Shared file'],
  ['attachment', 'Shared file'],
  [undefined, 'Shared file'],
])('reads the name from %j', (disposition, name) => {
  expect(fileName(disposition)).toBe(name)
})

test('serves the preview card without a link', async () => {
  const response = await get('/card.png')
  expect(response.status).toBe(200)
  expect(response.headers.get('Content-Type')).toBe('image/png')
  expect((await response.arrayBuffer()).byteLength).toBeLessThan(600_000)
})

test.each([
  ['Caf%C3%A9%20quiz', 'Café quiz'],
  ['%3Cb%3E', '&lt;b&gt;'],
  ['%E9', 'a.txt'],
  ['', 'a.txt'],
])('previews the title %j as %s', async (title, shown) => {
  await env.SHARED.put(`temp/${TOKEN}`, 'hello', {
    httpMetadata: { contentType: 'text/plain', contentDisposition: 'attachment; filename=a.txt' },
    customMetadata: { 'expires-at': soon(), title },
  })
  const html = await (await ask(`/${TOKEN}`)).text()
  expect(html).toContain(`<meta property="og:title" content="${shown}">`)
})
