import { createContext, useContext } from 'react'
import type { User } from './api.ts'

export interface AuthState {
  /** undefined while the first GET /api/me is in flight; null when logged out. */
  user: User | null | undefined
  setUser: (user: User | null) => void
  logOut: () => Promise<void>
}

export const AuthContext = createContext<AuthState | null>(null)

/** The login state shared by every page (React context, no state library). */
export function useAuth(): AuthState {
  const auth = useContext(AuthContext)
  if (!auth) throw new Error('useAuth must be used inside <AuthProvider>')
  return auth
}
