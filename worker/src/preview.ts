/**
 * Matches the programs that fetch a link to build its preview in a chat. Signal
 * calls itself WhatsApp, and iMessage calls itself facebookexternalhit.
 */
const PREVIEWERS =
  /WhatsApp|facebookexternalhit|TelegramBot|Slackbot|Discordbot|Twitterbot|LinkedInBot|SkypeUriPreview/i

export const isPreviewer = (userAgent: string | null) => PREVIEWERS.test(userAgent ?? '')

/** What a chat app is told about a file. */
export type SharedFile = {
  title: string
  contentType: string
  size: number
  /** Undefined means the link is permanent. */
  expires: Date | undefined
}

// Formats chat apps can show.
const IMAGES = ['image/jpeg', 'image/png', 'image/gif', 'image/webp']

// WhatsApp ignores preview images over about 600 KB.
const MAX_PREVIEW_IMAGE = 600_000

const KINDS: Record<string, string> = {
  'application/pdf': 'PDF',
  'application/zip': 'ZIP archive',
  'text/plain': 'Text',
  'text/csv': 'Spreadsheet',
  'application/msword': 'Word document',
  'application/vnd.openxmlformats-officedocument.wordprocessingml.document': 'Word document',
  'application/vnd.ms-excel': 'Spreadsheet',
  'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet': 'Spreadsheet',
}

/** A page of preview details. Addresses must be absolute for chat apps. */
export function preview(file: SharedFile, link: string, card: string): string {
  const title = escape(file.title)
  const details = escape(describe(file))
  const picture =
    IMAGES.includes(file.contentType) && file.size <= MAX_PREVIEW_IMAGE
      ? `<meta property="og:image" content="${escape(`${link}/file`)}">`
      : `<meta property="og:image" content="${escape(card)}">
<meta property="og:image:type" content="image/png">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">`
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>${title}</title>
<meta property="og:type" content="website">
<meta property="og:site_name" content="Homecloud">
<meta property="og:title" content="${title}">
<meta property="og:description" content="${details}">
<meta property="og:url" content="${escape(link)}">
${picture}
<meta name="twitter:card" content="summary_large_image">
</head>
</html>
`
}

function describe({ contentType, size, expires }: SharedFile): string {
  const kind = KINDS[contentType] ?? (contentType.startsWith('image/') ? 'Image' : undefined)
  const until = expires?.toLocaleDateString('en-GB', {
    day: 'numeric',
    month: 'long',
    timeZone: 'Europe/London',
  })
  return [kind, formatSize(size), until && `Available until ${until}`].filter(Boolean).join(' · ')
}

function formatSize(bytes: number): string {
  if (bytes < 1000) return `${bytes} B`
  if (bytes < 999_500) return `${Math.round(bytes / 1000)} KB`
  return `${(bytes / 1_000_000).toFixed(1)} MB`
}

/** The title the app stored, percent-encoded, or else the file's name. */
export function titleOf(file: R2Object): string {
  try {
    const title = decodeURIComponent(file.customMetadata?.title ?? '')
    if (title) return title
  } catch {
    // Not something the app wrote.
  }
  return fileName(file.httpMetadata?.contentDisposition)
}

/** Reads the name the app stored, in either form Go's mime package writes. */
export function fileName(disposition: string | undefined): string {
  const encoded = /;\s*filename\*=utf-8''([^;]+)/i.exec(disposition ?? '')?.[1]
  if (encoded) {
    try {
      return decodeURIComponent(encoded)
    } catch {
      return 'Shared file'
    }
  }
  const [, quoted, plain] =
    /;\s*filename=(?:"((?:[^"\\]|\\.)*)"|([^;\s]+))/i.exec(disposition ?? '') ?? []
  return quoted?.replace(/\\(.)/g, '$1') || plain || 'Shared file'
}

const ENTITIES: Record<string, string> = {
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;',
}
const escape = (value: string) => value.replace(/[&<>"']/g, (character) => ENTITIES[character]!)
