import { useState } from 'react'
import { Link, NavLink, useNavigate } from 'react-router'
import { ApiError, NETWORK_ERROR } from './api.ts'
import { useAuth } from './AuthContext.ts'

/** The bar on every page: the site name, and the handle plus Log out when signed in. */
export function SiteHeader() {
  const { user, logOut } = useAuth()
  const navigate = useNavigate()
  const [error, setError] = useState<string | null>(null)

  async function handleLogOut() {
    setError(null)
    try {
      await logOut()
      navigate('/login', { replace: true })
    } catch (err) {
      setError(err instanceof ApiError ? err.message : NETWORK_ERROR)
    }
  }

  return (
    <header className="site-header">
      <Link to="/" className="site-name">
        Dopamine Chess
      </Link>
      {user && (
        <nav className="site-nav" aria-label="Account">
          <NavLink to="/" end>
            Play
          </NavLink>
          <NavLink to="/practice">Practice</NavLink>
          <NavLink to="/settings">Settings</NavLink>
          <span className="site-handle" title="Your handle">
            {user.handle}
          </span>
          <button type="button" className="button button-quiet" onClick={handleLogOut}>
            Log out
          </button>
        </nav>
      )}
      {user === null && (
        <nav className="site-nav" aria-label="Account">
          <NavLink to="/login">Log in</NavLink>
          <NavLink to="/signup">Sign up</NavLink>
        </nav>
      )}
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
    </header>
  )
}
