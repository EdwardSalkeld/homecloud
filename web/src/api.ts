export type StoredFile = {
  id: string
  folder: string
  name: string
  size: number
  content_type: string
  note: string
  created_at: string
  deleted_at: string | null
  links: number
  agent: string | null
  modified_at: string | null
}
export type Folder = { name: string; path: string; files: number; size: number }
export type Share = {
  token: string
  file_id: string | null
  name: string
  title: string
  size: number
  created_at: string
  expires_at: string | null
}
export type ShareRequest = {
  id: string
  agent: string
  file_id: string
  name: string
  size: number
  content_type: string
  seconds: number
  reason: string
  title: string
  created_at: string
  status: 'pending' | 'approved' | 'dismissed' | 'withdrawn' | 'ended' | 'deleted'
  share: Share | null
}
export type LogEntry = {
  id: number
  at: string
  event: 'requested' | 'approved' | 'dismissed' | 'withdrawn' | 'created' | 'revoked' | 'expired'
  agent: string | null
  name: string
  size: number
  reason: string
  token: string | null
  expires_at: string | null
}
export type Agent = { id: string; label: string; created_at: string; last_used_at: string | null }
export type ReadFile = {
  id: string
  folder: string
  name: string
  size: number
  content_type: string
  allowed: boolean
  available: boolean
}
export type ReadRequest = {
  id: string
  agent: string
  reason: string
  seconds: number
  created_at: string
  status: 'pending' | 'approved' | 'dismissed' | 'withdrawn' | 'ended'
  expires_at: string | null
  files: ReadFile[]
}
export type ReadLogEntry = {
  id: number
  at: string
  event: 'requested' | 'approved' | 'dismissed' | 'withdrawn' | 'ended' | 'read'
  agent: string
  files: string[]
  reason: string
  expires_at: string | null
}
export type Suggestion = { file_id: string; agent: string; folder: string; name: string }
export type Device = Agent
export type Session = { max_file_bytes: number; share_origin: string }
export type Passkey = {
  id: string
  label: string
  created_at: string
  last_used_at: string | null
  current: boolean
}
export type Login = {
  id: string
  user_agent: string
  created_at: string
  last_used_at: string
  current: boolean
}
export type Upload = {
  id: string
  url: string
  content_type: string
  already_there: boolean
}
export type OnConflict = '' | 'keep_both' | 'replace'

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

export async function api<T = void>(method: string, path: string, body?: unknown): Promise<T> {
  let response: Response
  try {
    response = await fetch(path, {
      method,
      headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
      body: body === undefined ? null : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, "Can't reach Homecloud. Check your connection.")
  }
  if (!response.ok) {
    const detail = await response.json().catch(() => null)
    throw new ApiError(response.status, detail?.error ?? 'Something went wrong.')
  }
  return response.status === 204 ? (undefined as T) : response.json()
}

export function message(error: unknown): string {
  return error instanceof Error ? error.message : 'Something went wrong.'
}
