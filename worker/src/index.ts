import card from './card.png'
import { isPreviewer, preview, titleOf } from './preview.ts'
import { parseRange } from './range.ts'

// Below the link, /file is always the contents, even for a chat app. It lets a
// preview use a shared image as its picture.
const LINK = /^\/([A-Za-z0-9_-]{22})(\/file)?$/
const CARD = '/card.png'

// Only copies under keep/ may be permanent. A lifecycle rule clears temp/.
const TEMPORARY = 'temp/'
const PERMANENT = 'keep/'

export default {
  async fetch(request, env): Promise<Response> {
    if (request.method !== 'GET' && request.method !== 'HEAD') {
      return text(405, 'Method not allowed.', { Allow: 'GET, HEAD' })
    }
    const { origin, pathname } = new URL(request.url)
    if (pathname === CARD) return previewCard(request)
    const [, token, contentsOnly] = LINK.exec(pathname) ?? []
    if (!token) return missing()

    const file =
      (await env.SHARED.head(TEMPORARY + token)) ?? (await env.SHARED.head(PERMANENT + token))
    if (!file) return missing()
    const expiresAt = expiryOf(file)
    if (expiresAt === undefined) {
      console.error('A shared copy has no valid expiry')
      return missing()
    }
    if (expiresAt !== null && Date.now() >= expiresAt) {
      return text(410, 'This link has expired.')
    }

    if (!contentsOnly && isPreviewer(request.headers.get('User-Agent'))) {
      return describe(request, file, expiresAt, `${origin}/${token}`, origin + CARD)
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

function describe(
  request: Request,
  file: R2Object,
  expiresAt: number | null,
  link: string,
  cardAddress: string,
): Response {
  const { contentType = 'application/octet-stream' } = file.httpMetadata ?? {}
  const details = {
    title: titleOf(file),
    contentType,
    size: file.size,
    expires: expiresAt === null ? undefined : new Date(expiresAt),
  }
  const body = request.method === 'HEAD' ? null : preview(details, link, cardAddress)
  return new Response(body, {
    headers: { ...COMMON_HEADERS, 'Content-Type': 'text/html; charset=utf-8' },
  })
}

/** The picture chat apps show for files that are not images. The same for all. */
const previewCard = (request: Request) =>
  new Response(request.method === 'HEAD' ? null : card, {
    headers: {
      ...COMMON_HEADERS,
      'Cache-Control': 'public, max-age=86400',
      'Content-Type': 'image/png',
    },
  })

const COMMON_HEADERS = {
  'Cache-Control': 'private, no-store',
  'Content-Security-Policy': "default-src 'none'; sandbox",
  'Referrer-Policy': 'no-referrer',
  'X-Content-Type-Options': 'nosniff',
  'X-Robots-Tag': 'noindex, nofollow',
}

/** Returns Unix milliseconds, null for a permanent copy, or undefined for invalid metadata. */
function expiryOf(file: R2Object): number | null | undefined {
  const expiry = file.customMetadata?.['expires-at'] ?? ''
  if (expiry === 'never' && file.key.startsWith(PERMANENT)) return null
  return /^\d{1,12}$/.test(expiry) ? Number(expiry) * 1000 : undefined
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
