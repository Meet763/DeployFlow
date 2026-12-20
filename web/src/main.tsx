import React, { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { ApiError, currentUser, login, logout, signup } from './api/client'
import './style.css'
import { Workspaces } from './Workspaces'
import { PlatformAdmin } from './PlatformAdmin'

type View = 'signup' | 'login'

function App() {
  const [view, setView] = useState<View>('signup')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [message, setMessage] = useState('')
  const [busy, setBusy] = useState(false)
  const [signedIn, setSignedIn] = useState(false)
  const [loadingSession, setLoadingSession] = useState(true)

  useEffect(() => {
    let active = true
    currentUser().then(user => {
      if (!active) return
      if (user) { setEmail(user.email); setSignedIn(true) }
    }).catch(() => {
      if (active) setMessage('Unable to restore your session. Please try signing in.')
    }).finally(() => { if (active) setLoadingSession(false) })
    return () => { active = false }
  }, [])

  async function signOut() {
    try {
      await logout()
      setSignedIn(false)
      setView('login')
      setPassword('')
      setMessage('')
    } catch {
      setMessage('Unable to sign out. Please try again.')
    }
  }

  async function submit(event: React.FormEvent) {
    event.preventDefault()
    setBusy(true)
    setMessage('')
    try {
      if (view === 'signup') {
        await signup(email, password)
        setView('login')
        setPassword('')
        setMessage('Account created. Sign in with your new password.')
      } else if (view === 'login') {
        await login(email, password)
        setPassword('')
        setSignedIn(true)
      }
    } catch (error) {
      setMessage(error instanceof ApiError ? error.message : 'Could not reach the account service.')
    } finally {
      setBusy(false)
    }
  }

  if (loadingSession) return <main className="form-area"><p role="status">Loading your session…</p></main>

  if (signedIn) {
    return <main className="app-shell">
      <aside className="sidebar">
        <a className="brand" href="/">DeployFlow</a>
        <p className="workspace-label">WORKSPACE</p>
        <a className="workspace-switcher" href="#workspaces">Choose workspace <span>⌄</span></a>
        <nav>
          <a className="active" href="#overview">Overview</a>
          <a href="#projects">Projects</a>
          <a href="#servers">Servers</a>
          <a href="#operations">Operations</a>
          <a href="#platform-admin">Platform</a>
        </nav>
        <div className="sidebar-bottom">
          <button className="profile" onClick={signOut} aria-label="Sign out"><span className="avatar">{email.charAt(0).toUpperCase()}</span><span><strong>Signed in</strong><small>{email}</small></span><span>↗</span></button>
        </div>
      </aside>
      <section className="dashboard">
        <header className="topbar"><div><p className="eyebrow">OVERVIEW</p><h1>Your workspace overview</h1><p className="topbar-copy">Choose a workspace to manage its projects.</p></div><button className="primary compact" onClick={() => document.getElementById('workspaces')?.scrollIntoView()}>Create project</button></header>
        {message && <p className="error" role="alert">{message}</p>}
        <Workspaces />
        <PlatformAdmin />
      </section>
    </main>
  }

  return <main className="auth-layout">
    <section className="intro">
      <a className="brand" href="/">DeployFlow</a>
      <div className="intro-content">
        <h1>Your next release,<br />under control.</h1>
        <p>Connect your code and server. Follow each release from commit to a healthy application.</p>
        <div className="flow">
          <div><strong>GitHub repository</strong><span>Merge into your deployment branch.</span></div>
          <div><strong>Build and publish</strong><span>Package a verified Docker image.</span></div>
          <div><strong>Your server</strong><span>Activate the release after health checks.</span></div>
        </div>
      </div>
    </section>
    <section className="form-area">
      <div className="form-panel">
        <h2>{view === 'signup' ? 'Create your account' : 'Welcome back'}</h2>
        <p className="subtitle">{view === 'signup' ? 'Start with your identity. Connect your first application after signup.' : 'Sign in to your deployment workspace.'}</p>
        <form onSubmit={submit}>
            <label htmlFor="email">Email</label>
            <input id="email" type="email" autoComplete="email" required value={email} onChange={event => setEmail(event.target.value)} />
            <label htmlFor="password">Password</label>
            <input id="password" type="password" autoComplete={view === 'signup' ? 'new-password' : 'current-password'} required minLength={view === 'signup' ? 15 : 1} value={password} onChange={event => setPassword(event.target.value)} />
            {view === 'signup' && <p className="hint">Use at least 15 characters. Password managers and paste are supported.</p>}
            {message && <p className={message.includes('successfully') || message.includes('created') ? 'success' : 'error'} role="alert">{message}</p>}
            <button className="primary" disabled={busy}>{busy ? 'Working…' : view === 'signup' ? 'Create account' : 'Sign in'}</button>
        </form>
        <button className="text-button" onClick={() => { setView(view === 'signup' ? 'login' : 'signup'); setMessage('') }}>{view === 'signup' ? 'Already have an account? Sign in' : 'Create an account'}</button>
      </div>
    </section>
  </main>
}

createRoot(document.getElementById('root')!).render(<App />)
