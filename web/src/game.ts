// Small, pure helpers for the game screen: the URL hash, the move list and the
// result banner. No React here, so they are easy to reason about on their own.

import type { GameStatus } from './api.ts'
import type { Color } from './fen.ts'

/** A stable key for a move list, used to cache the server's answers. */
export function keyOf(moves: string[]): string {
  return moves.join(',')
}

/** "#e2e4,e7e5" → ["e2e4", "e7e5"]. The server validates the moves. */
export function parseHash(hash: string): string[] {
  return hash
    .replace(/^#/, '')
    .split(',')
    .map((m) => m.trim())
    .filter((m) => m !== '')
}

/** ["e2e4", "e7e5"] → "#e2e4,e7e5"; an empty game has no hash. */
export function formatHash(moves: string[]): string {
  return moves.length === 0 ? '' : `#${keyOf(moves)}`
}

export interface MoveRow {
  number: number
  white: string
  black?: string
}

/** Pairs SAN moves into numbered rows: 1. e4 e5, 2. Nf3 ... */
export function pairMoves(san: string[]): MoveRow[] {
  const rows: MoveRow[] = []
  for (let i = 0; i < san.length; i += 2) {
    rows.push({ number: i / 2 + 1, white: san[i], black: san[i + 1] })
  }
  return rows
}

const DRAW_REASONS: Record<Exclude<GameStatus, 'playing' | 'checkmate'>, string> = {
  stalemate: 'stalemate',
  threefold: 'threefold repetition',
  'fifty-move': 'the fifty-move rule',
  'insufficient-material': 'insufficient material',
}

/** The game-over banner text, or null while the game goes on. */
export function resultMessage(status: GameStatus, winner: Color | null): string | null {
  if (status === 'playing') return null
  if (status === 'checkmate') return `Checkmate. ${capitalize(winner ?? 'nobody')} wins.`
  return `Draw by ${DRAW_REASONS[status]}.`
}

export function capitalize(word: string): string {
  return word.charAt(0).toUpperCase() + word.slice(1)
}

/**
 * The result banner for a game against an engine, from the player's side:
 * "Checkmate. You win.", "You resigned. Stockfish wins.", "Draw by stalemate."
 */
export function botGameResult(
  status: GameStatus | 'resigned',
  result: '1-0' | '0-1' | '1/2-1/2' | null,
  you: Color,
  engineName: string,
): string | null {
  if (status === 'playing' || result === null) return null
  if (result === '1/2-1/2') return status === 'resigned' ? 'Draw.' : resultMessage(status, null)
  const youWon = (result === '1-0') === (you === 'white')
  if (status === 'resigned') return youWon ? `${engineName} resigned. You win.` : `You resigned. ${engineName} wins.`
  return youWon ? 'Checkmate. You win.' : `Checkmate. ${engineName} wins.`
}
