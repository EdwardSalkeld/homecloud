import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Smartphone } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { api, type Device } from './api.ts'
import { CopyButton, Dialog, ErrorText, useAction } from './components.tsx'
import { date, dateTime } from './format.ts'

/** Phones that can add to the inbox from their share menu. */
export function DevicesSection() {
  const queryClient = useQueryClient()
  const remove = useAction()
  const [adding, setAdding] = useState(false)
  const devices = useQuery({
    queryKey: ['devices'],
    queryFn: () => api<Device[]>('GET', '/api/devices'),
  })
  return (
    <section className="settings">
      <div className="section-head">
        <h2>Send to the inbox</h2>
        <button onClick={() => setAdding(true)}>
          <Plus /> Add iPhone
        </button>
      </div>
      <ErrorText>{remove.error || devices.error?.message}</ErrorText>
      <ul className="rows">
        {devices.data?.map((device) => (
          <li key={device.id} className="row">
            <span className="row-main">
              <Smartphone />
              <span className="row-text">
                <span className="row-name">{device.label}</span>
                <small>
                  Added {date(device.created_at)} ·{' '}
                  {device.last_used_at ? `last used ${dateTime(device.last_used_at)}` : 'not used'}
                </small>
              </span>
            </span>
            <button
              className="danger"
              disabled={remove.busy}
              onClick={() =>
                remove.run(async () => {
                  await api('DELETE', `/api/devices/${device.id}`)
                  await queryClient.invalidateQueries()
                })
              }
            >
              Remove
            </button>
          </li>
        ))}
      </ul>
      <p className="hint">
        Puts Homecloud in an iPhone's share menu. The phone's token can add files to the inbox, but
        can't list or open anything.
      </p>
      {adding && <AddDeviceDialog onClose={() => setAdding(false)} />}
    </section>
  )
}

function AddDeviceDialog({ onClose }: { onClose: () => void }) {
  const queryClient = useQueryClient()
  const action = useAction()
  const [label, setLabel] = useState('iPhone')
  const [added, setAdded] = useState<{ token: string; url: string } | null>(null)
  const submit = (event: FormEvent) => {
    event.preventDefault()
    void action.run(async () => {
      setAdded(await api('POST', '/api/devices', { label }))
      await queryClient.invalidateQueries()
    })
  }
  return (
    <Dialog title="Add iPhone" onClose={onClose}>
      {added ? (
        <Steps {...added} />
      ) : (
        <form onSubmit={submit}>
          <label>
            Name
            <input
              value={label}
              required
              autoFocus
              onChange={(event) => setLabel(event.target.value)}
            />
          </label>
          <p className="hint">Do this on the phone itself, so you can copy and paste.</p>
          <ErrorText>{action.error}</ErrorText>
          <button className="primary" type="submit" disabled={action.busy}>
            Continue
          </button>
        </form>
      )}
    </Dialog>
  )
}

function Steps({ token, url }: { token: string; url: string }) {
  return (
    <>
      <p className="notice">Keep this open until you finish. The token isn't shown again.</p>
      <ol className="steps">
        <li>
          In the Shortcuts app, make a new shortcut called <strong>Send to Homecloud</strong>.
        </li>
        <li>
          Open its details and turn on <strong>Show in Share Sheet</strong>.
        </li>
        <li>
          Add the action <strong>Get Contents of URL</strong>, with this address:
          <Value label="Address" text={url} />
        </li>
        <li>
          Expand the action. Set Method to <strong>POST</strong>, and add a header called{' '}
          <strong>Authorization</strong> with this text:
          <Value label="Authorization" text={`Bearer ${token}`} />
        </li>
        <li>
          Set Request Body to <strong>Form</strong>. Add a field of type <strong>File</strong>, with{' '}
          <strong>file</strong> as its key and <strong>Shortcut Input</strong> as its value.
        </li>
        <li>
          Add the action <strong>Show Notification</strong>, showing{' '}
          <strong>Contents of URL</strong>.
        </li>
      </ol>
      <p className="hint">
        To use it, open a file, tap Share, then Send to Homecloud. The phone has to be at home or on
        Tailscale.
      </p>
    </>
  )
}

function Value({ label, text }: { label: string; text: string }) {
  return (
    <span className="copy-value">
      <input readOnly aria-label={label} value={text} onFocus={(event) => event.target.select()} />
      <CopyButton text={text} />
    </span>
  )
}
