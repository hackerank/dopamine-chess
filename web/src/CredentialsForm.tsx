import { useState, type FormEvent } from 'react'
import { ApiError, NETWORK_ERROR, type Credentials } from './api.ts'
import { DEFAULT_COUNTRY_CODE } from './countries.ts'
import { IdentifierField } from './IdentifierField.tsx'
import { PasswordField } from './PasswordField.tsx'

interface CredentialsFormProps {
  submitLabel: string
  passwordAutoComplete: 'current-password' | 'new-password'
  onSubmit: (credentials: Credentials) => Promise<void>
}

/** The shared log-in / sign-up form. Errors are shown exactly as the server words them. */
export function CredentialsForm({ submitLabel, passwordAutoComplete, onSubmit }: CredentialsFormProps) {
  const [identifier, setIdentifier] = useState('')
  const [countryCode, setCountryCode] = useState(DEFAULT_COUNTRY_CODE)
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await onSubmit({ identifier, countryCode, password })
    } catch (err) {
      setError(err instanceof ApiError ? err.message : NETWORK_ERROR)
      setBusy(false)
    }
  }

  return (
    <form className="card-form" onSubmit={handleSubmit} noValidate>
      <IdentifierField
        value={identifier}
        onChange={setIdentifier}
        countryCode={countryCode}
        onCountryCodeChange={setCountryCode}
      />
      <PasswordField label="Password" value={password} onChange={setPassword} autoComplete={passwordAutoComplete} />
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      <button type="submit" className="button button-primary" disabled={busy}>
        {busy ? 'Please wait…' : submitLabel}
      </button>
    </form>
  )
}
