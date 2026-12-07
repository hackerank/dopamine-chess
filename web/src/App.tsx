import { useEffect, useState } from 'react'
import { postPosition, type ServerPosition } from './api.ts'
import { Board, type BoardInteraction, type Orientation } from './Board.tsx'
import { START_PLACEMENT, applyUciToPlacement, findKing, parsePlacement, placementOf, type Color } from './fen.ts'
import { capitalize, formatHash, keyOf, parseHash, resultMessage } from './game.ts'
import { MoveList } from './MoveList.tsx'
import { PromotionPicker } from './PromotionPicker.tsx'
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

interface Notice {
  text: string
  /** Offer a Retry button (the server could not be reached). */
  retry?: boolean
}

interface PendingPromotion {
  from: string
  to: string
  color: Color
}

/**
 * A pass-and-play game. The only game state is the list of UCI moves (also kept
 * in the URL hash, so a reload restores the game). Everything on screen is
 * either that list or the server's answer for it.
 */
export default function App() {
  const [moves, setMoves] = useState<string[]>(() => parseHash(window.location.hash))
  // The server's answers, keyed by move list, so "Take back" is instant.
  const [positions, setPositions] = useState<Map<string, ServerPosition>>(() => new Map())
  const [notice, setNotice] = useState<Notice | null>(null)
  const [retryCount, setRetryCount] = useState(0)
  const [orientation, setOrientation] = useState<Orientation>('white')
  const [promotion, setPromotion] = useState<PendingPromotion | null>(null)
  const commit = useServerCommit()

  const key = keyOf(moves)
  const current = positions.get(key) // undefined while we wait for the server
  const previous = moves.length > 0 ? positions.get(keyOf(moves.slice(0, -1))) : undefined
  const lastMove = moves.at(-1) ?? null

  // Ask the server about any move list it hasn't described yet.
  useEffect(() => {
    if (positions.has(key)) return
    const controller = new AbortController()

    postPosition(moves, controller.signal)
      .then((result) => {
        if (result.ok) {
          setPositions((prev) => new Map(prev).set(key, result.position))
          return
        }
        const { error, index, move } = result.rejection
        if (index !== undefined) {
          // Keep every move before the rejected one.
          setMoves(moves.slice(0, index))
          setNotice({ text: `Move ${index + 1} (${move}) was rejected: ${error}.` })
        } else {
          setMoves([])
          setNotice({ text: `The server could not load that game (${error}), so a new one has started.` })
        }
      })
      .catch(() => {
        if (controller.signal.aborted) return // superseded by a newer move list
        if (previous) {
          setMoves(moves.slice(0, -1))
          setNotice({ text: "Couldn't reach the server, so that move was undone." })
        } else {
          setNotice({ text: "Couldn't reach the server.", retry: true })
        }
      })

    return () => controller.abort()
  }, [key, moves, positions, previous, retryCount])

  // Mirror the moves into the URL hash. replaceState keeps the Back button for
  // leaving the page rather than stepping through moves.
  useEffect(() => {
    const hash = formatHash(moves)
    if (window.location.hash !== hash) {
      const url = hash === '' ? window.location.pathname + window.location.search : hash
      window.history.replaceState(null, '', url)
    }
  }, [moves])

  // Someone edited or pasted the URL hash: load that game.
  useEffect(() => {
    const onHashChange = () => {
      setMoves(parseHash(window.location.hash))
      setNotice(null)
      setPromotion(null)
    }
    window.addEventListener('hashchange', onHashChange)
    return () => window.removeEventListener('hashchange', onHashChange)
  }, [])

  // What the board shows: the server's position, or (while waiting) the previous
  // one with the newest move applied optimistically.
  let placement = START_PLACEMENT
  if (current) {
    placement = placementOf(current.fen)
  } else if (previous && lastMove) {
    placement = applyUciToPlacement(placementOf(previous.fen), lastMove)
  }

  const checkSquare = current?.check ? findKing(parsePlacement(placement), current.turn) ?? null : null
  const gameOverText = current ? resultMessage(current.status, current.winner) : null

  function playMove(uci: string) {
    setNotice(null)
    setMoves((prev) => [...prev, uci])
  }

  function handleBoardMove(from: string, to: string) {
    if (!current) return
    const candidates = current.legalMoves.filter((m) => m.startsWith(from + to))
    if (candidates.length === 0) return
    if (candidates.some((m) => m.length === 5)) {
      setPromotion({ from, to, color: current.turn }) // ask which piece first
      return
    }
    playMove(candidates[0])
  }

  function takeBack() {
    setNotice(null)
    setPromotion(null)
    setMoves((prev) => prev.slice(0, -1))
  }

  function newGame() {
    setNotice(null)
    setPromotion(null)
    setMoves([])
  }

  const interaction: BoardInteraction | null =
    current && current.status === 'playing' && !promotion
      ? { turn: current.turn, legalMoves: current.legalMoves, onMove: handleBoardMove }
      : null

  let statusText = 'Waiting for the server…'
  if (current) {
    statusText = gameOverText ?? `${capitalize(current.turn)} to move${current.check ? ', in check' : ''}.`
  }

  return (
    <div className="app">
      <header className="app-header">
        <h1>Dopamine Chess</h1>
      </header>

      <main className="game">
        <section className="board-area">
          {/* A new move list remounts the board, which clears any selection. */}
          <Board
            key={key}
            placement={placement}
            orientation={orientation}
            interaction={interaction}
            lastMove={lastMove}
            checkSquare={checkSquare}
          />
          {promotion && (
            <PromotionPicker
              color={promotion.color}
              onPick={(piece) => {
                setPromotion(null)
                playMove(promotion.from + promotion.to + piece)
              }}
              onCancel={() => setPromotion(null)}
            />
          )}
        </section>

        <aside className="side-panel">
          <p className={`game-status${gameOverText ? ' game-over' : ''}`} role="status">
            {statusText}
          </p>

          {notice && (
            <p className="notice" role="alert">
              {notice.text}{' '}
              {notice.retry && (
                <button type="button" className="button button-quiet" onClick={() => setRetryCount((n) => n + 1)}>
                  Retry
                </button>
              )}
            </p>
          )}

          <MoveList san={current?.san ?? previous?.san ?? []} />

          <div className="controls">
            <button type="button" className="button" onClick={takeBack} disabled={moves.length === 0}>
              Take back
            </button>
            <button type="button" className="button" onClick={newGame} disabled={moves.length === 0}>
              New game
            </button>
            <button
              type="button"
              className="button"
              onClick={() => setOrientation((o) => (o === 'white' ? 'black' : 'white'))}
            >
              Flip board
            </button>
          </div>
        </aside>
      </main>

      <footer className="app-footer">
        Commit: <code title={commit}>{shortCommit(commit)}</code>
      </footer>
    </div>
  )
}

/** A git SHA is 40 characters; the first 7 are enough to recognise it. */
function shortCommit(commit: string): string {
  return /^[0-9a-f]{40}$/.test(commit) ? commit.slice(0, 7) : commit
}
