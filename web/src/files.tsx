import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowDown,
  ArrowUp,
  ChevronRight,
  Download,
  ExternalLink,
  Folder as FolderIcon,
  FolderPlus,
  FolderUp,
  Link2,
  Pencil,
  Square,
  SquareCheck,
  Upload,
} from 'lucide-react'
import {
  useRef,
  useState,
  type ChangeEvent,
  type DragEvent,
  type FormEvent,
  type ReactNode,
} from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { api, type Folder, type Share, type StoredFile } from './api.ts'
import {
  CopyButton,
  Dialog,
  Empty,
  ErrorText,
  FileIcon,
  useAction,
  useToast,
} from './components.tsx'
import { fromDrop, fromPicker } from './folders.ts'
import { useHiddenFolders } from './agents.tsx'
import { date, dateTime, size } from './format.ts'
import { useShareOrigin } from './session.ts'
import { useUploads } from './uploads.tsx'

export type Listing = { folders: Folder[]; files: StoredFile[] }

/** Needs a login to open, unlike a public link. */
export const fileLink = (file: StoredFile) => `${window.location.origin}/files/${file.id}`

export const folderLink = (path: string) => (path ? `/?folder=${encodeURIComponent(path)}` : '/')

export function FilesPage() {
  const [params] = useSearchParams()
  const query = params.get('q') ?? ''
  const folder = params.get('folder') ?? ''
  return query ? <SearchResults query={query} /> : <FolderView key={folder} folder={folder} />
}

function SearchResults({ query }: { query: string }) {
  const [open, setOpen] = useState<StoredFile | null>(null)
  const results = useQuery({
    queryKey: ['search', query],
    queryFn: () => api<StoredFile[]>('GET', `/api/search?q=${encodeURIComponent(query)}`),
    placeholderData: (previous) => previous,
  })
  return (
    <>
      <div className="page-head">
        <h1>Results for “{query}”</h1>
      </div>
      {results.isError && <ErrorText>{results.error.message}</ErrorText>}
      {results.data?.length === 0 && (
        <Empty title="Nothing found">Search looks at file names, folders and notes.</Empty>
      )}
      {results.data && <FileList files={results.data} showFolder onOpen={setOpen} />}
      {open && <FileDialog file={open} onClose={() => setOpen(null)} />}
    </>
  )
}

function FolderView({ folder }: { folder: string }) {
  const [openFile, setOpenFile] = useState<StoredFile | null>(null)
  const [dialog, setDialog] = useState<'new-folder' | 'edit-folder' | null>(null)
  const listing = useQuery({
    queryKey: ['files', folder],
    queryFn: () => api<Listing>('GET', `/api/files?folder=${encodeURIComponent(folder)}`),
  })

  const parts = folder ? folder.split('/') : []
  const empty = listing.data?.folders.length === 0 && listing.data.files.length === 0
  return (
    <UploadArea folder={folder}>
      <div className="page-head">
        <nav className="crumbs" aria-label="Folder">
          <h1>{parts.length ? <Link to="/">Files</Link> : 'Files'}</h1>
          {parts.map((part, index) => (
            <span key={index}>
              <ChevronRight aria-hidden />
              {index === parts.length - 1 ? (
                <span aria-current="page">{part}</span>
              ) : (
                <Link to={folderLink(parts.slice(0, index + 1).join('/'))}>{part}</Link>
              )}
            </span>
          ))}
        </nav>
        <div className="buttons">
          {folder && !empty && (
            <button
              className="icon"
              aria-label="Rename or delete folder"
              title="Rename or delete folder"
              onClick={() => setDialog('edit-folder')}
            >
              <Pencil />
            </button>
          )}
          <button
            className="new-folder"
            aria-label="New folder"
            title="New folder"
            onClick={() => setDialog('new-folder')}
          >
            <FolderPlus /> <span>New folder</span>
          </button>
          <UploadButton folder={folder} primary />
        </div>
      </div>

      {listing.isError && <ErrorText>{listing.error.message}</ErrorText>}
      {empty && (
        <Empty title={folder ? 'This folder is empty' : 'No files yet'}>
          {folder
            ? 'Upload a file to keep the folder. Empty folders disappear.'
            : 'Upload files with the button above, or drop them here.'}
        </Empty>
      )}
      {!!listing.data?.folders.length && (
        <section className="folders">
          <h2>
            Folders <span>{listing.data.folders.length}</span>
          </h2>
          <ul>
            {listing.data.folders.map((child) => (
              <li key={child.path}>
                <Link to={folderLink(child.path)}>
                  <FolderIcon aria-hidden />
                  <span className="row-text">
                    <span className="row-name">{child.name}</span>
                    <small>
                      {child.files} file{child.files === 1 ? '' : 's'} · {size(child.size)}
                    </small>
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        </section>
      )}
      {listing.data && <FileList files={listing.data.files} onOpen={setOpenFile} />}

      {openFile && <FileDialog file={openFile} onClose={() => setOpenFile(null)} />}
      {dialog === 'new-folder' && (
        <NewFolderDialog parent={folder} onClose={() => setDialog(null)} />
      )}
      {dialog === 'edit-folder' && <FolderDialog folder={folder} onClose={() => setDialog(null)} />}
    </UploadArea>
  )
}

/** Files dropped anywhere on it are uploaded to the folder. */
export function UploadArea({ folder, children }: { folder: string; children: ReactNode }) {
  const { add } = useUploads()
  const toast = useToast()
  const [dragging, setDragging] = useState(false)

  const drop = async (event: DragEvent) => {
    event.preventDefault()
    setDragging(false)
    try {
      add(await fromDrop(event.dataTransfer.items), folder)
    } catch {
      toast({ text: "Some of that couldn't be read, so nothing was uploaded." })
    }
  }

  return (
    <div
      className={dragging ? 'drop-area dragging' : 'drop-area'}
      onDragOver={(event) => {
        if (!event.dataTransfer.types.includes('Files')) return
        event.preventDefault()
        setDragging(true)
      }}
      onDragLeave={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDragging(false)
      }}
      onDrop={(event) => void drop(event)}
    >
      {children}
    </div>
  )
}

export function UploadButton({ folder, primary }: { folder: string; primary?: boolean }) {
  const { add } = useUploads()
  const files = useRef<HTMLInputElement>(null)
  const folders = useRef<HTMLInputElement>(null)
  const chosen = (event: ChangeEvent<HTMLInputElement>) => {
    add(fromPicker(event.target.files ?? []), folder)
    event.target.value = ''
  }
  return (
    <>
      <button
        className="new-folder"
        aria-label="Upload folder"
        title="Upload a folder and everything in it"
        onClick={() => folders.current?.click()}
      >
        <FolderUp /> <span>Upload folder</span>
      </button>
      <button className={primary ? 'primary' : undefined} onClick={() => files.current?.click()}>
        <Upload /> Upload
      </button>
      <input
        ref={files}
        type="file"
        multiple
        hidden
        aria-label="Choose files to upload"
        onChange={chosen}
      />
      <input
        ref={folders}
        type="file"
        webkitdirectory=""
        hidden
        aria-label="Choose a folder to upload"
        onChange={chosen}
      />
    </>
  )
}

const columns = { name: 'Name', created_at: 'Date added', size: 'Size' }
type Column = keyof typeof columns

export function FileList({
  files,
  showFolder,
  detail,
  onOpen,
}: {
  files: StoredFile[]
  showFolder?: boolean
  /** Something more to say about a file. */
  detail?: (file: StoredFile) => string | undefined
  onOpen: (file: StoredFile) => void
}) {
  const [sort, setSort] = useState<{ column: Column; ascending: boolean } | null>(null)
  // Null unless choosing several files.
  const [chosen, setChosen] = useState<ReadonlySet<string> | null>(null)
  const [moving, setMoving] = useState(false)
  if (!files.length) return null
  const selected = files.filter((file) => chosen?.has(file.id))
  const toggle = (id: string) =>
    setChosen((chosen) => {
      const next = new Set(chosen)
      if (!next.delete(id)) next.add(id)
      return next
    })
  const sorted = sort
    ? [...files].sort((a, b) => {
        const difference =
          sort.column === 'size'
            ? a.size - b.size
            : sort.column === 'created_at'
              ? Date.parse(a.created_at) - Date.parse(b.created_at)
              : a.name.localeCompare(b.name, undefined, { numeric: true })
        return sort.ascending ? difference : -difference
      })
    : files
  return (
    <section className="file-list">
      <div className="selection">
        {chosen ? (
          <>
            <span aria-live="polite">{selected.length} selected</span>
            <span className="buttons">
              <button
                className="primary"
                disabled={!selected.length}
                onClick={() => setMoving(true)}
              >
                Move
              </button>
              <button onClick={() => setChosen(new Set(files.map((file) => file.id)))}>All</button>
              <button onClick={() => setChosen(null)}>Cancel</button>
            </span>
          </>
        ) : (
          files.length > 1 && (
            <button className="quiet" onClick={() => setChosen(new Set())}>
              Select
            </button>
          )
        )}
      </div>
      {moving && (
        <MoveDialog
          files={selected}
          onClose={() => setMoving(false)}
          onMoved={() => setChosen(null)}
        />
      )}
      <div className="columns" role="group" aria-label="Sort files">
        <span className="compact">Sort by</span>
        {(Object.keys(columns) as Column[]).map((column) => {
          const active = sort?.column === column
          return (
            <button
              key={column}
              className="quiet"
              title={`Sort by ${columns[column].toLowerCase()}`}
              onClick={() =>
                setSort({ column, ascending: active ? !sort.ascending : column === 'name' })
              }
            >
              {columns[column]}
              {active &&
                (sort.ascending ? (
                  <ArrowUp aria-label="ascending" />
                ) : (
                  <ArrowDown aria-label="descending" />
                ))}
            </button>
          )
        })}
      </div>
      <ul className="rows">
        {sorted.map((file) => (
          <li className="row" key={file.id}>
            <button
              className="row-main"
              aria-pressed={chosen ? chosen.has(file.id) : undefined}
              onClick={() => (chosen ? toggle(file.id) : onOpen(file))}
            >
              {chosen && (chosen.has(file.id) ? <SquareCheck className="chosen" /> : <Square />)}
              <FileIcon type={file.content_type} />
              <span className="row-text">
                <span className="row-name">{file.name}</span>
                {(showFolder || file.note) && (
                  <small>
                    {[showFolder && (file.folder || 'Files'), file.note]
                      .filter(Boolean)
                      .join(' · ')}
                  </small>
                )}
                {detail?.(file) && <small>{detail(file)}</small>}
                <small className="compact">
                  {size(file.size)} · {date(file.created_at)}
                </small>
              </span>
              {file.links > 0 && (
                <span className="badge">
                  <Link2 aria-hidden />
                  Shared
                </span>
              )}
              <time dateTime={file.created_at}>{date(file.created_at)}</time>
              <span className="bytes">{size(file.size)}</span>
            </button>
            <a
              className="button icon"
              href={`/api/files/${file.id}/download`}
              aria-label={`Download ${file.name}`}
              title="Download"
            >
              <Download />
            </a>
          </li>
        ))}
      </ul>
    </section>
  )
}

function MoveDialog(props: { files: StoredFile[]; onClose: () => void; onMoved: () => void }) {
  const { files, onClose, onMoved } = props
  const queryClient = useQueryClient()
  const toast = useToast()
  const [folder, setFolder] = useState('')
  const move = useAction()
  const count = `${files.length} file${files.length === 1 ? '' : 's'}`
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const ids = files.map((file) => file.id)
    if (!(await move.run(() => api('POST', '/api/files/move', { ids, folder })))) return
    onClose()
    onMoved()
    toast({ text: `Moved ${count} to ${folder.trim() || 'Files'}` })
    await queryClient.invalidateQueries()
  }
  return (
    <Dialog title={`Move ${count}`} onClose={onClose}>
      <form onSubmit={submit}>
        <label>
          Folder
          <FolderInput value={folder} onChange={setFolder} />
        </label>
        <ErrorText>{move.error}</ErrorText>
        <button className="primary" type="submit" disabled={move.busy}>
          Move
        </button>
      </form>
    </Dialog>
  )
}

/** A file on its own page, which agents link to. */
export function FilePage() {
  const { id } = useParams()
  const navigate = useNavigate()
  const file = useQuery({
    queryKey: ['file', id],
    queryFn: () => api<StoredFile>('GET', `/api/files/${id}`),
  })
  if (file.isPending) return null
  if (file.isError) return <ErrorText>{file.error.message}</ErrorText>
  const { data } = file
  return (
    <div className="file-page">
      <div>
        <Link to={folderLink(data.folder)}>{data.folder || 'Files'}</Link>
        <h1>{data.name}</h1>
      </div>
      {data.deleted_at ? (
        <p className="notice">
          This file is in the <Link to="/trash">trash</Link>.
        </p>
      ) : (
        <FileDetails
          // Starts the form again if the details change.
          key={JSON.stringify([data.id, data.name, data.folder, data.note])}
          file={data}
          onTrashed={() => void navigate(folderLink(data.folder))}
        />
      )}
    </div>
  )
}

function FileDialog({ file, onClose }: { file: StoredFile; onClose: () => void }) {
  return (
    <Dialog title={file.name} onClose={onClose}>
      <FileDetails file={file} onSaved={onClose} onTrashed={onClose} />
    </Dialog>
  )
}

const MAX_TEXT_BYTES = 1_000_000
const MAX_PAGE_BYTES = 20_000_000

/** Whether a file is a web page that can be opened in its own tab. */
const opens = (file: StoredFile) =>
  file.content_type === 'text/html' && file.size > 0 && file.size <= MAX_PAGE_BYTES

export function Preview({ file }: { file: StoredFile }) {
  if (file.content_type === 'application/pdf') return <PdfPreview file={file} />
  if (file.content_type === 'text/html') return opens(file) ? <OpenPage file={file} /> : null
  if (file.content_type.startsWith('image/')) return <ImagePreview file={file} />
  const text = file.content_type.startsWith('text/') || file.content_type === 'application/json'
  if (text && file.size > 0 && file.size <= MAX_TEXT_BYTES) return <TextPreview file={file} />
  return null
}

function PdfPreview({ file }: { file: StoredFile }) {
  const address = `/api/files/${file.id}/view`
  return (
    <div className="pdf-preview">
      {/* Hides the list of pages, which leaves little room for the page itself. */}
      <iframe src={`${address}#navpanes=0&view=FitH`} title={`Contents of ${file.name}`} />
      <a href={address} target="_blank" rel="noreferrer">
        Open the PDF in a new tab
      </a>
    </div>
  )
}

/** The server isolates the page from the app. */
function OpenPage({ file }: { file: StoredFile }) {
  return (
    <a
      className="button primary open-page"
      href={`/api/files/${file.id}/view`}
      target="_blank"
      rel="noreferrer"
    >
      <ExternalLink /> Open in a new tab
    </a>
  )
}

function TextPreview({ file }: { file: StoredFile }) {
  const contents = useQuery({
    queryKey: ['text', file.id],
    queryFn: () => api<{ text: string }>('GET', `/api/files/${file.id}/text`),
    // Stored contents never change.
    staleTime: Infinity,
  })
  if (contents.isPending) return null
  if (contents.isError) return <p className="hint">{contents.error.message}</p>
  return (
    <div className="text-preview">
      <pre tabIndex={0} aria-label={`Contents of ${file.name}`}>
        {contents.data.text}
      </pre>
      <CopyButton text={contents.data.text} label="Copy text" />
    </div>
  )
}

function ImagePreview({ file }: { file: StoredFile }) {
  const [failed, setFailed] = useState(false)
  // Browsers can't show every type of image.
  if (failed) return null
  return (
    <img
      className="preview"
      src={`/api/files/${file.id}/download`}
      alt={file.name}
      onError={() => setFailed(true)}
    />
  )
}

/** Moves a file to the trash, and offers to undo it. */
export function useTrash(file: StoredFile) {
  const queryClient = useQueryClient()
  const toast = useToast()
  const remove = useAction()
  const run = async (onTrashed: () => void) => {
    const done = await remove.run(() => api('DELETE', `/api/files/${file.id}`))
    if (!done) return
    onTrashed()
    await queryClient.invalidateQueries()
    toast({
      text: `Moved ${file.name} to the trash`,
      action: {
        label: 'Undo',
        run: () =>
          void api('POST', `/api/files/${file.id}/restore`)
            .then(() => queryClient.invalidateQueries())
            .catch((error: Error) => toast({ text: error.message })),
      },
    })
  }
  return { busy: remove.busy, error: remove.error, run }
}

function FileDetails(props: { file: StoredFile; onSaved?: () => void; onTrashed: () => void }) {
  const { file, onSaved, onTrashed } = props
  const trash = useTrash(file)

  return (
    <>
      <Preview file={file} />
      <div className="file-summary">
        <p className="meta">
          {size(file.size)}, added {file.agent && `by ${file.agent} `}
          {dateTime(file.created_at)}
          {file.modified_at && `, last changed ${dateTime(file.modified_at)}`}
        </p>
        <span className="buttons">
          <CopyButton text={fileLink(file)} label="Copy private link" />
          <a
            className={opens(file) ? 'button' : 'button primary'}
            href={`/api/files/${file.id}/download`}
          >
            <Download /> Download
          </a>
        </span>
      </div>
      <div className="file-options">
        <ShareSection file={file} />
        <EditSection file={file} onSaved={onSaved} />
      </div>
      <section>
        <button className="danger" disabled={trash.busy} onClick={() => trash.run(onTrashed)}>
          Move to trash
        </button>
        <p className="hint">Any links stop working. You can restore the file for 30 days.</p>
        <ErrorText>{trash.error}</ErrorText>
      </section>
    </>
  )
}

export const HOUR = 60 * 60
export const DAY = 24 * HOUR
export const DURATIONS = [
  { label: '1 hour', seconds: HOUR },
  { label: '1 day', seconds: 24 * HOUR },
  { label: '7 days', seconds: 7 * 24 * HOUR },
  { label: '30 days', seconds: 30 * 24 * HOUR },
]

function ShareSection({ file }: { file: StoredFile }) {
  const queryClient = useQueryClient()
  const [seconds, setSeconds] = useState(7 * 24 * HOUR)
  const [title, setTitle] = useState('')
  const create = useAction()
  const shares = useQuery({
    queryKey: ['shares'],
    queryFn: () => api<Share[]>('GET', '/api/shares'),
  })
  const links = shares.data?.filter((share) => share.file_id === file.id) ?? []

  const share = () =>
    create.run(async () => {
      await api('POST', `/api/files/${file.id}/shares`, { seconds, title })
      setTitle('')
      await queryClient.invalidateQueries()
    })

  return (
    <section>
      <h3>Public link</h3>
      <TitleInput value={title} onChange={setTitle} name={file.name} />
      <div className="share-form">
        <label>
          Lasts
          <select value={seconds} onChange={(event) => setSeconds(Number(event.target.value))}>
            {DURATIONS.map((duration) => (
              <option key={duration.seconds} value={duration.seconds}>
                {duration.label}
              </option>
            ))}
          </select>
        </label>
        <button disabled={create.busy} onClick={share}>
          <Link2 /> {create.busy ? 'Creating' : 'Create link'}
        </button>
      </div>
      <ErrorText>{create.error || (shares.isError && shares.error.message)}</ErrorText>
      {links.map((link) => (
        <ShareLink key={link.token} share={link} />
      ))}
    </section>
  )
}

/** What chat apps show for a link. */
export function TitleInput(props: {
  value: string
  onChange: (value: string) => void
  name: string
}) {
  return (
    <label className="share-title">
      Title shown in chats
      <input
        value={props.value}
        maxLength={100}
        placeholder={props.name}
        onChange={(event) => props.onChange(event.target.value)}
      />
    </label>
  )
}

export function ShareLink({ share, showName }: { share: Share; showName?: boolean }) {
  const queryClient = useQueryClient()
  const revoke = useAction()
  const origin = useShareOrigin()
  const url = `${origin}/${share.token}`
  return (
    <div className="share">
      {showName && <strong className="row-name">{share.name}</strong>}
      {share.title && <span className="row-name">{share.title}</span>}
      <input
        readOnly
        value={url}
        aria-label={`Link to ${share.name}`}
        onFocus={(event) => event.target.select()}
      />
      <div className="share-foot">
        <small>{share.expires_at ? `Expires ${dateTime(share.expires_at)}` : 'Permanent'}</small>
        <span className="buttons">
          <CopyButton text={url} />
          <button
            className="danger"
            disabled={revoke.busy}
            onClick={() =>
              revoke.run(async () => {
                await api('DELETE', `/api/shares/${share.token}`)
                await queryClient.invalidateQueries()
              })
            }
          >
            Revoke
          </button>
        </span>
      </div>
      <ErrorText>{revoke.error}</ErrorText>
    </div>
  )
}

export function FolderInput(props: {
  value: string
  onChange: (value: string) => void
  placeholder?: string
  required?: boolean
}) {
  const folders = useQuery({
    queryKey: ['folders'],
    queryFn: () => api<string[]>('GET', '/api/folders'),
  })
  return (
    <>
      <input
        value={props.value}
        list="folders"
        placeholder={props.placeholder ?? 'Top level'}
        required={props.required}
        autoComplete="off"
        onChange={(event) => props.onChange(event.target.value)}
      />
      <datalist id="folders">
        {folders.data?.map((folder) => (
          <option key={folder} value={folder} />
        ))}
      </datalist>
    </>
  )
}

function EditSection({ file, onSaved }: { file: StoredFile; onSaved?: () => void }) {
  const queryClient = useQueryClient()
  const [name, setName] = useState(file.name)
  const [folder, setFolder] = useState(file.folder)
  const [note, setNote] = useState(file.note)
  const save = useAction()
  const changed = name !== file.name || folder !== file.folder || note !== file.note

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const done = await save.run(async () => {
      await api('PATCH', `/api/files/${file.id}`, { name, folder, note })
      await queryClient.invalidateQueries()
    })
    if (done) onSaved?.()
  }

  return (
    <section>
      <h3>Details</h3>
      <form onSubmit={submit}>
        <label>
          Name
          <input value={name} required onChange={(event) => setName(event.target.value)} />
        </label>
        <label>
          Folder
          <FolderInput value={folder} onChange={setFolder} />
        </label>
        <label>
          Note
          <textarea rows={2} value={note} onChange={(event) => setNote(event.target.value)} />
        </label>
        <ErrorText>{save.error}</ErrorText>
        <button type="submit" disabled={!changed || save.busy}>
          Save changes
        </button>
      </form>
    </section>
  )
}

function NewFolderDialog({ parent, onClose }: { parent: string; onClose: () => void }) {
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const submit = (event: FormEvent) => {
    event.preventDefault()
    const path = [parent, ...name.split('/')]
      .map((part) => part.trim())
      .filter(Boolean)
      .join('/')
    onClose()
    void navigate(folderLink(path))
  }
  return (
    <Dialog title="New folder" onClose={onClose}>
      <form onSubmit={submit}>
        <label>
          Name
          <input
            value={name}
            required
            autoFocus
            onChange={(event) => setName(event.target.value)}
          />
        </label>
        <p className="hint">The folder is kept once it has a file in it.</p>
        <button className="primary" type="submit">
          Open folder
        </button>
      </form>
    </Dialog>
  )
}

function HideSection({ folder }: { folder: string }) {
  const queryClient = useQueryClient()
  const change = useAction()
  const hidden = useHiddenFolders()
  if (!hidden.data) return null
  const parent = hidden.data.find((other) => folder.startsWith(`${other}/`))
  const isHidden = hidden.data.includes(folder)
  if (parent) {
    return (
      <section>
        <p className="hint">Hidden from agents, because {parent} is.</p>
      </section>
    )
  }
  return (
    <section>
      <button
        disabled={change.busy}
        onClick={() =>
          change.run(async () => {
            await api('POST', '/api/hidden-folders', { folder, hidden: !isHidden })
            await queryClient.invalidateQueries()
          })
        }
      >
        {isHidden ? 'Stop hiding from agents' : 'Hide from agents'}
      </button>
      <p className="hint">
        {isHidden
          ? "Agents can't see that this folder or anything in it exists."
          : 'Agents can see the names of files in here, but have to ask before reading them.'}
      </p>
      <ErrorText>{change.error}</ErrorText>
    </section>
  )
}

function FolderDialog({ folder, onClose }: { folder: string; onClose: () => void }) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [path, setPath] = useState(folder)
  const [confirming, setConfirming] = useState(false)
  const move = useAction()
  const remove = useAction()

  const leaveTo = async (destination: string) => {
    onClose()
    await navigate(folderLink(destination), { replace: true })
    await queryClient.invalidateQueries()
  }
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (await move.run(() => api('POST', '/api/folders/move', { from: folder, to: path }))) {
      await leaveTo(path)
    }
  }
  const trash = async () => {
    if (await remove.run(() => api('POST', '/api/folders/delete', { folder }))) {
      await leaveTo(folder.split('/').slice(0, -1).join('/'))
    }
  }

  return (
    <Dialog title={folder.split('/').at(-1)!} onClose={onClose}>
      <form onSubmit={submit}>
        <label>
          Folder path
          <FolderInput value={path} onChange={setPath} />
        </label>
        <p className="hint">Change the last part to rename it, or the start to move it.</p>
        <ErrorText>{move.error}</ErrorText>
        <button type="submit" disabled={path === folder || move.busy}>
          Save changes
        </button>
      </form>
      <HideSection folder={folder} />
      <section>
        {confirming ? (
          <button className="danger" disabled={remove.busy} onClick={trash}>
            Yes, move everything in it to the trash
          </button>
        ) : (
          <button className="danger" onClick={() => setConfirming(true)}>
            Delete folder
          </button>
        )}
        <p className="hint">
          This includes folders inside it. Links stop working, and each file can be restored for 30
          days.
        </p>
        <ErrorText>{remove.error}</ErrorText>
      </section>
    </Dialog>
  )
}
