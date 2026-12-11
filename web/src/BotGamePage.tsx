import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { ApiError, NETWORK_ERROR, botTurn, getGame, playGameMove, resignGame, type BotGame } from './api.ts'
import { Board, type BoardInteraction } from './Board.tsx'
import { applyUciToPlacement, findKing, parsePlacement, placementOf } from './fen.ts'
import { botGameResult } from './game.ts'
import { MoveList } from './MoveList.tsx'
import { PromotionPicker } from './PromotionPicker.tsx'

interface Notice {
  text: string
  /** Offer a Retry button for the engine's turn. */
  retry?: boolean
}

const messageOf = (err: unknown) => (err instanceof ApiError ? err.message : NETWORK_ERROR)

/**
 * A game against an engine (/game/:id). Everything shown is the server's
 * answer: the board is the server's FEN (plus, for a moment, the move just
 * sent), and the server decides whose turn it is and what is legal.
 */
export function BotGamePage() {
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const [game, setGame] = useState<BotGame | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [pending, setPending] = useState<string | null>(null) // our move, sent but not yet answered
  const [thinking, setThinking] = useState(false)
  const [notice, setNotice] = useState<Notice | null>(null)
  const [promotion, setPromotion] = useState<{ from: string; to: string } | null>(null)
  const [botRetry, setBotRetry] = useState(0)
  // The engine turn already requested ("gameId/ply"), so one turn is asked for once.
  const asked = useRef<string | null>(null)

  // Load the game.
  useEffect(() => {
    let cancelled = false
    getGame(id)
      .then((g) => {
        if (!cancelled) setGame(g)
      })
      .catch((err: unknown) => {
        if (!cancelled) setLoadError(messageOf(err))
      })
    return () => {
      cancelled = true
    }
  }, [id])

  // On the engine's turn, ask for its move. This also runs when the page loads
  // on the engine's turn, so a refresh never leaves a game stuck; the server's
  // bot-turn is idempotent, so asking twice is harmless.
  useEffect(() => {
    if (!game || game.status !== 'playing' || game.turn === game.you) return
    const key = `${game.id}/${game.ply}`
    if (asked.current === key) return
    asked.current = key
    setThinking(true)
    botTurn(game.id, game.ply)
      .then((g) => setGame(g))
      .catch(async (err: unknown) => {
        asked.current = null
        if (err instanceof ApiError && err.status === 409) {
          // The game moved on (another tab, a resignation): show where it is now.
          setGame(await getGame(game.id).catch(() => game))
          return
        }
        setNotice({ text: messageOf(err), retry: true })
      })
      .finally(() => setThinking(false))
  }, [game, botRetry])

  if (loadError) {
    return (
      <main className="page">
        <h1>{loadError}</h1>
        <p className="page-note">
          <Link to="/">Back to Play</Link>
        </p>
      </main>
    )
  }
  if (!game) return <p className="page-note">Loading the game…</p>

  const current = game // narrowed for the handlers below

  async function send(uci: string) {
    setPending(uci)
    setNotice(null)
    try {
      setGame(await playGameMove(current.id, current.ply, uci))
    } catch (err) {
      setNotice({ text: messageOf(err) }) // the server's own words
      if (err instanceof ApiError && err.status === 409) {
        setGame(await getGame(current.id).catch(() => current))
      }
    } finally {
      setPending(null)
    }
  }

  function handleBoardMove(from: string, to: string) {
    const candidates = current.legalMoves.filter((m) => m.startsWith(from + to))
    if (candidates.length === 0) return
    if (candidates.some((m) => m.length === 5)) {
      setPromotion({ from, to }) // ask which piece first
      return
    }
    void send(candidates[0])
  }

  async function resign() {
    if (!window.confirm('Resign this game?')) return
    setNotice(null)
    try {
      setGame(await resignGame(current.id))
    } catch (err) {
      setNotice({ text: messageOf(err) })
    }
  }

  const placement = pending ? applyUciToPlacement(placementOf(game.fen), pending) : placementOf(game.fen)
  const lastMove = pending ?? game.uci.at(-1) ?? null
  const checkSquare = game.check && !pending ? (findKing(parsePlacement(placement), game.turn) ?? null) : null
  const resultText = botGameResult(game.status, game.result, game.you, game.bot.name)
  const yourTurn = game.status === 'playing' && game.turn === game.you
  const engineLabel = `${game.bot.name} · ${game.bot.levelLabel}`

  // The board accepts a move only on your turn, with nothing in flight: two
  // quick clicks can never send two moves (and the server would refuse the second).
  const interaction: BoardInteraction | null =
    yourTurn && !pending && !thinking && !promotion && game.legalMoves.length > 0
      ? { turn: game.you, legalMoves: game.legalMoves, onMove: handleBoardMove }
      : null

  let statusText: string
  if (resultText) statusText = resultText
  else if (pending) statusText = 'Sending your move…'
  else if (thinking || !yourTurn) statusText = `${game.bot.name} is thinking…`
  else statusText = `Your move${game.check ? ', in check' : ''}.`

  const you = game.you === 'white' ? game.white : game.black
  const opponent = game.you === 'white' ? game.black : game.white

  return (
    <main className="game">
      <section className="board-area" aria-busy={thinking || pending !== null}>
        <p className="player-line">
          {opponent.handle} <span className="player-detail">({engineLabel})</span>
        </p>
        <Board
          key={game.ply}
          placement={placement}
          orientation={game.you}
          interaction={interaction}
          lastMove={lastMove}
          checkSquare={checkSquare}
        />
        <p className="player-line">
          {you.handle} <span className="player-detail">(you, {game.you})</span>
        </p>
        {promotion && (
          <PromotionPicker
            color={game.you}
            onPick={(piece) => {
              setPromotion(null)
              void send(promotion.from + promotion.to + piece)
            }}
            onCancel={() => setPromotion(null)}
          />
        )}
      </section>

      <aside className="side-panel">
        <p className="game-opponent">
          Playing <strong>{engineLabel}</strong>
        </p>
        <p className={`game-status${resultText ? ' game-over' : ''}${thinking ? ' thinking' : ''}`} role="status">
          {statusText}
        </p>
        {game.lastPlayedBy === 'fallback' && game.status === 'playing' && (
          <p className="page-note">The engine didn't answer in time, so a random legal move was played.</p>
        )}
        {notice && (
          <p className="notice" role="alert">
            {notice.text}{' '}
            {notice.retry && (
              <button type="button" className="button button-quiet" onClick={() => setBotRetry((n) => n + 1)}>
                Retry
              </button>
            )}
          </p>
        )}

        <MoveList san={game.san} />

        <div className="controls">
          {game.status === 'playing' ? (
            <button type="button" className="button" onClick={resign}>
              Resign
            </button>
          ) : (
            <button type="button" className="button button-primary" onClick={() => navigate('/')}>
              New game
            </button>
          )}
        </div>
      </aside>
    </main>
  )
}
