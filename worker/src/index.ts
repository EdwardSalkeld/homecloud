import { parseRange } from './range.ts'

const TOKEN = /^\/([A-Za-z0-9_-]{22})$/

// Only copies under keep/ may be permanent. A lifecycle rule clears temp/.
const TEMPORARY = 'temp/'
const PERMANENT = 'keep/'

export default {
  async fetch(request, env): Promise<Response> {
    if (request.method !== 'GET' && request.method !== 'HEAD') {
      return text(405, 'Method not allowed.', { Allow: 'GET, HEAD' })
    }
    const token = TOKEN.exec(new URL(request.url).pathname)?.[1]
    if (!token) return missing()

    const file =
      (await env.SHARED.head(TEMPORARY + token)) ?? (await env.SHARED.head(PERMANENT + token))
    if (!file) return missing()
    switch (lifetime(file)) {
      case 'invalid':
        console.error('A shared copy has no valid expiry')
        return missing()
      case 'expired':
        return text(410, 'This link has expired.')
    }

    const headers = new Headers({
      ...COMMON_HEADERS,
      'Accept-Ranges': 'bytes',
      ...presentation(file),
      ETag: file.httpEtag,
    })
    // A copy never changes, so a resumed download needs no If-Range check.
    const range = parseRange(request.headers.get('Range'), file.size)
    if (range === 'unsatisfiable') {
      headers.set('Content-Range', `bytes */${file.size}`)
      return new Response(null, { status: 416, headers })
    }
    const { offset, length } = range ?? { offset: 0, length: file.size }
    headers.set('Content-Length', String(length))
    if (range) headers.set('Content-Range', `bytes ${offset}-${offset + length - 1}/${file.size}`)
    const status = range ? 206 : 200
    if (request.method === 'HEAD') return new Response(null, { status, headers })

    const contents = await env.SHARED.get(file.key, range ? { range } : undefined)
    // The link was revoked a moment ago.
    if (!contents) return missing()
    return new Response(contents.body, { status, headers })
  },
} satisfies ExportedHandler<Env>

const COMMON_HEADERS = {
  'Cache-Control': 'private, no-store',
  'Content-Security-Policy': "default-src 'none'; sandbox",
  'Referrer-Policy': 'no-referrer',
  'X-Content-Type-Options': 'nosniff',
  'X-Robots-Tag': 'noindex, nofollow',
}

function lifetime(file: R2Object): 'current' | 'expired' | 'invalid' {
  const expiry = file.customMetadata?.['expires-at'] ?? ''
  if (expiry === 'never') return file.key.startsWith(PERMANENT) ? 'current' : 'invalid'
  if (!/^\d{1,12}$/.test(expiry)) return 'invalid'
  return Date.now() < Number(expiry) * 1000 ? 'current' : 'expired'
}

/**
 * Plain text opens on screen. Anything else is a download, so a shared page
 * cannot run on this domain.
 */
function presentation(file: R2Object): Record<string, string> {
  const { contentType = 'application/octet-stream', contentDisposition: stored } =
    file.httpMetadata ?? {}
  const download = stored?.startsWith('attachment') ? stored : 'attachment'
  return contentType === 'text/plain'
    ? {
        'Content-Type': 'text/plain; charset=utf-8',
        'Content-Disposition': download.replace('attachment', 'inline'),
      }
    : { 'Content-Type': contentType, 'Content-Disposition': download }
}

const missing = () => text(404, "This link doesn't exist or has been withdrawn.")

function text(status: number, message: string, headers: Record<string, string> = {}): Response {
  return new Response(`${message}\n`, {
    status,
    headers: { ...COMMON_HEADERS, ...headers, 'Content-Type': 'text/plain; charset=utf-8' },
  })
}
