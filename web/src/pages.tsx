import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Bot, History, KeyRound, Plus } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useReads } from './agents.tsx'
import { api, type Agent, type Login, type Passkey, type Share, type StoredFile } from './api.ts'
import { Dialog, Empty, ErrorText, FileIcon, useAction, useToast } from './components.tsx'
import { DevicesSection } from './devices.tsx'
import { ShareLink } from './files.tsx'
import { date, dateTime, device, size, trashExpiry } from './format.ts'
import { addPasskey, enrol, logIn } from './passkeys.ts'
import { PendingRequests } from './requests.tsx'

export function LoginPage() {
  const queryClient = useQueryClient()
  const action = useAction()
  return (
    <main className="gate">
      <img src="/favicon.svg" alt="" width="56" height="56" />
      <h1>Homecloud</h1>
      <button
        className="primary"
        disabled={action.busy}
        onClick={() =>
          action.run(async () => {
            await logIn()
            await queryClient.resetQueries()
          })
        }
      >
        <KeyRound /> Log in with a passkey
      </button>
      <ErrorText>{action.error}</ErrorText>
    </main>
  )
}

export function EnrolPage() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const action = useAction()
  const [token] = useState(() => window.location.hash.slice(1))
  const [label, setLabel] = useState(() => device(navigator.userAgent))

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const done = await action.run(() => enrol(token, label))
    if (!done) return
    await navigate('/', { replace: true })
    await queryClient.resetQueries()
  }
  return (
    <main className="gate">
      <img src="/favicon.svg" alt="" width="56" height="56" />
      <h1>Register a passkey</h1>
      {token ? (
        <form onSubmit={submit}>
          <label>
            Name for this passkey
            <input value={label} required onChange={(event) => setLabel(event.target.value)} />
          </label>
          <button className="primary" type="submit" disabled={action.busy}>
            <KeyRound /> Register passkey
          </button>
          <ErrorText>{action.error}</ErrorText>
        </form>
      ) : (
        <p>This link is incomplete. Run the enrol command again and open the whole link.</p>
      )}
    </main>
  )
}

export function LinksPage() {
  const shares = useQuery({
    queryKey: ['shares'],
    queryFn: () => api<Share[]>('GET', '/api/shares'),
  })
  return (
    <>
      <div className="page-head">
        <h1>Public links</h1>
        <Link to="/links/history" className="button">
          <History /> History
        </Link>
      </div>
      <PendingRequests />
      {shares.isError && <ErrorText>{shares.error.message}</ErrorText>}
      {shares.data?.length === 0 && (
        <Empty title="No active links">Open a file to create one.</Empty>
      )}
      <div className="share-list">
        {shares.data?.map((share) => (
          <ShareLink key={share.token} share={share} showName />
        ))}
      </div>
    </>
  )
}

export function TrashPage() {
  const queryClient = useQueryClient()
  const toast = useToast()
  const [purging, setPurging] = useState<StoredFile | null>(null)
  const action = useAction()
  const trash = useQuery({
    queryKey: ['trash'],
    queryFn: () => api<StoredFile[]>('GET', '/api/trash'),
  })
  const restore = (file: StoredFile) =>
    action.run(async () => {
      const restored = await api<StoredFile>('POST', `/api/files/${file.id}/restore`)
      await queryClient.invalidateQueries()
      toast({ text: `Restored ${restored.name} to ${restored.folder || 'Files'}` })
    })
  return (
    <>
      <div className="page-head">
        <h1>Trash</h1>
      </div>
      {trash.isError && <ErrorText>{trash.error.message}</ErrorText>}
      {!purging && <ErrorText>{action.error}</ErrorText>}
      {trash.data?.length === 0 && (
        <Empty title="The trash is empty">Deleted files stay here for 30 days.</Empty>
      )}
      <ul className="rows">
        {trash.data?.map((file) => (
          <li key={file.id} className="row trash-row">
            <span className="row-main">
              <FileIcon type={file.content_type} />
              <span className="row-text">
                <span className="row-name">{file.name}</span>
                <small>
                  {file.folder || 'Files'} · {size(file.size)} · deleted for good on{' '}
                  {date(trashExpiry(file.deleted_at!))}
                </small>
              </span>
            </span>
            <span className="buttons">
              <button disabled={action.busy} onClick={() => restore(file)}>
                Restore
              </button>
              <button className="danger" onClick={() => setPurging(file)}>
                Delete now
              </button>
            </span>
          </li>
        ))}
      </ul>
      {purging && (
        <Dialog title="Delete for good?" onClose={() => setPurging(null)}>
          <p>
            <strong className="row-name">{purging.name}</strong> will be deleted now and can't be
            restored from here.
          </p>
          <ErrorText>{action.error}</ErrorText>
          <button
            className="danger"
            disabled={action.busy}
            onClick={async () => {
              const done = await action.run(() => api('DELETE', `/api/trash/${purging.id}`))
              if (!done) return
              setPurging(null)
              await queryClient.invalidateQueries()
            }}
          >
            Delete for good
          </button>
        </Dialog>
      )}
    </>
  )
}

export function SettingsPage() {
  const queryClient = useQueryClient()
  const action = useAction()
  const [adding, setAdding] = useState(false)
  const reads = useReads()
  const passkeys = useQuery({
    queryKey: ['passkeys'],
    queryFn: () => api<Passkey[]>('GET', '/api/passkeys'),
  })
  const logins = useQuery({
    queryKey: ['logins'],
    queryFn: () => api<Login[]>('GET', '/api/sessions'),
  })
  const agents = useQuery({
    queryKey: ['agents'],
    queryFn: () => api<Agent[]>('GET', '/api/agents'),
  })
  const change = (work: () => Promise<unknown>) =>
    action.run(async () => {
      await work()
      await queryClient.invalidateQueries()
    })
  return (
    <>
      <div className="page-head">
        <h1>Settings</h1>
        <button onClick={() => change(() => api('POST', '/api/auth/logout'))}>Log out</button>
      </div>
      <ErrorText>
        {action.error || passkeys.error?.message || logins.error?.message || agents.error?.message}
      </ErrorText>

      {reads.pending.length > 0 && (
        <p className="notice">
          <Link to="/agents">
            {reads.pending.length === 1
              ? 'An agent is asking to read files'
              : `Agents have ${reads.pending.length} requests to read files`}
          </Link>
        </p>
      )}
      <section className="settings">
        <div className="section-head">
          <h2>Passkeys</h2>
          <button onClick={() => setAdding(true)}>
            <Plus /> Add passkey
          </button>
        </div>
        {passkeys.data?.length === 1 && (
          <p className="notice">
            You have one passkey. Add a second, on another device or in a password manager, so
            losing one doesn't lock you out.
          </p>
        )}
        <ul className="rows">
          {passkeys.data?.map((passkey) => (
            <li key={passkey.id} className="row">
              <span className="row-main">
                <KeyRound />
                <span className="row-text">
                  <span className="row-name">{passkey.label}</span>
                  <small>
                    Added {date(passkey.created_at)}
                    {passkey.last_used_at && ` · last used ${date(passkey.last_used_at)}`}
                    {passkey.current && ' · used for this login'}
                  </small>
                </span>
              </span>
              {passkeys.data.length > 1 && (
                <button
                  className="danger"
                  disabled={action.busy}
                  onClick={() => change(() => api('DELETE', `/api/passkeys/${passkey.id}`))}
                >
                  Remove
                </button>
              )}
            </li>
          ))}
        </ul>
        <p className="hint">Removing a passkey logs out every device that used it.</p>
      </section>

      <section className="settings">
        <h2>Logged-in devices</h2>
        <ul className="rows">
          {logins.data?.map((login) => (
            <li key={login.id} className="row">
              <span className="row-main">
                <span className="row-text">
                  <span className="row-name">{device(login.user_agent)}</span>
                  <small>
                    {login.current ? 'This device' : `Last used ${dateTime(login.last_used_at)}`}
                  </small>
                </span>
              </span>
              {!login.current && (
                <button
                  disabled={action.busy}
                  onClick={() => change(() => api('DELETE', `/api/sessions/${login.id}`))}
                >
                  Log out
                </button>
              )}
            </li>
          ))}
        </ul>
      </section>

      <DevicesSection />

      {!!agents.data?.length && (
        <section className="settings">
          <div className="section-head">
            <h2>Agents</h2>
            <Link to="/agents" className="button">
              What they can see
            </Link>
          </div>
          <ul className="rows">
            {agents.data.map((agent) => (
              <li key={agent.id} className="row">
                <span className="row-main">
                  <Bot />
                  <span className="row-text">
                    <span className="row-name">{agent.label}</span>
                    <small>
                      Added {date(agent.created_at)} ·{' '}
                      {agent.last_used_at
                        ? `last used ${dateTime(agent.last_used_at)}`
                        : 'not used'}
                    </small>
                  </span>
                </span>
                <button
                  className="danger"
                  disabled={action.busy}
                  onClick={() => change(() => api('DELETE', `/api/agents/${agent.id}`))}
                >
                  Remove
                </button>
              </li>
            ))}
          </ul>
          <p className="hint">
            An agent can add files to its own folder, see the names of others, and ask to share or
            read them. Removing one stops its token working. Links you approved carry on.
          </p>
        </section>
      )}
      {adding && <AddPasskeyDialog onClose={() => setAdding(false)} />}
    </>
  )
}

function AddPasskeyDialog({ onClose }: { onClose: () => void }) {
  const queryClient = useQueryClient()
  const action = useAction()
  const [label, setLabel] = useState('')
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!(await action.run(() => addPasskey(label)))) return
    onClose()
    await queryClient.invalidateQueries()
  }
  return (
    <Dialog title="Add passkey" onClose={onClose}>
      <form onSubmit={submit}>
        <label>
          Name
          <input
            value={label}
            required
            autoFocus
            placeholder="Phone, Bitwarden, security key"
            onChange={(event) => setLabel(event.target.value)}
          />
        </label>
        <ErrorText>{action.error}</ErrorText>
        <button className="primary" type="submit" disabled={action.busy}>
          Continue
        </button>
      </form>
    </Dialog>
  )
}
