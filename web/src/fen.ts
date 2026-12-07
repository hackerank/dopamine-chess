// Reading the piece-placement field of a FEN string, e.g.
// "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR" (the start position).
// Ranks are listed from 8 down to 1; within a rank, files run a to h.
// Uppercase letters are white pieces, lowercase are black, digits are empty squares.

export type Color = 'white' | 'black'
export type PieceType = 'king' | 'queen' | 'rook' | 'bishop' | 'knight' | 'pawn'

export interface Piece {
  color: Color
  type: PieceType
}

export const FILES = ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h'] as const
export const RANKS = [1, 2, 3, 4, 5, 6, 7, 8] as const

export const START_PLACEMENT = 'rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR'

const PIECE_TYPES: Record<string, PieceType> = {
  k: 'king',
  q: 'queen',
  r: 'rook',
  b: 'bishop',
  n: 'knight',
  p: 'pawn',
}

/** Maps a square name such as "e1" to the piece on it. Empty squares are absent. */
export type Placement = Map<string, Piece>

/** Parses a FEN piece-placement field. Throws an Error if it is malformed. */
export function parsePlacement(field: string): Placement {
  const rows = field.split('/')
  if (rows.length !== 8) {
    throw new Error(`FEN placement needs 8 ranks, got ${rows.length}`)
  }

  const placement: Placement = new Map()
  rows.forEach((row, i) => {
    const rank = 8 - i // the first row in a FEN string is rank 8
    let file = 0
    for (const ch of row) {
      if (ch >= '1' && ch <= '8') {
        file += Number(ch)
        continue
      }
      const type = PIECE_TYPES[ch.toLowerCase()]
      if (type === undefined || file > 7) {
        throw new Error(`FEN rank ${rank} is invalid: "${row}"`)
      }
      const color: Color = ch === ch.toUpperCase() ? 'white' : 'black'
      placement.set(`${FILES[file]}${rank}`, { color, type })
      file += 1
    }
    if (file !== 8) {
      throw new Error(`FEN rank ${rank} covers ${file} squares, not 8: "${row}"`)
    }
  })
  return placement
}

/** The image for a piece, e.g. "/pieces/wK.svg". */
export function pieceImage(piece: Piece): string {
  const color = piece.color === 'white' ? 'w' : 'b'
  const letter = piece.type === 'knight' ? 'N' : piece.type[0].toUpperCase()
  return `/pieces/${color}${letter}.svg`
}

/**
 * True for light squares. A square's colour depends only on its name, never on
 * how the board is drawn: a1 is dark, h1 is light ("light on the right").
 */
export function isLightSquare(fileIndex: number, rank: number): boolean {
  return (fileIndex + rank) % 2 === 0
}

/** The piece-placement field of a full FEN string. */
export function placementOf(fen: string): string {
  return fen.split(' ')[0]
}

/** Writes a Placement back as a FEN piece-placement field. */
export function serializePlacement(placement: Placement): string {
  const rows: string[] = []
  for (let rank = 8; rank >= 1; rank--) {
    let row = ''
    let empty = 0
    for (const file of FILES) {
      const piece = placement.get(`${file}${rank}`)
      if (!piece) {
        empty += 1
        continue
      }
      if (empty > 0) row += String(empty)
      empty = 0
      const letter = Object.keys(PIECE_TYPES).find((k) => PIECE_TYPES[k] === piece.type) ?? 'p'
      row += piece.color === 'white' ? letter.toUpperCase() : letter
    }
    if (empty > 0) row += String(empty)
    rows.push(row)
  }
  return rows.join('/')
}

/**
 * Moves one piece for the optimistic update: from-square to to-square, with
 * the promotion piece if the UCI move names one. It knows no rules (castling
 * rooks and en passant captures are fixed when the server's FEN arrives).
 */
export function applyUciToPlacement(placementField: string, uci: string): string {
  const placement = parsePlacement(placementField)
  const from = uci.slice(0, 2)
  const to = uci.slice(2, 4)
  const piece = placement.get(from)
  if (!piece) return placementField

  placement.delete(from)
  const promotion = PIECE_TYPES[uci.slice(4, 5)]
  placement.set(to, promotion ? { color: piece.color, type: promotion } : piece)
  return serializePlacement(placement)
}

/** The square of color's king, if it is on the board. */
export function findKing(placement: Placement, color: Color): string | undefined {
  for (const [square, piece] of placement) {
    if (piece.type === 'king' && piece.color === color) return square
  }
  return undefined
}
