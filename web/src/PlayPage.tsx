import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router'
import { ApiError, NETWORK_ERROR, createGame, listBots, type Bot, type BotList, type ColorChoice } from './api.ts'

const COLORS: { value: ColorChoice; label: string }[] = [
  { value: 'white', label: 'White' },
  { value: 'random', label: 'Random' },
  { value: 'black', label: 'Black' },
]

/** The Play page: a card per engine with its levels, and the colour you play. */
export function PlayPage() {
  const navigate = useNavigate()
  const [list, setList] = useState<BotList | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [retry, setRetry] = useState(0)
  const [color, setColor] = useState<ColorChoice>('white')
  const [levels, setLevels] = useState<Record<string, string>>({})
  const [starting, setStarting] = useState<string | null>(null) // bot id
  const [startError, setStartError] = useState<string | null>(null)

  useEffect(() => {
    let cancelled = false
    listBots()
      .then((l) => {
        if (!cancelled) setList(l)
      })
      .catch((err: unknown) => {
        if (!cancelled) setLoadError(err instanceof ApiError ? err.message : NETWORK_ERROR)
      })
    return () => {
      cancelled = true
    }
  }, [retry])

  async function start(bot: Bot) {
    setStarting(bot.id)
    setStartError(null)
    try {
      const game = await createGame(bot.id, levels[bot.id] ?? bot.levels[0].id, color)
      navigate(`/game/${game.id}`)
    } catch (err) {
      setStartError(err instanceof ApiError ? err.message : NETWORK_ERROR) // the server's words, as they are
      setStarting(null)
    }
  }

  if (loadError) {
    return (
      <main className="page">
        <p className="form-error" role="alert">
          {loadError}
        </p>
        <button
          type="button"
          className="button"
          onClick={() => {
            setLoadError(null)
            setRetry((n) => n + 1)
          }}
        >
          Retry
        </button>
      </main>
    )
  }
  if (!list) return <p className="page-note">Loading the engines…</p>

  return (
    <main className="page play-page">
      <h1>Play an engine</h1>

      <fieldset className="color-choice">
        <legend>You play</legend>
        {COLORS.map((c) => (
          <label key={c.value}>
            <input
              type="radio"
              name="color"
              value={c.value}
              checked={color === c.value}
              onChange={() => setColor(c.value)}
            />
            {c.label}
          </label>
        ))}
      </fieldset>

      {!list.enginesEnabled && (
        <p className="notice" role="status">
          Engine games are switched off right now. Try again later, or practise on your own.
        </p>
      )}
      {startError && (
        <p className="form-error" role="alert">
          {startError}
        </p>
      )}

      <ul className="bot-cards">
        {list.bots.map((bot) => (
          <li key={bot.id} className={`bot-card${bot.online ? '' : ' bot-offline'}`}>
            <div className="bot-card-head">
              <h2>{bot.name}</h2>
              {!bot.online && <span className="badge">Offline</span>}
            </div>
            <p className="bot-description">{bot.description}</p>
            <p className="bot-version">
              {bot.handle} · {bot.version}
            </p>
            <div className="bot-card-actions">
              <label>
                <span className="visually-hidden">Level for {bot.name}</span>
                <select
                  value={levels[bot.id] ?? bot.levels[0].id}
                  onChange={(e) => setLevels((prev) => ({ ...prev, [bot.id]: e.target.value }))}
                  disabled={!bot.online}
                >
                  {bot.levels.map((l) => (
                    <option key={l.id} value={l.id}>
                      {l.label}
                    </option>
                  ))}
                </select>
              </label>
              <button
                type="button"
                className="button button-primary"
                onClick={() => start(bot)}
                disabled={!bot.online || starting !== null}
              >
                {starting === bot.id ? 'Starting…' : 'Play'}
              </button>
            </div>
          </li>
        ))}
      </ul>
    </main>
  )
}
