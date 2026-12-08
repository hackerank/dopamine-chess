import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import { ApiError, NETWORK_ERROR, getMe, logout, type User } from './api.ts'
import { AuthContext, type AuthState } from './AuthContext.ts'

/**
 * Asks the server who is logged in and shares the answer. The server is the
 * source of truth: the cookie is HttpOnly, so this code never sees it.
 *
 * "The server could not be reached" is kept apart from "logged out"
 * (security review I3): treating a failure as logged out would send people to
 * the log-in page for the wrong reason.
 */
export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null | undefined>(undefined)
  const [error, setError] = useState<string | null>(null)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    let cancelled = false
    getMe()
      .then((me) => {
        if (cancelled) return
        setUser(me)
        setError(null)
      })
      .catch((err: unknown) => {
        if (cancelled) return
        setError(err instanceof ApiError ? err.message : NETWORK_ERROR)
      })
    return () => {
      cancelled = true
    }
  }, [attempt])

  const retry = useCallback(() => {
    setError(null)
    setAttempt((n) => n + 1)
  }, [])

  const logOut = useCallback(async () => {
    await logout()
    setUser(null)
  }, [])

  const value = useMemo<AuthState>(
    () => ({ user, error, retry, setUser, logOut }),
    [user, error, retry, logOut],
  )
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}
