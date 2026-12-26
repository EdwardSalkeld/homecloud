import { useQueryClient } from '@tanstack/react-query'
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { api, ApiError, message, type OnConflict, type Upload } from './api.ts'
import { isJunk, type Picked } from './folders.ts'
import { size } from './format.ts'

const PARALLEL_UPLOADS = 3
// How long lists wait to show a finished upload, so that thousands of them don't
// each reload everything.
const REFRESH_DELAY = 3000
const MANY = 20

export type Item = {
  key: number
  file: File
  folder: string
  onConflict: OnConflict
  state: 'waiting' | 'uploading' | 'conflict' | 'failed' | 'done' | 'same'
  progress: number
  error?: string
}

type Uploads = {
  items: Item[]
  /** How many system files were not uploaded. */
  leftOut: number
  add: (files: Picked[], folder: string) => void
  /** Drops what has not started yet. */
  stop: () => void
  retry: (key: number, onConflict?: OnConflict) => void
  remove: (key: number) => void
  clearFinished: () => void
}

const Context = createContext<Uploads | null>(null)

export function useUploads(): Uploads {
  const uploads = useContext(Context)
  if (!uploads) throw new Error('useUploads needs an UploadsProvider')
  return uploads
}

function send(url: string, contentType: string, file: File, onProgress: (sent: number) => void) {
  return new Promise<void>((resolve, reject) => {
    // fetch cannot report upload progress.
    const request = new XMLHttpRequest()
    request.open('PUT', url)
    request.setRequestHeader('Content-Type', contentType)
    // Part of what was signed: the URL must not overwrite a finished upload.
    request.setRequestHeader('If-None-Match', '*')
    request.upload.onprogress = (event) => onProgress(event.loaded)
    request.onload = () =>
      request.status >= 200 && request.status < 300
        ? resolve()
        : reject(new Error('The storage service refused the file.'))
    request.onerror = () => reject(new Error('The upload was interrupted.'))
    request.send(file)
  })
}

/** Says whether it stored the file, or the same one was already there. */
export async function store(
  file: File,
  folder: string,
  onConflict: OnConflict,
  onProgress: (sent: number) => void = () => {},
) {
  const upload = await api<Upload>('POST', '/api/uploads', {
    folder,
    name: file.name,
    size: file.size,
    content_type: file.type,
    on_conflict: onConflict,
    modified_at: new Date(file.lastModified).toISOString(),
  })
  if (upload.already_there) return 'same'
  await send(upload.url, upload.content_type, file, onProgress)
  await api('POST', `/api/uploads/${upload.id}/finish`)
  return 'done'
}

export function UploadsProvider({ maxBytes, children }: { maxBytes: number; children: ReactNode }) {
  const [items, setItems] = useState<Item[]>([])
  const [leftOut, setLeftOut] = useState(0)
  const refreshing = useRef<ReturnType<typeof setTimeout> | null>(null)
  const many = useRef(false)
  const started = useRef(new Set<number>())
  const nextKey = useRef(1)
  const queryClient = useQueryClient()

  const change = useCallback((key: number, changes: Partial<Item>) => {
    setItems((items) => items.map((item) => (item.key === key ? { ...item, ...changes } : item)))
  }, [])

  const refresh = useCallback(() => {
    refreshing.current ??= setTimeout(
      () => {
        refreshing.current = null
        void queryClient.invalidateQueries()
      },
      many.current ? REFRESH_DELAY : 0,
    )
  }, [queryClient])

  const run = useCallback(
    async (item: Item) => {
      const { key, file, folder, onConflict } = item
      try {
        const state = await store(file, folder, onConflict, (sent) =>
          change(key, { progress: sent }),
        )
        change(key, { state })
        refresh()
      } catch (error) {
        const conflict = error instanceof ApiError && error.status === 409
        change(key, { state: conflict ? 'conflict' : 'failed', error: message(error) })
      } finally {
        started.current.delete(key)
      }
    },
    [change, refresh],
  )

  useEffect(() => {
    const free = PARALLEL_UPLOADS - started.current.size
    const next = items
      .filter((item) => item.state === 'waiting' && !started.current.has(item.key))
      .slice(0, Math.max(0, free))
    for (const item of next) {
      started.current.add(item.key)
      change(item.key, { state: 'uploading', progress: 0 })
      void run(item)
    }
  }, [items, change, run])

  const busy = items.some((item) => item.state === 'waiting' || item.state === 'uploading')
  many.current = items.length > MANY
  useEffect(() => {
    if (!busy) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [busy])

  const uploads: Uploads = {
    items,
    leftOut,
    add: (picked, folder) => {
      const wanted = picked.filter((one) => !isJunk(one))
      setLeftOut((count) => count + picked.length - wanted.length)
      setItems((items) => [
        ...items,
        ...wanted.map(({ file, path }): Item => {
          const item = {
            key: nextKey.current++,
            file,
            folder: [folder, path].filter(Boolean).join('/'),
            onConflict: '',
            progress: 0,
          } as const
          return file.size > maxBytes
            ? { ...item, state: 'failed', error: `Too big. Files can be up to ${size(maxBytes)}.` }
            : { ...item, state: 'waiting' }
        }),
      ])
    },
    stop: () => setItems((items) => items.filter((item) => item.state !== 'waiting')),
    retry: (key, onConflict) =>
      change(key, { state: 'waiting', error: undefined, ...(onConflict && { onConflict }) }),
    remove: (key) => setItems((items) => items.filter((item) => item.key !== key)),
    clearFinished: () => {
      setLeftOut(0)
      setItems((items) =>
        items.filter((item) => item.state === 'waiting' || item.state === 'uploading'),
      )
    },
  }
  return <Context value={uploads}>{children}</Context>
}
