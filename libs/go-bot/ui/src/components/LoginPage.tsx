import { useState, type FormEvent } from 'react'
import { AlertCircle, Bot, Eye, EyeOff, Loader2, Moon, Sun } from 'lucide-react'
import { api, describeApiError } from '../api/client'

export default function LoginPage({ onSuccess, theme, onToggleTheme }: {
  onSuccess: () => void
  theme: 'light' | 'dark'
  onToggleTheme: () => void
}) {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      const data = await api.login(email, password)
      if (data?.mfaRequired) {
        setError('This account has MFA enabled. Please sign in through the main Admin portal first, then reopen this console.')
        return
      }
      onSuccess()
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
            <Bot size={15} strokeWidth={2.2} />
          </span>
          <span>go-bot</span>
        </div>

        <h1>Sign in to console</h1>
        <p className="login-subtitle">Manage bots, webhook delivery, queue recovery, and audit activity.</p>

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
                onClick={() => setShowPassword((value) => !value)}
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

        <button className="primary btn-lg" type="submit" disabled={busy || !email || !password}>
          {busy && <Loader2 size={15} className="spin" />}
          <span>{busy ? 'Signing in…' : 'Sign in'}</span>
        </button>
      </form>
    </div>
  )
}
