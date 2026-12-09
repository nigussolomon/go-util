import { useState, type FormEvent } from 'react'
import { AlertCircle, Eye, EyeOff, Loader2, Moon, Sun, Workflow } from 'lucide-react'
import { api, describeApiError, setAuthToken } from '../api/client'

interface Props {
  onLogin: () => void
  theme: 'light' | 'dark'
  onToggleTheme: () => void
}

export default function LoginPage({ onLogin, theme, onToggleTheme }: Props) {
  const [email, setEmail] = useState('admin@example.com')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const result = await api.login(email, password)
      setAuthToken(result.data.accessToken)
      onLogin()
    } catch (err) {
      setError(describeApiError(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="login-shell">
      <button
        type="button"
        className="btn-ghost btn-icon login-theme-btn"
        onClick={onToggleTheme}
        title={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
        aria-label={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
      >
        {theme === 'dark' ? <Sun size={16} /> : <Moon size={16} />}
      </button>

      <form className="login-card" onSubmit={submit}>
        <div className="login-brand">
          <span className="brand-mark" aria-hidden="true">
            <Workflow size={15} strokeWidth={2.2} />
          </span>
          <span>go-pipe</span>
        </div>

        <h1>Sign in to console</h1>
        <p className="login-subtitle">Manage read-only data pipelines, secrets, and landing tables.</p>

        <div className="field">
          <label htmlFor="login-email">Email</label>
          <input
            id="login-email"
            type="email"
            autoComplete="username"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            required
          />
        </div>

        <div className="field">
          <label htmlFor="login-password">Password</label>
          <div className="input-wrap has-trailing">
            <input
              id="login-password"
              type={showPassword ? 'text' : 'password'}
              autoComplete="current-password"
              placeholder="Enter password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
            />
            <div className="input-trailing">
              <button
                type="button"
                className="btn-ghost btn-icon btn-sm"
                onClick={() => setShowPassword((prev) => !prev)}
                aria-label={showPassword ? 'Hide password' : 'Show password'}
              >
                {showPassword ? <EyeOff size={14} /> : <Eye size={14} />}
              </button>
            </div>
          </div>
        </div>

        {error && (
          <div className="error" role="alert">
            <AlertCircle size={15} />
            <div className="banner-body">{error}</div>
          </div>
        )}

        <button type="submit" className="primary btn-lg" disabled={busy || !email || !password}>
          {busy && <Loader2 size={15} className="spin" />}
          <span>{busy ? 'Signing in…' : 'Sign in'}</span>
        </button>
      </form>
    </div>
  )
}
