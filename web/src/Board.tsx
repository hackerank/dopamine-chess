import { useMemo, useRef, useState, type PointerEvent } from 'react'
import {
  FILES,
  RANKS,
  isLightSquare,
  parsePlacement,
  pieceImage,
  type Color,
  type Placement,
} from './fen.ts'
import './Board.css'

export type Orientation = 'white' | 'black'

/** Present only when the side to move may move; the board is read-only otherwise. */
export interface BoardInteraction {
  turn: Color
  /** UCI moves the server says are legal. Nothing else can be played. */
  legalMoves: string[]
  onMove: (from: string, to: string) => void
}

interface BoardProps {
  /** The FEN piece-placement field to draw. */
  placement: string
  /** Which side sits at the bottom of the screen. */
  orientation: Orientation
  interaction?: BoardInteraction | null
  /** The last move played (UCI), to highlight its two squares. */
  lastMove?: string | null
  /** The square of a king in check. */
  checkSquare?: string | null
}

interface Drag {
  from: string
  pointerId: number
  startX: number
  startY: number
  x: number
  y: number
  /** False until the pointer travels a few pixels: until then it is a click. */
  moved: boolean
  /** The piece was already selected when pressed; a click then deselects it. */
  wasSelected: boolean
  squareSize: number
}

// Pixels the pointer must travel before a press becomes a drag.
const DRAG_THRESHOLD = 4

/**
 * A chess board. It draws the position it is given and lets the side to move
 * pick one of the server's legal moves, by click or by drag. It never decides
 * what is legal: that list comes from the server.
 */
export function Board({
  placement,
  orientation,
  interaction = null,
  lastMove = null,
  checkSquare = null,
}: BoardProps) {
  const pieces = useMemo(() => parsePlacement(placement), [placement])
  const targetsByFrom = useMemo(() => groupTargets(interaction?.legalMoves ?? []), [interaction?.legalMoves])
  const boardRef = useRef<HTMLDivElement>(null)
  const [selected, setSelected] = useState<string | null>(null)
  const [drag, setDrag] = useState<Drag | null>(null)

  // Screen order: white at the bottom means rank 8 on top and file a on the left;
  // black at the bottom reverses both.
  const ranksTopToBottom = orientation === 'white' ? [...RANKS].reverse() : [...RANKS]
  const filesLeftToRight = orientation === 'white' ? [...FILES] : [...FILES].reverse()

  const selectedTargets = (selected && targetsByFrom.get(selected)) || new Set<string>()
  const lastFrom = lastMove?.slice(0, 2)
  const lastTo = lastMove?.slice(2, 4)

  function isMovable(square: string): boolean {
    return interaction !== null && pieces.get(square)?.color === interaction.turn
  }

  /** The square under a point on the screen, honouring the orientation. */
  function squareAt(clientX: number, clientY: number): string | null {
    const rect = boardRef.current?.getBoundingClientRect()
    if (!rect) return null
    const col = Math.floor(((clientX - rect.left) / rect.width) * 8)
    const row = Math.floor(((clientY - rect.top) / rect.height) * 8)
    if (col < 0 || col > 7 || row < 0 || row > 7) return null
    return `${filesLeftToRight[col]}${ranksTopToBottom[row]}`
  }

  function play(from: string, to: string) {
    setSelected(null)
    interaction?.onMove(from, to)
  }

  function handlePointerDown(e: PointerEvent<HTMLDivElement>) {
    if (!interaction || e.button !== 0) return
    const square = squareAt(e.clientX, e.clientY)
    if (!square) return

    // Second click of click-to-move: a highlighted target.
    if (selected && selectedTargets.has(square)) {
      play(selected, square)
      return
    }

    if (isMovable(square)) {
      e.preventDefault() // no text selection or image ghost while dragging
      e.currentTarget.setPointerCapture(e.pointerId) // keep receiving moves outside the board
      const rect = e.currentTarget.getBoundingClientRect()
      setDrag({
        from: square,
        pointerId: e.pointerId,
        startX: e.clientX,
        startY: e.clientY,
        x: e.clientX,
        y: e.clientY,
        moved: false,
        wasSelected: selected === square,
        squareSize: rect.width / 8,
      })
      setSelected(square)
      return
    }

    setSelected(null)
  }

  function handlePointerMove(e: PointerEvent<HTMLDivElement>) {
    if (!drag || e.pointerId !== drag.pointerId) return
    const moved = drag.moved || Math.hypot(e.clientX - drag.startX, e.clientY - drag.startY) > DRAG_THRESHOLD
    setDrag({ ...drag, x: e.clientX, y: e.clientY, moved })
  }

  function handlePointerUp(e: PointerEvent<HTMLDivElement>) {
    if (!drag || e.pointerId !== drag.pointerId) return
    setDrag(null)

    if (!drag.moved) {
      // A plain click on a piece: select it, or deselect it if it was selected.
      if (drag.wasSelected) setSelected(null)
      return
    }
    const target = squareAt(e.clientX, e.clientY)
    if (target && targetsByFrom.get(drag.from)?.has(target)) {
      play(drag.from, target)
    }
    // Anything else snaps back: the piece is drawn on its square again.
  }

  function handlePointerCancel() {
    setDrag(null)
  }

  return (
    <div className="board-frame">
      <div
        ref={boardRef}
        className={`board${interaction ? ' board-interactive' : ''}`}
        role="grid"
        aria-label={`Chess board, ${orientation} at the bottom`}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerUp}
        onPointerCancel={handlePointerCancel}
      >
        {ranksTopToBottom.map((rank, row) => (
          <div className="board-row" role="row" key={rank}>
            {filesLeftToRight.map((file, col) => {
              const square = `${file}${rank}`
              const piece = pieces.get(square)
              const light = isLightSquare(FILES.indexOf(file), rank)
              const isTarget = selectedTargets.has(square)
              const capture = isTarget && selected !== null && isCapture(pieces, selected, square)

              let label = piece ? `${square}, ${piece.color} ${piece.type}` : square
              if (isTarget) label += capture ? ', capture' : ', legal move'

              const classes = ['square', light ? 'square-light' : 'square-dark']
              if (square === lastFrom || square === lastTo) classes.push('square-last-move')
              if (square === selected) classes.push('square-selected')
              if (square === checkSquare) classes.push('square-check')
              if (isMovable(square)) classes.push('square-movable')

              return (
                <div
                  key={square}
                  role="gridcell"
                  aria-label={label}
                  aria-selected={square === selected}
                  className={classes.join(' ')}
                >
                  {col === 0 && (
                    <span className="coord coord-rank" aria-hidden="true">
                      {rank}
                    </span>
                  )}
                  {row === 7 && (
                    <span className="coord coord-file" aria-hidden="true">
                      {file}
                    </span>
                  )}
                  {piece && (
                    <img
                      className={`piece${drag?.moved && drag.from === square ? ' piece-lifted' : ''}`}
                      src={pieceImage(piece)}
                      alt={`${piece.color} ${piece.type} on ${square}`}
                      draggable={false}
                    />
                  )}
                  {isTarget && (
                    <span className={capture ? 'target-ring' : 'target-dot'} aria-hidden="true" />
                  )}
                </div>
              )
            })}
          </div>
        ))}
      </div>

      {drag?.moved && pieces.get(drag.from) && (
        <img
          className="piece-floating"
          src={pieceImage(pieces.get(drag.from)!)}
          alt=""
          draggable={false}
          style={{
            left: drag.x - drag.squareSize / 2,
            top: drag.y - drag.squareSize / 2,
            width: drag.squareSize,
            height: drag.squareSize,
          }}
        />
      )}
    </div>
  )
}

/** Groups UCI moves by from-square: "e2" → {"e3", "e4"}. Promotions collapse to one target. */
function groupTargets(legalMoves: string[]): Map<string, Set<string>> {
  const byFrom = new Map<string, Set<string>>()
  for (const move of legalMoves) {
    const from = move.slice(0, 2)
    const targets = byFrom.get(from) ?? new Set<string>()
    targets.add(move.slice(2, 4))
    byFrom.set(from, targets)
  }
  return byFrom
}

/** A capture lands on a piece, or is a pawn moving diagonally (en passant lands on an empty square). */
function isCapture(pieces: Placement, from: string, to: string): boolean {
  if (pieces.has(to)) return true
  return pieces.get(from)?.type === 'pawn' && from[0] !== to[0]
}
