// The browser's only door to the rules: POST /api/position.
// The server replays the whole move list and says what the position is.

import type { Color } from './fen.ts'

export type GameStatus =
  | 'playing'
  | 'checkmate'
  | 'stalemate'
  | 'threefold'
  | 'fifty-move'
  | 'insufficient-material'

/** A 200 answer from POST /api/position. */
export interface ServerPosition {
  fen: string
  turn: Color
  legalMoves: string[]
  san: string[]
  check: boolean
  status: GameStatus
  winner: Color | null
}

/** A 4xx answer. index and move are present when one move was the problem. */
export interface Rejection {
  error: string
  index?: number
  move?: string
}

export type PositionResult =
  | { ok: true; position: ServerPosition }
  | { ok: false; rejection: Rejection }

/**
 * Asks the server to replay moves. Resolves with the position or the server's
 * rejection; rejects only when the server can't be reached or answers 5xx.
 */
export async function postPosition(moves: string[], signal?: AbortSignal): Promise<PositionResult> {
  const res = await fetch('/api/position', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ moves }),
    signal,
  })

  if (res.ok) {
    return { ok: true, position: (await res.json()) as ServerPosition }
  }
  if (res.status >= 400 && res.status < 500) {
    return { ok: false, rejection: (await res.json()) as Rejection }
  }
  throw new Error(`POST /api/position: HTTP ${res.status}`)
}
