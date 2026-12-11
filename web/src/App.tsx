import { useEffect, useState } from 'react'
import { Link, Route, Routes, useLocation } from 'react-router'
import { BotGamePage } from './BotGamePage.tsx'
import { CreditsPage } from './CreditsPage.tsx'
import { LoginPage } from './LoginPage.tsx'
import { PlayPage } from './PlayPage.tsx'
import { PracticePage } from './PracticePage.tsx'
import { RequireAuth } from './RequireAuth.tsx'
import { SettingsPage } from './SettingsPage.tsx'
import { SignupPage, type WelcomeState } from './SignupPage.tsx'
import { SiteHeader } from './SiteHeader.tsx'
import './App.css'

/** Asks the server which commit it is running: "dev" locally, a git SHA on Railway. */
function useServerCommit(): string {
  const [commit, setCommit] = useState('…')

  useEffect(() => {
    const controller = new AbortController()

    fetch('/api/version', { signal: controller.signal })
      .then((res) => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`)
        return res.json() as Promise<{ commit: string }>
      })
      .then((body) => setCommit(body.commit))
      .catch((err: unknown) => {
        if (controller.signal.aborted) return // component unmounted; nothing to do
        console.error('fetching /api/version failed:', err)
        setCommit('unavailable')
      })

    return () => controller.abort()
  }, [])

  return commit
}

/**
 * The page frame and the routes. Play (/), a game (/game/:id), practice and
 * settings need a session; log-in, sign-up and credits do not.
 */
export default function App() {
  const commit = useServerCommit()

  return (
    <div className="app">
      <SiteHeader />
      <WelcomeBanner />
      <Routes>
        <Route
          path="/"
          element={
            <RequireAuth>
              <PlayPage />
            </RequireAuth>
          }
        />
        <Route
          path="/game/:id"
          element={
            <RequireAuth>
              <BotGamePage />
            </RequireAuth>
          }
        />
        <Route
          path="/practice"
          element={
            <RequireAuth>
              <PracticePage />
            </RequireAuth>
          }
        />
        <Route
          path="/settings"
          element={
            <RequireAuth>
              <SettingsPage />
            </RequireAuth>
          }
        />
        <Route path="/login" element={<LoginPage />} />
        <Route path="/signup" element={<SignupPage />} />
        <Route path="/credits" element={<CreditsPage />} />
        <Route path="*" element={<NotFound />} />
      </Routes>
      <footer className="app-footer">
        <Link to="/credits">Credits</Link> · Commit: <code title={commit}>{shortCommit(commit)}</code>
      </footer>
    </div>
  )
}

/** Greets a new player by their generated handle and points them to Settings. */
function WelcomeBanner() {
  const location = useLocation()
  const [dismissed, setDismissed] = useState(false)
  const handle = (location.state as WelcomeState | null)?.welcome
  if (!handle || dismissed) return null

  return (
    <p className="welcome" role="status">
      Welcome, <strong>{handle}</strong>! That handle was picked for you; you can change it in{' '}
      <Link to="/settings">Settings</Link>.{' '}
      <button type="button" className="button button-quiet" onClick={() => setDismissed(true)}>
        Dismiss
      </button>
    </p>
  )
}

function NotFound() {
  return (
    <main className="page">
      <h1>Page not found</h1>
      <p className="page-note">
        <Link to="/">Back to the board</Link>
      </p>
    </main>
  )
}

/** A git SHA is 40 characters; the first 7 are enough to recognise it. */
function shortCommit(commit: string): string {
  return /^[0-9a-f]{40}$/.test(commit) ? commit.slice(0, 7) : commit
}
