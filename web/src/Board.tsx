import { useMemo } from 'react'
import { FILES, RANKS, isLightSquare, parsePlacement, pieceImage } from './fen.ts'
import './Board.css'

export type Orientation = 'white' | 'black'

interface BoardProps {
  /** The FEN piece-placement field to draw. */
  placement: string
  /** Which side sits at the bottom of the screen. */
  orientation: Orientation
}

/**
 * A read-only chess board. It only draws the position it is given: the server
 * will decide what the position is.
 */
export function Board({ placement, orientation }: BoardProps) {
  const pieces = useMemo(() => parsePlacement(placement), [placement])

  // Screen order: white at the bottom means rank 8 on top and file a on the left;
  // black at the bottom reverses both.
  const ranksTopToBottom = orientation === 'white' ? [...RANKS].reverse() : [...RANKS]
  const filesLeftToRight = orientation === 'white' ? [...FILES] : [...FILES].reverse()

  return (
    <div className="board-frame">
      <div
        className="board"
        role="grid"
        aria-label={`Chess board, ${orientation} at the bottom`}
      >
        {ranksTopToBottom.map((rank, row) => (
          <div className="board-row" role="row" key={rank}>
            {filesLeftToRight.map((file, col) => {
              const square = `${file}${rank}`
              const piece = pieces.get(square)
              const light = isLightSquare(FILES.indexOf(file), rank)
              const label = piece ? `${square}, ${piece.color} ${piece.type}` : square

              return (
                <div
                  key={square}
                  role="gridcell"
                  aria-label={label}
                  className={`square ${light ? 'square-light' : 'square-dark'}`}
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
                      className="piece"
                      src={pieceImage(piece)}
                      alt={`${piece.color} ${piece.type} on ${square}`}
                      draggable={false}
                    />
                  )}
                </div>
              )
            })}
          </div>
        ))}
      </div>
    </div>
  )
}
