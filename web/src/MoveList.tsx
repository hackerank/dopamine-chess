import { useEffect, useRef } from 'react'
import { pairMoves } from './game.ts'

/** The game so far in numbered SAN: 1. e4 e5 2. Nf3 ... */
export function MoveList({ san }: { san: string[] }) {
  const listRef = useRef<HTMLOListElement>(null)

  // Keep the newest move in view as the list grows.
  useEffect(() => {
    const list = listRef.current
    if (list) list.scrollTop = list.scrollHeight
  }, [san.length])

  if (san.length === 0) {
    return <p className="move-list-empty">No moves yet.</p>
  }

  return (
    <ol ref={listRef} className="move-list" aria-label="Moves">
      {pairMoves(san).map((row) => (
        <li key={row.number}>
          <span className="move-number">{row.number}.</span>
          <span className="move-san">{row.white}</span>
          <span className="move-san">{row.black ?? ''}</span>
        </li>
      ))}
    </ol>
  )
}
