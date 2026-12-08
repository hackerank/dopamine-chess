import { useState } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router'
import { login } from './api.ts'
import { useAuth } from './AuthContext.ts'
import { CredentialsForm } from './CredentialsForm.tsx'
import { safeNext } from './next.ts'

export function LoginPage() {
  const { user, setUser } = useAuth()
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const next = safeNext(params.get('next'))
  // Set once this page has logged someone in, so it does not also redirect on its own.
  const [finished, setFinished] = useState(false)

  if (user && !finished) {
    return <Navigate to={next} replace />
  }

  return (
    <main className="page">
      <h1>Log in</h1>
      <CredentialsForm
        submitLabel="Log in"
        passwordAutoComplete="current-password"
        onSubmit={async (credentials) => {
          const me = await login(credentials)
          setFinished(true)
          navigate(next, { replace: true })
          setUser(me)
        }}
      />
      <p className="page-note">
        New here? <Link to={`/signup?next=${encodeURIComponent(next)}`}>Create an account</Link>
      </p>
    </main>
  )
}
