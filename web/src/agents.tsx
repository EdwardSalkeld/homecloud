import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { EyeOff, History } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api, type ReadFile, type ReadLogEntry, type ReadRequest } from './api.ts'
import { Empty, ErrorText, FileIcon, useAction } from './components.tsx'
import { DAY, FolderInput, HOUR } from './files.tsx'
import { dateTime, duration, size } from './format.ts'

const count = (files: number) => `${files} file${files === 1 ? '' : 's'}`

/** Requests waiting for an answer, and those giving access now. */
export function useReads() {
  const reads = useQuery({
    queryKey: ['reads'],
    queryFn: () => api<ReadRequest[]>('GET', '/api/reads'),
  })
  return {
    error: reads.error,
    pending: reads.data?.filter((read) => read.status === 'pending') ?? [],
    active: reads.data?.filter((read) => read.status === 'approved') ?? [],
  }
}

export function AgentsPage() {
  const { error, pending, active } = useReads()
  return (
    <>
      <div className="page-head">
        <h1>What agents can see</h1>
        <Link to="/agents/history" className="button">
          <History /> History
        </Link>
      </div>
      <ErrorText>{error?.message}</ErrorText>
      {pending.length > 0 && (
        <section className="settings">
          <h2>Waiting for you</h2>
          <ReadList reads={pending} />
        </section>
      )}
      <section className="settings">
        <h2>Files they can read now</h2>
        {active.length ? <ReadList reads={active} /> : <p className="hint">None.</p>}
      </section>
      <HiddenFolders />
    </>
  )
}

function ReadList({ reads }: { reads: ReadRequest[] }) {
  return (
    <ul className="rows">
      {reads.map((read) => {
        const allowed = read.files.filter((file) => read.status === 'pending' || file.allowed)
        return (
          <li key={read.id} className="row">
            <Link className="row-main" to={`/reads/${read.id}`}>
              <span className="row-text">
                <span className="row-name">
                  {read.agent}: {count(allowed.length)}
                </span>
                <small>{read.reason}</small>
                <small>
                  {read.status === 'pending'
                    ? `Asked ${dateTime(read.created_at)}`
                    : `Until ${dateTime(read.expires_at!)}`}
                </small>
              </span>
            </Link>
            {read.status === 'approved' && <StopButton id={read.id} />}
          </li>
        )
      })}
    </ul>
  )
}

function StopButton({ id }: { id: string }) {
  const queryClient = useQueryClient()
  const stop = useAction()
  return (
    <>
      <button
        className="danger"
        disabled={stop.busy}
        onClick={() =>
          stop.run(async () => {
            await api('POST', `/api/reads/${id}/end`)
            await queryClient.invalidateQueries()
          })
        }
      >
        Stop
      </button>
      <ErrorText>{stop.error}</ErrorText>
    </>
  )
}

export function useHiddenFolders() {
  return useQuery({
    queryKey: ['hidden-folders'],
    queryFn: () => api<string[]>('GET', '/api/hidden-folders'),
  })
}

function HiddenFolders() {
  const queryClient = useQueryClient()
  const change = useAction()
  const [folder, setFolder] = useState('')
  const hidden = useHiddenFolders()
  const set = (folder: string, hidden: boolean) =>
    change.run(async () => {
      await api('POST', '/api/hidden-folders', { folder, hidden })
      await queryClient.invalidateQueries()
    })
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (await set(folder, true)) setFolder('')
  }
  return (
    <section className="settings">
      <h2>Hidden folders</h2>
      <p>
        Agents can see the name, folder, size and dates of every file, except pastes and anything in
        these folders. They can't see notes, and have to ask you before reading a file.
      </p>
      <ErrorText>{change.error || hidden.error?.message}</ErrorText>
      <ul className="rows">
        {hidden.data?.map((folder) => (
          <li key={folder} className="row">
            <span className="row-main">
              <EyeOff />
              <span className="row-text">
                <span className="row-name">{folder}</span>
              </span>
            </span>
            <button disabled={change.busy} onClick={() => set(folder, false)}>
              Stop hiding
            </button>
          </li>
        ))}
      </ul>
      <form className="hide-form" onSubmit={submit}>
        <label>
          Folder to hide
          <FolderInput value={folder} required placeholder="Private" onChange={setFolder} />
        </label>
        <button type="submit" disabled={change.busy}>
          Hide
        </button>
      </form>
    </section>
  )
}

const CLOSED = {
  dismissed: 'You dismissed this request. Nothing was read.',
  withdrawn: 'This request was withdrawn. Nothing was read.',
  ended: 'Access has ended.',
}

export function ReadRequestPage() {
  const { id } = useParams()
  const request = useQuery({
    queryKey: ['reads', id],
    queryFn: () => api<ReadRequest>('GET', `/api/reads/${id}`),
  })
  if (request.isPending) return null
  if (request.isError) return <ErrorText>{request.error.message}</ErrorText>
  const { data } = request
  return (
    <div className="request">
      <h1>
        {data.status === 'pending'
          ? `Let ${data.agent} read ${data.files.length === 1 ? 'this file' : 'these files'}?`
          : 'Read request'}
      </h1>
      <p className="reason">{data.reason}</p>
      <p className="meta">
        {data.agent} asked {dateTime(data.created_at)}
      </p>
      {data.status === 'pending' ? (
        <Decision request={data} />
      ) : (
        <>
          <p className="notice">
            {data.status === 'approved'
              ? `${data.agent} can read the ticked files until ${dateTime(data.expires_at!)}.`
              : CLOSED[data.status]}
          </p>
          <ul className="rows">
            {data.files.map((file) => (
              <FileChoice key={file.id} file={file} checked={file.allowed} />
            ))}
          </ul>
          {data.status === 'approved' && (
            <div className="buttons">
              <StopButton id={data.id} />
            </div>
          )}
        </>
      )}
    </div>
  )
}

/** A file to tick, or if there is no onChange, whether it was. */
function FileChoice(props: { file: ReadFile; checked: boolean; onChange?: () => void }) {
  const { file, checked, onChange } = props
  return (
    <li className="row choice">
      <label className="row-main">
        <input type="checkbox" checked={checked} disabled={!onChange} onChange={onChange} />
        <FileIcon type={file.content_type} />
        <span className="row-text">
          <span className="row-name">{file.name}</span>
          <small>
            {file.folder || 'Files'} · {size(file.size)}
            {!file.available && ' · no longer available to agents'}
          </small>
        </span>
      </label>
      <a
        href={`/files/${file.id}`}
        target="_blank"
        rel="noreferrer"
        aria-label={`Open ${file.name}`}
      >
        Open
      </a>
    </li>
  )
}

function Decision({ request }: { request: ReadRequest }) {
  const queryClient = useQueryClient()
  const action = useAction()
  const [seconds, setSeconds] = useState(request.seconds)
  const [chosen, setChosen] = useState<ReadonlySet<string>>(
    () => new Set(request.files.filter((file) => file.available).map((file) => file.id)),
  )
  const toggle = (id: string) =>
    setChosen((chosen) => {
      const next = new Set(chosen)
      if (!next.delete(id)) next.add(id)
      return next
    })
  const decide = (path: string, body?: unknown) =>
    action.run(async () => {
      try {
        await api('POST', `/api/reads/${request.id}/${path}`, body)
      } finally {
        // Also shows what happened if it was decided somewhere else.
        await queryClient.invalidateQueries()
      }
    })
  const choices = [...new Set([HOUR, DAY, 7 * DAY, request.seconds])].sort((a, b) => a - b)
  return (
    <>
      <ul className="rows">
        {request.files.map((file) => (
          <FileChoice
            key={file.id}
            file={file}
            checked={chosen.has(file.id)}
            onChange={file.available ? () => toggle(file.id) : undefined}
          />
        ))}
      </ul>
      <label>
        For
        <select value={seconds} onChange={(event) => setSeconds(Number(event.target.value))}>
          {choices.map((choice) => (
            <option key={choice} value={choice}>
              {duration(choice)}
            </option>
          ))}
        </select>
      </label>
      <p className="hint">
        What an agent reads also goes to the AI service that runs it. Stopping access later doesn't
        take that back.
      </p>
      <div className="buttons">
        <button
          className="primary"
          disabled={action.busy || chosen.size === 0}
          onClick={() => decide('approve', { file_ids: [...chosen], seconds })}
        >
          Allow {count(chosen.size)}
        </button>
        <button disabled={action.busy} onClick={() => decide('dismiss')}>
          Dismiss
        </button>
      </div>
      <ErrorText>{action.error}</ErrorText>
    </>
  )
}

function describe({ event, agent, files }: ReadLogEntry): string {
  const what = count(files.length)
  switch (event) {
    case 'requested':
      return `${agent} asked to read ${what}`
    case 'approved':
      return `You let ${agent} read ${what}`
    case 'dismissed':
      return `You dismissed ${agent}'s request for ${what}`
    case 'withdrawn':
      return `${agent} withdrew its request for ${what}`
    case 'ended':
      return `You stopped ${agent} reading ${what}`
    case 'read':
      return `${agent} read a file`
  }
}

export function ReadHistoryPage() {
  const log = useInfiniteQuery({
    queryKey: ['read-log'],
    queryFn: ({ pageParam }) => api<ReadLogEntry[]>('GET', `/api/read-log?before=${pageParam}`),
    initialPageParam: 0,
    // The server sends 500 at a time.
    getNextPageParam: (page) => (page.length < 500 ? undefined : page.at(-1)!.id),
  })
  const entries = log.data?.pages.flat() ?? []
  return (
    <>
      <div className="page-head">
        <h1>What agents have read</h1>
        <Link to="/agents" className="button">
          Access now
        </Link>
      </div>
      <ErrorText>{log.error?.message}</ErrorText>
      {log.isSuccess && entries.length === 0 && <Empty title="Nothing has been read" />}
      <ul className="rows log">
        {entries.map((entry) => (
          <li key={entry.id} className="row">
            <span className="row-main">
              <span className="row-text">
                <span className="row-name">{describe(entry)}</span>
                <small>
                  {dateTime(entry.at)}
                  {entry.event === 'approved' && ` · until ${dateTime(entry.expires_at!)}`}
                </small>
                {entry.event === 'requested' && <small>“{entry.reason}”</small>}
                <small>{entry.files.join(', ')}</small>
              </span>
            </span>
          </li>
        ))}
      </ul>
      {log.hasNextPage && (
        <button disabled={log.isFetchingNextPage} onClick={() => log.fetchNextPage()}>
          Show older
        </button>
      )}
    </>
  )
}
