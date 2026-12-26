import {
  MutationCache,
  QueryCache,
  QueryClient,
  QueryClientProvider,
  useQuery,
} from '@tanstack/react-query'
import { ClipboardList, Files, Inbox, Link2, Search, Settings, Trash2 } from 'lucide-react'
import { StrictMode, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import {
  BrowserRouter,
  NavLink,
  Navigate,
  Route,
  Routes,
  useLocation,
  useNavigate,
} from 'react-router-dom'
import { AgentsPage, ReadHistoryPage, ReadRequestPage, useReads } from './agents.tsx'
import { ApiError } from './api.ts'
import { ErrorText, ToastProvider, UploadPanel } from './components.tsx'
import { FilePage, FilesPage } from './files.tsx'
import { InboxPage, SortPage, useInbox } from './inbox.tsx'
import { HistoryPage, RequestPage } from './requests.tsx'
import { EnrolPage, LinksPage, LoginPage, SettingsPage, TrashPage } from './pages.tsx'
import { PastesPage } from './pastes.tsx'
import { sessionQuery } from './session.ts'
import './style.css'
import { UploadsProvider } from './uploads.tsx'

const onError = (error: unknown) => {
  if (error instanceof ApiError && error.status === 401) {
    queryClient.setQueryData(sessionQuery.queryKey, null)
  }
}
const queryClient = new QueryClient({
  queryCache: new QueryCache({ onError }),
  mutationCache: new MutationCache({ onError }),
  defaultOptions: {
    queries: {
      retry: (failures, error) =>
        failures < 2 && !(error instanceof ApiError && error.status >= 400 && error.status < 500),
    },
  },
})

const NAVIGATION = [
  { to: '/', label: 'Files', icon: Files },
  { to: '/inbox', label: 'Inbox', icon: Inbox },
  { to: '/pastes', label: 'Pastes', icon: ClipboardList },
  { to: '/links', label: 'Links', icon: Link2 },
  { to: '/trash', label: 'Trash', icon: Trash2 },
  { to: '/settings', label: 'Settings', icon: Settings },
]

function SearchBox() {
  const navigate = useNavigate()
  const { pathname, search } = useLocation()
  const query = pathname === '/' ? (new URLSearchParams(search).get('q') ?? '') : ''
  const [text, setText] = useState(query)
  useEffect(() => setText(query), [query])
  useEffect(() => {
    const wanted = text.trim()
    if (wanted === query) return
    const timer = setTimeout(
      () => void navigate(wanted ? `/?q=${encodeURIComponent(wanted)}` : '/', { replace: !!query }),
      250,
    )
    return () => clearTimeout(timer)
  }, [text, query, navigate])
  return (
    <label className="search">
      <Search aria-hidden />
      <input
        type="search"
        placeholder="Search files"
        aria-label="Search files"
        value={text}
        onChange={(event) => setText(event.target.value)}
      />
    </label>
  )
}

function InboxCount() {
  const count = useInbox().files?.length
  return count ? <span className="count">{count}</span> : null
}

function ReadCount() {
  const count = useReads().pending.length
  return count ? (
    <span className="count" title="Agents asking to read files">
      {count}
    </span>
  ) : null
}

function App() {
  const session = useQuery(sessionQuery)
  if (session.isPending) return null
  if (session.isError) {
    return (
      <main className="gate">
        <ErrorText>{session.error.message}</ErrorText>
        <button onClick={() => session.refetch()}>Try again</button>
      </main>
    )
  }
  if (!session.data) return <LoginPage />
  return (
    <UploadsProvider maxBytes={session.data.max_file_bytes}>
      <header className="top">
        <NavLink to="/" className="brand">
          <img src="/favicon.svg" alt="" width="28" height="28" />
          <span>Homecloud</span>
        </NavLink>
        <SearchBox />
        <nav className="tabs" aria-label="Main">
          {NAVIGATION.map(({ to, label, icon: Icon }) => (
            <NavLink key={to} to={to} end={to === '/'}>
              <Icon aria-hidden /> <span>{label}</span>
              {to === '/inbox' && <InboxCount />}
              {to === '/settings' && <ReadCount />}
            </NavLink>
          ))}
        </nav>
      </header>
      <main className="page">
        <Routes>
          <Route path="/" element={<FilesPage />} />
          <Route path="/files/:id" element={<FilePage />} />
          <Route path="/inbox" element={<InboxPage />} />
          <Route path="/inbox/:id" element={<SortPage />} />
          <Route path="/pastes" element={<PastesPage />} />
          <Route path="/links" element={<LinksPage />} />
          <Route path="/links/history" element={<HistoryPage />} />
          <Route path="/requests/:id" element={<RequestPage />} />
          <Route path="/agents" element={<AgentsPage />} />
          <Route path="/agents/history" element={<ReadHistoryPage />} />
          <Route path="/reads/:id" element={<ReadRequestPage />} />
          <Route path="/trash" element={<TrashPage />} />
          <Route path="/settings" element={<SettingsPage />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </main>
      <UploadPanel />
    </UploadsProvider>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <ToastProvider>
        <BrowserRouter>
          <Routes>
            <Route path="/enrol" element={<EnrolPage />} />
            <Route path="*" element={<App />} />
          </Routes>
        </BrowserRouter>
      </ToastProvider>
    </QueryClientProvider>
  </StrictMode>,
)
