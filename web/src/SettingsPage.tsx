import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router'
import { ApiError, NETWORK_ERROR, changePassword, renameMe } from './api.ts'
import { useAuth } from './AuthContext.ts'
import { PasswordField } from './PasswordField.tsx'

type Outcome = { ok: true; text: string } | { ok: false; text: string } | null

export function SettingsPage() {
  const { user, setUser, logOut } = useAuth()
  const navigate = useNavigate()

  const [handle, setHandle] = useState(user?.handle ?? '')
  const [handleOutcome, setHandleOutcome] = useState<Outcome>(null)
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [passwordOutcome, setPasswordOutcome] = useState<Outcome>(null)
  const [busy, setBusy] = useState(false)

  if (!user) return null // RequireAuth guarantees a user; this keeps the types honest

  /** Shows the server's message; a 401 means the session ended, so go to log-in. */
  function failure(err: unknown): Outcome {
    if (err instanceof ApiError && err.status === 401) {
      setUser(null)
      return null
    }
    return { ok: false, text: err instanceof ApiError ? err.message : NETWORK_ERROR }
  }

  async function handleRename(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setHandleOutcome(null)
    try {
      const me = await renameMe(handle)
      setUser(me)
      setHandleOutcome({ ok: true, text: `Your handle is now ${me.handle}.` })
    } catch (err) {
      setHandleOutcome(failure(err))
    }
    setBusy(false)
  }

  async function handlePassword(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setPasswordOutcome(null)
    try {
      await changePassword(currentPassword, newPassword)
      setCurrentPassword('')
      setNewPassword('')
      setPasswordOutcome({ ok: true, text: 'Password changed. Your other sessions have been logged out.' })
    } catch (err) {
      setPasswordOutcome(failure(err))
    }
    setBusy(false)
  }

  async function handleLogOut() {
    try {
      await logOut()
      navigate('/login', { replace: true })
    } catch (err) {
      setPasswordOutcome(failure(err))
    }
  }

  return (
    <main className="page">
      <h1>Settings</h1>
      <dl className="account-details">
        <dt>Handle</dt>
        <dd>{user.handle}</dd>
        {user.email && (
          <>
            <dt>Email</dt>
            <dd>{user.email}</dd>
          </>
        )}
        {user.phone && (
          <>
            <dt>Mobile</dt>
            <dd>{user.phone}</dd>
          </>
        )}
        <dt>Member since</dt>
        <dd>{new Date(user.createdAt).toLocaleDateString()}</dd>
      </dl>

      <form className="card-form" onSubmit={handleRename} noValidate>
        <h2>Change handle</h2>
        <div className="form-field">
          <label htmlFor="new-handle">New handle</label>
          <input
            id="new-handle"
            type="text"
            autoComplete="nickname"
            autoCapitalize="none"
            spellCheck={false}
            value={handle}
            onChange={(e) => setHandle(e.target.value)}
          />
          <p className="field-hint">3 to 20 letters, digits or underscores, starting with a letter.</p>
        </div>
        <OutcomeMessage outcome={handleOutcome} />
        <button type="submit" className="button button-primary" disabled={busy}>
          Save handle
        </button>
      </form>

      <form className="card-form" onSubmit={handlePassword} noValidate>
        <h2>Change password</h2>
        <PasswordField
          label="Current password"
          value={currentPassword}
          onChange={setCurrentPassword}
          autoComplete="current-password"
        />
        <PasswordField label="New password" value={newPassword} onChange={setNewPassword} autoComplete="new-password" />
        <OutcomeMessage outcome={passwordOutcome} />
        <button type="submit" className="button button-primary" disabled={busy}>
          Change password
        </button>
      </form>

      <button type="button" className="button" onClick={handleLogOut}>
        Log out
      </button>
    </main>
  )
}

function OutcomeMessage({ outcome }: { outcome: Outcome }) {
  if (!outcome) return null
  return outcome.ok ? (
    <p className="form-success" role="status">
      {outcome.text}
    </p>
  ) : (
    <p className="form-error" role="alert">
      {outcome.text}
    </p>
  )
}
