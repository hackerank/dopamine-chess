import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import { getMe, logout, type User } from './api.ts'
import { AuthContext, type AuthState } from './AuthContext.ts'

/**
 * Asks the server who is logged in, once, and shares the answer. The server
 * is the source of truth: the cookie is HttpOnly, so this code never sees it.
 */
export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null | undefined>(undefined)

  useEffect(() => {
    let cancelled = false
    getMe()
      .then((me) => {
        if (!cancelled) setUser(me)
      })
      .catch(() => {
        if (!cancelled) setUser(null) // treat "can't tell" as logged out; pages say why
      })
    return () => {
      cancelled = true
    }
  }, [])

  const logOut = useCallback(async () => {
    await logout()
    setUser(null)
  }, [])

  const value = useMemo<AuthState>(() => ({ user, setUser, logOut }), [user, logOut])
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}
