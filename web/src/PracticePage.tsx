import { useEffect, useState } from 'react'
import { postPosition, type ServerPosition } from './api.ts'
import { Board, type BoardInteraction, type Orientation } from './Board.tsx'
import { START_PLACEMENT, applyUciToPlacement, findKing, parsePlacement, placementOf, type Color } from './fen.ts'
import { capitalize, formatHash, keyOf, parseHash, resultMessage } from './game.ts'
import { MoveList } from './MoveList.tsx'
import { PromotionPicker } from './PromotionPicker.tsx'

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
 * A pass-and-play game on one device (/practice). The only game state is the
 * list of UCI moves (also kept in the URL hash, so a reload restores the
 * game). Everything on screen is either that list or the server's answer for it.
 */
export function PracticePage() {
  const [moves, setMoves] = useState<string[]>(() => parseHash(window.location.hash))
  // The server's answers, keyed by move list, so "Take back" is instant.
  const [positions, setPositions] = useState<Map<string, ServerPosition>>(() => new Map())
  const [notice, setNotice] = useState<Notice | null>(null)
  const [retryCount, setRetryCount] = useState(0)
  const [orientation, setOrientation] = useState<Orientation>('white')
  const [promotion, setPromotion] = useState<PendingPromotion | null>(null)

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
  // leaving the page rather than stepping through moves, and passing the
  // current history.state along keeps React Router's own bookkeeping intact.
  useEffect(() => {
    const hash = formatHash(moves)
    if (window.location.hash !== hash) {
      const url = hash === '' ? window.location.pathname + window.location.search : hash
      window.history.replaceState(window.history.state, '', url)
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
  )
}
