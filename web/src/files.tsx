import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ChevronRight,
  Download,
  Folder as FolderIcon,
  FolderPlus,
  Link2,
  Pencil,
  Upload,
} from 'lucide-react'
import { useRef, useState, type DragEvent, type FormEvent } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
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
import { date, dateTime, size } from './format.ts'
import { useShareOrigin } from './session.ts'
import { useUploads } from './uploads.tsx'

type Listing = { folders: Folder[]; files: StoredFile[] }

const folderLink = (path: string) => (path ? `/?folder=${encodeURIComponent(path)}` : '/')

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
      <ul className="rows">
        {results.data?.map((file) => (
          <FileRow key={file.id} file={file} showFolder onOpen={() => setOpen(file)} />
        ))}
      </ul>
      {open && <FileDialog file={open} onClose={() => setOpen(null)} />}
    </>
  )
}

function FolderView({ folder }: { folder: string }) {
  const { add } = useUploads()
  const toast = useToast()
  const picker = useRef<HTMLInputElement>(null)
  const [openFile, setOpenFile] = useState<StoredFile | null>(null)
  const [dialog, setDialog] = useState<'new-folder' | 'edit-folder' | null>(null)
  const [dragging, setDragging] = useState(false)
  const listing = useQuery({
    queryKey: ['files', folder],
    queryFn: () => api<Listing>('GET', `/api/files?folder=${encodeURIComponent(folder)}`),
  })

  const drop = (event: DragEvent) => {
    event.preventDefault()
    setDragging(false)
    const files: File[] = []
    let folders = false
    for (const item of event.dataTransfer.items) {
      if (item.webkitGetAsEntry()?.isDirectory) folders = true
      else {
        const file = item.getAsFile()
        if (file) files.push(file)
      }
    }
    if (folders) toast({ text: "Folders can't be dropped here. Open one and drop its files." })
    add(files, folder)
  }

  const parts = folder ? folder.split('/') : []
  const empty = listing.data?.folders.length === 0 && listing.data.files.length === 0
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
      onDrop={drop}
    >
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
            className="icon"
            aria-label="New folder"
            title="New folder"
            onClick={() => setDialog('new-folder')}
          >
            <FolderPlus />
          </button>
          <button className="primary" onClick={() => picker.current?.click()}>
            <Upload /> Upload
          </button>
          <input
            ref={picker}
            type="file"
            multiple
            hidden
            aria-label="Choose files to upload"
            onChange={(event) => {
              add([...(event.target.files ?? [])], folder)
              event.target.value = ''
            }}
          />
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
      <ul className="rows">
        {listing.data?.folders.map((child) => (
          <li key={child.path} className="row">
            <Link className="row-main" to={folderLink(child.path)}>
              <FolderIcon className="folder-icon" />
              <span className="row-text">
                <span className="row-name">{child.name}</span>
                <small>
                  {child.files} file{child.files === 1 ? '' : 's'}, {size(child.size)}
                </small>
              </span>
              <ChevronRight className="row-chevron" aria-hidden />
            </Link>
          </li>
        ))}
        {listing.data?.files.map((file) => (
          <FileRow key={file.id} file={file} onOpen={() => setOpenFile(file)} />
        ))}
      </ul>

      {openFile && <FileDialog file={openFile} onClose={() => setOpenFile(null)} />}
      {dialog === 'new-folder' && (
        <NewFolderDialog parent={folder} onClose={() => setDialog(null)} />
      )}
      {dialog === 'edit-folder' && <FolderDialog folder={folder} onClose={() => setDialog(null)} />}
    </div>
  )
}

function FileRow(props: { file: StoredFile; showFolder?: boolean; onOpen: () => void }) {
  const { file } = props
  return (
    <li className="row">
      <button className="row-main" onClick={props.onOpen}>
        <FileIcon type={file.content_type} />
        <span className="row-text">
          <span className="row-name">{file.name}</span>
          <small>
            {props.showFolder && `${file.folder || 'Files'} · `}
            {size(file.size)} · {date(file.created_at)}
            {file.note && ` · ${file.note}`}
          </small>
        </span>
        {file.links > 0 && (
          <span className="badge">
            <Link2 aria-hidden /> Shared
          </span>
        )}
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
  )
}

function FileDialog({ file, onClose }: { file: StoredFile; onClose: () => void }) {
  const queryClient = useQueryClient()
  const toast = useToast()
  const remove = useAction()

  const trash = async () => {
    const done = await remove.run(() => api('DELETE', `/api/files/${file.id}`))
    if (!done) return
    onClose()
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

  return (
    <Dialog title={file.name} onClose={onClose}>
      <p className="meta">
        {size(file.size)}, added {dateTime(file.created_at)}
      </p>
      <a className="button primary wide" href={`/api/files/${file.id}/download`}>
        <Download /> Download
      </a>
      <ShareSection file={file} />
      <EditSection file={file} onSaved={onClose} />
      <section>
        <button className="danger" disabled={remove.busy} onClick={trash}>
          Move to trash
        </button>
        <p className="hint">Any links stop working. You can restore the file for 30 days.</p>
        <ErrorText>{remove.error}</ErrorText>
      </section>
    </Dialog>
  )
}

const HOUR = 60 * 60
const DURATIONS = [
  { label: '1 hour', seconds: HOUR },
  { label: '1 day', seconds: 24 * HOUR },
  { label: '7 days', seconds: 7 * 24 * HOUR },
  { label: '30 days', seconds: 30 * 24 * HOUR },
]

function ShareSection({ file }: { file: StoredFile }) {
  const queryClient = useQueryClient()
  const [seconds, setSeconds] = useState(7 * 24 * HOUR)
  const create = useAction()
  const shares = useQuery({
    queryKey: ['shares'],
    queryFn: () => api<Share[]>('GET', '/api/shares'),
  })
  const links = shares.data?.filter((share) => share.file_id === file.id) ?? []

  const share = () =>
    create.run(async () => {
      await api('POST', `/api/files/${file.id}/shares`, { seconds })
      await queryClient.invalidateQueries()
    })

  return (
    <section>
      <h3>Public link</h3>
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

export function ShareLink({ share, showName }: { share: Share; showName?: boolean }) {
  const queryClient = useQueryClient()
  const revoke = useAction()
  const origin = useShareOrigin()
  const url = `${origin}/${share.token}`
  return (
    <div className="share">
      {showName && <strong className="row-name">{share.name}</strong>}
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

function FolderInput(props: { value: string; onChange: (value: string) => void }) {
  const folders = useQuery({
    queryKey: ['folders'],
    queryFn: () => api<string[]>('GET', '/api/folders'),
  })
  return (
    <>
      <input
        value={props.value}
        list="folders"
        placeholder="Top level"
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

function EditSection({ file, onSaved }: { file: StoredFile; onSaved: () => void }) {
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
    if (done) onSaved()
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
