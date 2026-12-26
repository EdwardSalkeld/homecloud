import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, type StoredFile, type Suggestion } from './api.ts'
import { Empty, ErrorText, useAction } from './components.tsx'
import {
  FileList,
  folderLink,
  FolderInput,
  Preview,
  UploadArea,
  UploadButton,
  useTrash,
  type Listing,
} from './files.tsx'
import { dateTime, size } from './format.ts'

// The server puts files from other devices here, so its name is fixed.
const FOLDER = 'Inbox'

const sortLink = (file: StoredFile) => `/inbox/${file.id}`

/** Files waiting to be sorted, longest wait first. */
export function useInbox() {
  const listing = useQuery({
    queryKey: ['files', FOLDER],
    queryFn: () => api<Listing>('GET', `/api/files?folder=${FOLDER}`),
  })
  const files = listing.data?.files.toSorted((a, b) => a.created_at.localeCompare(b.created_at))
  return { listing, files }
}

function useSuggestions() {
  const suggestions = useQuery({
    queryKey: ['suggestions'],
    queryFn: () => api<Suggestion[]>('GET', '/api/suggestions'),
  })
  return (file: StoredFile) => suggestions.data?.find(({ file_id }) => file_id === file.id)
}

const describe = ({ agent, folder, name }: Suggestion) => `${agent} suggests ${folder}/${name}`

export function InboxPage() {
  const suggestionFor = useSuggestions()
  const navigate = useNavigate()
  const { listing, files } = useInbox()
  const folders = listing.data?.folders ?? []
  return (
    <UploadArea folder={FOLDER}>
      <div className="page-head">
        <h1>Inbox</h1>
        <div className="buttons">
          <UploadButton folder={FOLDER} primary={!files?.length} />
          {files?.[0] && (
            <Link className="button primary" to={sortLink(files[0])}>
              Sort files
            </Link>
          )}
        </div>
      </div>
      {listing.isError && <ErrorText>{listing.error.message}</ErrorText>}
      {files?.length === 0 && folders.length === 0 && (
        <Empty title="Nothing to sort">
          Files sent from your phone wait here. <Link to="/settings">Set up a phone</Link>
        </Empty>
      )}
      {folders.length > 0 && (
        <p className="notice">
          There {folders.length === 1 ? 'is a folder' : `are ${folders.length} folders`} in here
          too. <Link to={folderLink(FOLDER)}>Open in Files</Link>
        </p>
      )}
      {files && (
        <FileList
          files={files}
          detail={(file) => {
            const suggestion = suggestionFor(file)
            return suggestion && describe(suggestion)
          }}
          onOpen={(file) => void navigate(sortLink(file))}
        />
      )}
    </UploadArea>
  )
}

export function SortPage() {
  const { id } = useParams()
  const { listing, files } = useInbox()
  if (listing.isPending) return null
  if (listing.isError) return <ErrorText>{listing.error.message}</ErrorText>
  const index = files!.findIndex((file) => file.id === id)
  const file = files![index]
  if (!file) {
    return (
      <Empty title="This file isn't in the inbox">
        <Link to="/inbox">Back to the inbox</Link>
      </Empty>
    )
  }
  const next = files![index + 1] ?? files!.find((other) => other !== file)
  return (
    <div className="sort-page">
      <div className="page-head">
        <h1>{file.name}</h1>
        <span className="meta">
          {index + 1} of {files!.length} in the <Link to="/inbox">inbox</Link>
        </span>
      </div>
      <div className="sort">
        <div className="sort-preview">
          <Preview file={file} />
          <p className="meta">
            {size(file.size)}, added {file.agent && `by ${file.agent} `}
            {dateTime(file.created_at)}
            {file.modified_at && `, last changed ${dateTime(file.modified_at)}`} ·{' '}
            <a href={`/api/files/${file.id}/download`}>Download</a>
          </p>
        </div>
        <SortForm key={file.id} file={file} next={next} />
      </div>
    </div>
  )
}

function SortForm({ file, next }: { file: StoredFile; next?: StoredFile }) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [name, setName] = useState(file.name)
  const [folder, setFolder] = useState('')
  const [note, setNote] = useState(file.note)
  const save = useAction()
  const trash = useTrash(file)
  const suggestion = useSuggestions()(file)
  const recent = useQuery({
    queryKey: ['folders', 'recent'],
    queryFn: () => api<string[]>('GET', '/api/folders/recent'),
  })

  const leave = async () => {
    await navigate(next ? sortLink(next) : '/inbox')
    await queryClient.invalidateQueries()
  }
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const done = await save.run(() => api('PATCH', `/api/files/${file.id}`, { name, folder, note }))
    if (done) await leave()
  }

  return (
    <form onSubmit={submit}>
      {suggestion && (
        <div className="suggestion">
          <span>{describe(suggestion)}</span>
          <button
            type="button"
            onClick={() => {
              setFolder(suggestion.folder)
              setName(suggestion.name)
            }}
          >
            Use this
          </button>
        </div>
      )}
      <label>
        Name
        <input value={name} required onChange={(event) => setName(event.target.value)} />
      </label>
      <label>
        Folder
        <FolderInput
          value={folder}
          required
          placeholder="Finance/Statements"
          onChange={setFolder}
        />
      </label>
      {!!recent.data?.length && (
        <div className="recent" role="group" aria-label="Recent folders">
          {recent.data.map((path) => (
            <button
              key={path}
              type="button"
              aria-pressed={path === folder}
              onClick={() => setFolder(path)}
            >
              {path}
            </button>
          ))}
        </div>
      )}
      <label>
        Note
        <textarea rows={2} value={note} onChange={(event) => setNote(event.target.value)} />
      </label>
      <ErrorText>{save.error || trash.error}</ErrorText>
      <div className="buttons">
        <button type="submit" className="primary" disabled={save.busy}>
          {next ? 'File and next' : 'File it'}
        </button>
        {next && (
          <Link className="button" to={sortLink(next)}>
            Skip
          </Link>
        )}
        <button
          type="button"
          className="danger"
          disabled={trash.busy}
          onClick={() => trash.run(leave)}
        >
          Trash
        </button>
      </div>
    </form>
  )
}
