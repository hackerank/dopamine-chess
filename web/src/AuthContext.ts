import { createContext, useContext } from 'react'
import type { User } from './api.ts'

export interface AuthState {
  /** undefined until the server has answered; null when logged out. */
  user: User | null | undefined
  /** Set when GET /api/me got no usable answer: we cannot tell who you are. */
  error: string | null
  /** Ask the server again after an error. */
  retry: () => void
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
