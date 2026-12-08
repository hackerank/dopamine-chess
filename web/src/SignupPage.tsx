import { useState } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router'
import { signup } from './api.ts'
import { useAuth } from './AuthContext.ts'
import { CredentialsForm } from './CredentialsForm.tsx'
import { safeNext } from './next.ts'

/** Router state carried to the next page after sign-up, to greet the player. */
export interface WelcomeState {
  welcome: string
}

export function SignupPage() {
  const { user, setUser } = useAuth()
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const next = safeNext(params.get('next'))
  // Set once this page has signed someone up, so it does not also redirect on its own.
  const [finished, setFinished] = useState(false)

  if (user && !finished) {
    return <Navigate to={next} replace />
  }

  return (
    <main className="page">
      <h1>Create an account</h1>
      <p className="page-note">
        Use an email address or a mobile number. We check the format only: there is no verification
        code yet.
      </p>
      <CredentialsForm
        submitLabel="Sign up"
        passwordAutoComplete="new-password"
        onSubmit={async (credentials) => {
          const me = await signup(credentials)
          setFinished(true)
          const state: WelcomeState = { welcome: me.handle }
          navigate(next, { replace: true, state })
          setUser(me)
        }}
      />
      <p className="page-note">
        Passwords need at least 8 characters. Already have an account?{' '}
        <Link to={`/login?next=${encodeURIComponent(next)}`}>Log in</Link>
      </p>
    </main>
  )
}
