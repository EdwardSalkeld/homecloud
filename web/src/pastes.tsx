import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { api, type StoredFile } from './api.ts'
import { CopyButton, Empty, ErrorText, FileIcon, useAction } from './components.tsx'
import { fileLink, folderLink, type Listing } from './files.tsx'
import { dateTime, pasteName, size } from './format.ts'
import { store } from './uploads.tsx'

// The server lets agents read what is in this folder, so its name is fixed.
const FOLDER = 'Pastes'
const MAX_BYTES = 1_000_000
const RECENT = 20

export function PastesPage() {
  const pastes = useQuery({
    queryKey: ['files', FOLDER],
    queryFn: () => api<Listing>('GET', `/api/files?folder=${FOLDER}`),
  })
  const files = pastes.data?.files.toSorted((a, b) => b.created_at.localeCompare(a.created_at))
  return (
    <>
      <div className="page-head">
        <h1>Pastes</h1>
      </div>
      <PasteForm />
      {pastes.isError && <ErrorText>{pastes.error.message}</ErrorText>}
      {files?.length === 0 && <Empty title="No pastes yet" />}
      {!!files?.length && (
        <section>
          <div className="section-head">
            <h2>Recent</h2>
            {files.length > RECENT && <Link to={folderLink(FOLDER)}>Show all {files.length}</Link>}
          </div>
          <ul className="rows">
            {files.slice(0, RECENT).map((file) => (
              <PasteRow key={file.id} file={file} />
            ))}
          </ul>
        </section>
      )}
    </>
  )
}

function PasteForm() {
  const queryClient = useQueryClient()
  const save = useAction()
  const [text, setText] = useState('')

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const done = await save.run(async () => {
      const file = new File([text], pasteName(text), { type: 'text/plain' })
      if (file.size > MAX_BYTES) {
        throw new Error(`Pastes can be up to ${size(MAX_BYTES)}. Upload this as a file instead.`)
      }
      await store(file, FOLDER, 'keep_both')
      await queryClient.invalidateQueries()
    })
    if (done) setText('')
  }

  return (
    <form className="paste-form" onSubmit={submit}>
      <textarea
        aria-label="Text to save"
        placeholder="Paste or type text here"
        rows={8}
        value={text}
        readOnly={save.busy}
        onChange={(event) => setText(event.target.value)}
      />
      <ErrorText>{save.error}</ErrorText>
      <button type="submit" className="primary" disabled={!text.trim() || save.busy}>
        {save.busy ? 'Saving' : 'Save paste'}
      </button>
    </form>
  )
}

function PasteRow({ file }: { file: StoredFile }) {
  return (
    <li className="row">
      <Link className="row-main" to={`/files/${file.id}`}>
        <FileIcon type={file.content_type} />
        <span className="row-text">
          <span className="row-name">{file.name}</span>
          <small>
            {file.agent && `${file.agent} · `}
            {dateTime(file.created_at)} · {size(file.size)}
          </small>
        </span>
      </Link>
      <CopyButton text={fileLink(file)} label="Copy link" />
    </li>
  )
}
