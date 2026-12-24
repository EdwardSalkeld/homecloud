import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api, type LogEntry, type ShareRequest } from './api.ts'
import { Empty, ErrorText, FileIcon, useAction } from './components.tsx'
import { DURATIONS, ShareLink, TitleInput } from './files.tsx'
import { dateTime, duration, size } from './format.ts'
import { useShareOrigin } from './session.ts'

/** Files agents want shared, above the list of links. */
export function PendingRequests() {
  const requests = useQuery({
    queryKey: ['requests'],
    queryFn: () => api<ShareRequest[]>('GET', '/api/requests'),
  })
  if (requests.isError) return <ErrorText>{requests.error.message}</ErrorText>
  if (!requests.data?.length) return null
  return (
    <section className="settings">
      <h2>Waiting for you</h2>
      <ul className="rows">
        {requests.data.map((request) => (
          <li key={request.id} className="row">
            <Link className="row-main" to={`/requests/${request.id}`}>
              <FileIcon type={request.content_type} />
              <span className="row-text">
                <span className="row-name">{request.name}</span>
                <small>
                  {request.agent} asked {dateTime(request.created_at)}
                </small>
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}

const CLOSED = {
  dismissed: 'You dismissed this request. Nothing was shared.',
  withdrawn: 'This request was withdrawn. Nothing was shared.',
  ended: 'The link has expired or been revoked.',
  deleted: 'The file is in the trash, so it can’t be shared.',
}

export function RequestPage() {
  const { id } = useParams()
  const request = useQuery({
    queryKey: ['requests', id],
    queryFn: () => api<ShareRequest>('GET', `/api/requests/${id}`),
  })
  if (request.isPending) return null
  if (request.isError) return <ErrorText>{request.error.message}</ErrorText>
  const { data } = request
  return (
    <div className="request">
      <h1>{data.status === 'pending' ? 'Share this file?' : 'Share request'}</h1>
      <div className="row-main">
        <FileIcon type={data.content_type} />
        <span className="row-text">
          <strong className="row-name">{data.name}</strong>
          <small>
            {size(data.size)} · {data.agent} asked {dateTime(data.created_at)}
          </small>
        </span>
      </div>
      {data.reason && <p className="reason">{data.reason}</p>}
      {data.status === 'pending' && <Decision request={data} />}
      {data.share && <ShareLink share={data.share} />}
      {data.status in CLOSED && (
        <p className="notice">{CLOSED[data.status as keyof typeof CLOSED]}</p>
      )}
    </div>
  )
}

function Decision({ request }: { request: ShareRequest }) {
  const queryClient = useQueryClient()
  const action = useAction()
  const [seconds, setSeconds] = useState(request.seconds)
  const [title, setTitle] = useState(request.title)
  const choices = DURATIONS.some((choice) => choice.seconds === request.seconds)
    ? DURATIONS
    : [{ label: duration(request.seconds), seconds: request.seconds }, ...DURATIONS]
  const decide = (path: string, body?: unknown) =>
    action.run(async () => {
      try {
        await api('POST', `/api/requests/${request.id}/${path}`, body)
      } finally {
        // Also shows what happened if it was decided somewhere else.
        await queryClient.invalidateQueries()
      }
    })
  return (
    <>
      <a className="button" href={`/api/files/${request.file_id}/download`}>
        <Download /> Download to check
      </a>
      <TitleInput value={title} onChange={setTitle} name={request.name} />
      <label>
        Link lasts
        <select value={seconds} onChange={(event) => setSeconds(Number(event.target.value))}>
          {choices.map((choice) => (
            <option key={choice.seconds} value={choice.seconds}>
              {choice.label}
            </option>
          ))}
        </select>
      </label>
      <p className="hint">Anyone with the link will be able to open the file.</p>
      <div className="buttons">
        <button
          className="primary"
          disabled={action.busy}
          onClick={() => decide('approve', { seconds, title })}
        >
          Approve
        </button>
        <button disabled={action.busy} onClick={() => decide('dismiss')}>
          Dismiss
        </button>
      </div>
      <ErrorText>{action.error}</ErrorText>
    </>
  )
}

function describe({ event, agent }: LogEntry): string {
  switch (event) {
    case 'requested':
      return `${agent} asked to share this`
    case 'approved':
      return `You approved ${agent}'s request`
    case 'dismissed':
      return `You dismissed ${agent}'s request`
    case 'withdrawn':
      return `${agent} withdrew this`
    case 'created':
      return 'You created a link'
    case 'revoked':
      return 'You revoked the link'
    case 'expired':
      return 'The link expired'
  }
}

export function HistoryPage() {
  const origin = useShareOrigin()
  const log = useInfiniteQuery({
    queryKey: ['share-log'],
    queryFn: ({ pageParam }) => api<LogEntry[]>('GET', `/api/share-log?before=${pageParam}`),
    initialPageParam: 0,
    // The server sends 500 at a time.
    getNextPageParam: (page) => (page.length < 500 ? undefined : page.at(-1)!.id),
  })
  const entries = log.data?.pages.flat() ?? []
  return (
    <>
      <div className="page-head">
        <h1>Sharing history</h1>
        <Link to="/links" className="button">
          Active links
        </Link>
      </div>
      {log.isError && <ErrorText>{log.error.message}</ErrorText>}
      {log.isSuccess && entries.length === 0 && <Empty title="Nothing has been shared" />}
      <ul className="rows log">
        {entries.map((entry) => (
          <li key={entry.id} className="row">
            <span className="row-main">
              <span className="row-text">
                <span className="row-name">{entry.name}</span>
                <small>
                  {describe(entry)} · {dateTime(entry.at)}
                  {(entry.event === 'created' || entry.event === 'approved') &&
                    entry.expires_at &&
                    ` · until ${dateTime(entry.expires_at)}`}
                </small>
                {entry.reason && <small>“{entry.reason}”</small>}
                {entry.token && (
                  <small>
                    {origin}/{entry.token}
                  </small>
                )}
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
