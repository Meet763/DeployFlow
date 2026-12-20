import { useEffect, useState } from 'react'

type User = { id: number; email: string; status: string }
type Workspace = { id: number; name: string; status: string; members: number }
type Health = { queued_operations: number; failed_operations: number; offline_servers: number }

async function request<T>(path: string, method = 'GET', payload?: unknown): Promise<T> {
  const response = await fetch(path, { method, headers: payload ? { 'Content-Type': 'application/json' } : undefined, body: payload ? JSON.stringify(payload) : undefined })
  const body = await response.json()
  if (!response.ok) throw new Error(body.message || 'Platform request failed.')
  return body.result as T
}

export function PlatformAdmin() {
  const [operator, setOperator] = useState(false)
  const [users, setUsers] = useState<User[]>([])
  const [workspaces, setWorkspaces] = useState<Workspace[]>([])
  const [health, setHealth] = useState<Health | null>(null)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    let mounted = true
    request<{ operator: boolean }>('/api/v1/admin/me').then(async result => {
      if (!result.operator) return
      const [nextUsers, nextWorkspaces, nextHealth] = await Promise.all([
        request<User[]>('/api/v1/admin/users'), request<Workspace[]>('/api/v1/admin/workspaces'), request<Health>('/api/v1/admin/health'),
      ])
      if (mounted) { setOperator(true); setUsers(nextUsers); setWorkspaces(nextWorkspaces); setHealth(nextHealth) }
    }).catch(() => {}).finally(() => { if (mounted) setError('') })
    return () => { mounted = false }
  }, [])
  async function change(kind: 'users' | 'workspaces', id: number, status: string) {
    const noun = kind === 'users' ? 'account' : 'workspace'
    if (!window.confirm(`${status === 'suspended' ? 'Suspend' : 'Reactivate'} ${noun} #${id}?`)) return
    setBusy(true); setError(''); setNotice('')
    try {
      await request(`/api/v1/admin/${kind}/${id}`, 'PATCH', { status, confirmed: true })
      if (kind === 'users') setUsers(current => current.map(item => item.id === id ? { ...item, status } : item))
      else setWorkspaces(current => current.map(item => item.id === id ? { ...item, status } : item))
      setNotice(`${noun} ${status}.`)
    } catch (cause) { setError((cause as Error).message) }
    finally { setBusy(false) }
  }
  if (!operator) return <section className="card"><h2>Platform administration</h2><p>Platform operator access is required for this page.</p></section>
  return <section id="platform-admin" className="card platform-admin" aria-label="Platform administration">
    <h2>Platform administration</h2>
    {error && <p className="error" role="alert">{error}</p>}{notice && <p className="success" role="status">{notice}</p>}
    {health && <p>Queued operations: {health.queued_operations} · Failed operations: {health.failed_operations} · Offline servers: {health.offline_servers}</p>}
    <div className="operations-grid">
      <div className="operation-card"><h3>Accounts</h3><ul className="file-entries">{users.map(user => <li key={user.id}><span>{user.email} · {user.status}</span><button type="button" disabled={busy} onClick={() => void change('users', user.id, user.status === 'active' ? 'suspended' : 'active')}>{user.status === 'active' ? 'Suspend' : 'Reactivate'}</button></li>)}</ul></div>
      <div className="operation-card"><h3>Workspaces</h3><ul className="file-entries">{workspaces.map(workspace => <li key={workspace.id}><span>{workspace.name} · {workspace.members} members · {workspace.status}</span><button type="button" disabled={busy} onClick={() => void change('workspaces', workspace.id, workspace.status === 'active' ? 'suspended' : 'active')}>{workspace.status === 'active' ? 'Suspend' : 'Reactivate'}</button></li>)}</ul></div>
    </div>
  </section>
}
