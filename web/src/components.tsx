import { Check, Copy, File, FileImage, FileText, FileVideo, Music, X } from 'lucide-react'
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { message } from './api.ts'
import { size } from './format.ts'
import { useUploads, type Item } from './uploads.tsx'

type Toast = { text: string; action?: { label: string; run: () => void } }
const ToastContext = createContext<(toast: Toast) => void>(() => {})
export const useToast = () => useContext(ToastContext)

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toast, setToast] = useState<Toast | null>(null)
  useEffect(() => {
    if (!toast) return
    const timer = setTimeout(() => setToast(null), 8000)
    return () => clearTimeout(timer)
  }, [toast])
  return (
    <ToastContext value={setToast}>
      {children}
      <div className="toast-area" role="status">
        {toast && (
          <div className="toast">
            <span>{toast.text}</span>
            {toast.action && (
              <button
                className="toast-action"
                onClick={() => {
                  toast.action!.run()
                  setToast(null)
                }}
              >
                {toast.action.label}
              </button>
            )}
          </div>
        )}
      </div>
    </ToastContext>
  )
}

/** Runs one change at a time, keeping its error to show beside the control. */
export function useAction() {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const run = useCallback(async (work: () => Promise<unknown>) => {
    setBusy(true)
    setError('')
    try {
      await work()
      return true
    } catch (problem) {
      setError(message(problem))
      return false
    } finally {
      setBusy(false)
    }
  }, [])
  return { busy, error, run }
}

export function Dialog(props: { title: string; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => ref.current?.showModal(), [])
  return (
    <dialog
      ref={ref}
      aria-label={props.title}
      onClose={props.onClose}
      onClick={(event) => event.target === ref.current && ref.current.close()}
    >
      <div className="dialog-body">
        <header className="dialog-head">
          <h2>{props.title}</h2>
          <button className="icon" aria-label="Close" onClick={() => ref.current?.close()}>
            <X />
          </button>
        </header>
        {props.children}
      </div>
    </dialog>
  )
}

export function ErrorText({ children }: { children: ReactNode }) {
  return children ? (
    <p className="error" role="alert">
      {children}
    </p>
  ) : null
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="empty">
      <p className="empty-title">{title}</p>
      {children && <p>{children}</p>}
    </div>
  )
}

export function CopyButton({ text, label = 'Copy' }: { text: string; label?: string }) {
  const [copied, setCopied] = useState(false)
  const toast = useToast()
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    } catch {
      toast({ text: "Couldn't copy. Select it and copy it yourself." })
    }
  }
  return (
    <button onClick={copy}>
      {copied ? <Check /> : <Copy />}
      {copied ? 'Copied' : label}
    </button>
  )
}

export function FileIcon({ type }: { type: string }) {
  if (type.startsWith('image/')) return <FileImage className="image" />
  if (type.startsWith('video/')) return <FileVideo />
  if (type.startsWith('audio/')) return <Music className="audio" />
  if (type.startsWith('text/') || type === 'application/pdf')
    return <FileText className={type === 'application/pdf' ? 'pdf' : undefined} />
  return <File />
}

// Enough to follow what is happening, however many there are.
const SHOWN_UPLOADS = 50

export function UploadPanel() {
  const { items, leftOut, stop, clearFinished } = useUploads()
  if (items.length === 0 && leftOut === 0) return null
  const those = (...states: Item['state'][]) => items.filter(({ state }) => states.includes(state))
  const uploading = those('uploading')
  const waiting = those('waiting')
  const attention = those('conflict', 'failed')
  const finished = those('done', 'same')
  const active = uploading.length + waiting.length
  const title = active
    ? `Uploading ${active} file${active === 1 ? '' : 's'}`
    : attention.length
      ? `${attention.length} upload${attention.length === 1 ? ' needs' : 's need'} attention`
      : 'Uploads finished'
  const same = those('same').length
  const summary = [
    `${finished.length - same} uploaded`,
    same && `${same} already there`,
    attention.length && `${attention.length} not uploaded`,
    leftOut && `${leftOut} system file${leftOut === 1 ? '' : 's'} left out`,
  ].filter(Boolean)
  const shown = [...attention, ...uploading, ...waiting, ...finished].slice(0, SHOWN_UPLOADS)
  return (
    <section className="uploads" aria-label="Uploads">
      <header>
        <span>
          <strong aria-live="polite">{title}</strong>
          {(items.length > 1 || leftOut > 0) && <small>{summary.join(', ')}</small>}
        </span>
        {waiting.length > 0 ? (
          <button className="quiet" onClick={stop}>
            Stop
          </button>
        ) : (
          active < items.length + leftOut && (
            <button className="quiet" onClick={clearFinished}>
              Clear
            </button>
          )
        )}
      </header>
      <ul>
        {shown.map((item) => (
          <UploadRow key={item.key} item={item} />
        ))}
      </ul>
      {items.length > shown.length && (
        <p className="hint">And {items.length - shown.length} more</p>
      )}
    </section>
  )
}

function UploadRow({ item }: { item: Item }) {
  const { retry, remove } = useUploads()
  return (
    <li>
      <span className="upload-name" title={`${item.folder || 'Files'}/${item.file.name}`}>
        {item.file.name}
      </span>
      {item.state === 'waiting' && <small>Waiting</small>}
      {item.state === 'done' && <small>Done</small>}
      {item.state === 'same' && <small>Already there</small>}
      {item.state === 'uploading' && (
        <>
          <small>
            {item.progress >= item.file.size
              ? 'Finishing'
              : `${size(item.progress)} of ${size(item.file.size)}`}
          </small>
          <progress
            aria-label={`Uploading ${item.file.name}`}
            value={item.progress}
            max={item.file.size || 1}
          />
        </>
      )}
      {item.state === 'conflict' && (
        <div className="upload-problem">
          <span>A different file with this name is already in {item.folder || 'Files'}.</span>
          <span className="buttons">
            <button onClick={() => retry(item.key, 'keep_both')}>Keep both</button>
            <button onClick={() => retry(item.key, 'replace')}>Replace</button>
            <button className="quiet" onClick={() => remove(item.key)}>
              Skip
            </button>
          </span>
        </div>
      )}
      {item.state === 'failed' && (
        <div className="upload-problem">
          <span className="error">{item.error}</span>
          <small>In {item.folder || 'Files'}</small>
          <span className="buttons">
            <button onClick={() => retry(item.key)}>Try again</button>
            <button className="quiet" onClick={() => remove(item.key)}>
              Dismiss
            </button>
          </span>
        </div>
      )}
    </li>
  )
}
