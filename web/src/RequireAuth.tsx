import type { ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router'
import { useAuth } from './AuthContext.ts'
import { loginUrl } from './next.ts'

/** Shows children to signed-in visitors; sends everyone else to /login?next=here. */
export function RequireAuth({ children }: { children: ReactNode }) {
  const { user, error, retry } = useAuth()
  const location = useLocation()

  if (user === undefined && error) {
    return (
      <main className="page">
        <p className="form-error" role="alert">
          {error}
        </p>
        <button type="button" className="button" onClick={retry}>
          Retry
        </button>
      </main>
    )
  }
  if (user === undefined) {
    return <p className="page-note">Checking your session…</p>
  }
  if (user === null) {
    // Keep the hash too, so a game in progress (#e2e4,...) survives the detour.
    return <Navigate to={loginUrl(location.pathname + location.search + location.hash)} replace />
  }
  return children
}
