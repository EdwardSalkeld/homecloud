export function size(bytes: number): string {
  if (bytes < 1000) return `${bytes} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes
  let unit = -1
  // Moves up a unit where rounding would otherwise show 1000 of the smaller one.
  do {
    value /= 1000
    unit++
  } while (value >= 999.5 && unit < units.length - 1)
  return `${value < 9.95 ? value.toFixed(1) : Math.round(value)} ${units[unit]}`
}

const dateFormat = new Intl.DateTimeFormat('en-GB', {
  day: 'numeric',
  month: 'short',
  year: 'numeric',
})
const dateTimeFormat = new Intl.DateTimeFormat('en-GB', {
  dateStyle: 'medium',
  timeStyle: 'short',
})

export const date = (value: string) => dateFormat.format(new Date(value))
export const dateTime = (value: string) => dateTimeFormat.format(new Date(value))

const TRASH_DAYS = 30

export function trashExpiry(deletedAt: string): string {
  const expiry = new Date(deletedAt)
  expiry.setTime(expiry.getTime() + TRASH_DAYS * 24 * 60 * 60 * 1000)
  return expiry.toISOString()
}

/** A short name for a device, from the browser's user agent. */
export function device(userAgent: string): string {
  const system =
    [
      ['iPhone', 'iPhone'],
      ['iPad', 'iPad'],
      ['Android', 'Android'],
      ['Macintosh', 'Mac'],
      ['Windows', 'Windows'],
      ['Linux', 'Linux'],
    ].find(([match]) => userAgent.includes(match!))?.[1] ?? 'Unknown device'
  const browser = [
    ['Firefox/', 'Firefox'],
    ['Edg/', 'Edge'],
    ['Chrome/', 'Chrome'],
    ['CriOS/', 'Chrome'],
    ['Safari/', 'Safari'],
  ].find(([match]) => userAgent.includes(match!))?.[1]
  return browser ? `${browser} on ${system}` : system
}
