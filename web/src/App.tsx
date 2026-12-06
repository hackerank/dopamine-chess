import { useEffect, useState } from 'react'
import { Board, type Orientation } from './Board.tsx'
import { START_PLACEMENT } from './fen.ts'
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

export default function App() {
  const [orientation, setOrientation] = useState<Orientation>('white')
  const commit = useServerCommit()

  // A git SHA is 40 characters; the first 7 are enough to recognise it.
  const shortCommit = /^[0-9a-f]{40}$/.test(commit) ? commit.slice(0, 7) : commit

  return (
    <div className="app">
      <header className="app-header">
        <h1>Dopamine Chess</h1>
      </header>

      <main className="app-main">
        <Board placement={START_PLACEMENT} orientation={orientation} />
        <button
          type="button"
          className="button"
          onClick={() => setOrientation((o) => (o === 'white' ? 'black' : 'white'))}
        >
          Flip board
        </button>
      </main>

      <footer className="app-footer">
        Commit: <code title={commit}>{shortCommit}</code>
      </footer>
    </div>
  )
}
