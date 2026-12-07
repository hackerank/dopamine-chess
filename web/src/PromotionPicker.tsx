import { useEffect } from 'react'
import { pieceImage, type Color, type PieceType } from './fen.ts'
import './PromotionPicker.css'

const CHOICES: { type: PieceType; uci: string }[] = [
  { type: 'queen', uci: 'q' },
  { type: 'rook', uci: 'r' },
  { type: 'bishop', uci: 'b' },
  { type: 'knight', uci: 'n' },
]

interface PromotionPickerProps {
  color: Color
  /** Called with the UCI letter of the chosen piece: q, r, b or n. */
  onPick: (piece: string) => void
  /** Called when the player backs out; the pawn stays where it was. */
  onCancel: () => void
}

/** Covers the board and offers the four promotion pieces in the mover's colour. */
export function PromotionPicker({ color, onPick, onCancel }: PromotionPickerProps) {
  // Escape cancels, like closing any dialog.
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onCancel()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [onCancel])

  return (
    <div className="promotion-backdrop" onClick={onCancel}>
      <div
        className="promotion-picker"
        role="dialog"
        aria-modal="true"
        aria-label="Promote the pawn to"
        onClick={(e) => e.stopPropagation()}
      >
        <p className="promotion-title">Promote to</p>
        <div className="promotion-choices">
          {CHOICES.map(({ type, uci }, i) => (
            <button
              key={type}
              type="button"
              className="promotion-choice"
              aria-label={type}
              autoFocus={i === 0}
              onClick={() => onPick(uci)}
            >
              <img src={pieceImage({ color, type })} alt="" draggable={false} />
            </button>
          ))}
        </div>
        <button type="button" className="button button-quiet" onClick={onCancel}>
          Cancel
        </button>
      </div>
    </div>
  )
}
