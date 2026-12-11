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

// ---- Accounts ----

/** The signed-in account, as GET /api/me returns it. */
export interface User {
  id: string
  handle: string
  email: string | null
  phone: string | null
  createdAt: string
}

/** A non-2xx answer. message is the server's own words, shown to the person as is. */
export class ApiError extends Error {
  readonly status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

/** What we say when there is no answer at all (not a reason the server gave). */
export const NETWORK_ERROR = "Couldn't reach the server. Check your connection and try again."

/**
 * Sends JSON to the API and returns the parsed body (null for 204). The
 * browser adds our Origin and the session cookie itself, which is what the
 * server's cross-site check and session middleware look for.
 */
async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, NETWORK_ERROR)
  }

  if (res.status === 204) return null as T
  const data: unknown = await res.json().catch(() => null)
  if (!res.ok) {
    const message =
      data && typeof data === 'object' && 'error' in data && typeof data.error === 'string'
        ? data.error
        : `The server answered ${res.status}.`
    throw new ApiError(res.status, message)
  }
  return data as T
}

export interface Credentials {
  identifier: string
  countryCode: string
  password: string
}

/** The current user, or null when not logged in. */
export async function getMe(): Promise<User | null> {
  try {
    return await request<User>('GET', '/api/me')
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) return null
    throw err
  }
}

export const signup = (c: Credentials) => request<User>('POST', '/api/auth/signup', c)
export const login = (c: Credentials) => request<User>('POST', '/api/auth/login', c)
// Logout sends an empty JSON object: the server only accepts JSON for state changes.
export const logout = () => request<null>('POST', '/api/auth/logout', {})
export const renameMe = (handle: string) => request<User>('PATCH', '/api/me', { handle })
export const changePassword = (currentPassword: string, newPassword: string) =>
  request<null>('POST', '/api/me/password', { currentPassword, newPassword })

// ---- Engine games ----

export interface BotLevel {
  id: string
  label: string
}

/** An engine opponent, as GET /api/bots lists it. */
export interface Bot {
  id: string
  handle: string
  engine: string
  name: string
  description: string
  version: string
  online: boolean
  levels: BotLevel[]
}

export interface BotList {
  bots: Bot[]
  enginesEnabled: boolean
}

export interface GamePlayer {
  id: string
  handle: string
  isBot: boolean
}

export type GameResult = '1-0' | '0-1' | '1/2-1/2'

/** A game against an engine, as its player sees it. The server replays the moves. */
export interface BotGame {
  id: string
  white: GamePlayer
  black: GamePlayer
  you: Color
  bot: { engine: string; name: string; level: string; levelLabel: string }
  uci: string[]
  san: string[]
  fen: string
  turn: Color
  check: boolean
  status: GameStatus | 'resigned'
  result: GameResult | null
  /** Present (non-empty) only on your turn in a game in progress. */
  legalMoves: string[]
  /** Moves played so far: the ply of the next move. */
  ply: number
  lastPlayedBy: 'human' | 'bot' | 'fallback' | null
}

export type ColorChoice = Color | 'random'

export const listBots = () => request<BotList>('GET', '/api/bots')
export const createGame = (botId: string, level: string, color: ColorChoice) =>
  request<BotGame>('POST', '/api/games', { botId, level, color })
export const getGame = (id: string) => request<BotGame>('GET', `/api/games/${encodeURIComponent(id)}`)
export const playGameMove = (id: string, ply: number, move: string) =>
  request<BotGame>('POST', `/api/games/${encodeURIComponent(id)}/moves`, { ply, move })
export const botTurn = (id: string, ply: number) =>
  request<BotGame>('POST', `/api/games/${encodeURIComponent(id)}/bot-turn`, { ply })
export const resignGame = (id: string) => request<BotGame>('POST', `/api/games/${encodeURIComponent(id)}/resign`, {})
