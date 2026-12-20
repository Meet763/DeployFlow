import { useEffect, useState } from 'react'

type Server = { id: number; name: string; status: string; online: boolean; last_seen_at: string | null; capabilities: Record<string, unknown>; credential_version: number }
async function api<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
  const response = await fetch(path, { method, headers: body ? { 'Content-Type': 'application/json' } : undefined, body: body ? JSON.stringify(body) : undefined })
  const data = await response.json()
  if (!response.ok) throw new Error(data.message || 'Server request failed.')
  return data.result as T
}
export function Servers({ workspaceID, canManage }: { workspaceID: number; canManage: boolean }) {
  const endpoint = `/api/v1/workspaces/${workspaceID}/servers`
  const [items, setItems] = useState<Server[]>([])
  const [name, setName] = useState('')
  const [code, setCode] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function refresh() { setItems(await api<Server[]>(endpoint)) }
  useEffect(() => { let active = true; api<Server[]>(endpoint).then(result => { if (active) setItems(result) }).catch(err => { if (active) setError(err.message) }); return () => { active = false } }, [endpoint])
  async function create(event: React.FormEvent) { event.preventDefault(); setBusy(true); setError(''); try { const result = await api<{ enrollment_code: string }>(endpoint, 'POST', { name }); setCode(result.enrollment_code); setName(''); await refresh() } catch (err) { setError((err as Error).message) } finally { setBusy(false) } }
  async function issue(id: number) { setBusy(true); setError(''); try { const result = await api<{ enrollment_code: string }>(`${endpoint}/${id}/enrollment-code`, 'POST', {}); setCode(result.enrollment_code) } catch (err) { setError((err as Error).message) } finally { setBusy(false) } }
  async function revoke(id: number) { if (!window.confirm('Revoke this server credential? The agent will stop connecting.')) return; setBusy(true); setError(''); try { await api(`${endpoint}/${id}/revoke`, 'POST', {}); await refresh() } catch (err) { setError((err as Error).message) } finally { setBusy(false) } }
  return <section id="servers" className="card">
    <h2>Servers <span className="muted">({items.length})</span></h2>
    {error && <p className="error" role="alert">{error}</p>}
    {items.length === 0 && <p>No servers enrolled in this workspace.</p>}
    {items.map(server => <div className="setup-step" key={server.id}><span>S</span><div><strong>{server.name}</strong><br /><small>{server.status}{server.last_seen_at ? ` · Last seen ${new Date(server.last_seen_at).toLocaleString()}` : ''}</small><br /><small>{server.capabilities?.os ? `${server.capabilities.os} · ${server.capabilities.arch}` : 'Capabilities pending'}</small></div>{canManage && server.status === 'pending' && <button type="button" disabled={busy} onClick={() => issue(server.id)}>New enrollment code</button>}{canManage && server.status !== 'revoked' && <button type="button" disabled={busy} onClick={() => revoke(server.id)}>Revoke</button>}</div>)}
    {canManage && <form onSubmit={create}><label htmlFor="server-name">New server name</label><input id="server-name" required maxLength={100} value={name} onChange={event => setName(event.target.value)} /><button className="primary" disabled={busy}>Create server</button></form>}
    {code && <div className="notice" role="status"><p>Enrollment code expires in 15 minutes and works once. Copy it now.</p><code>{code}</code><p>On your Linux server, build and install the agent using the backend guide. Then run <code>printf '%s' 'YOUR_CODE' | deployflow-agent -mode enroll -api https://YOUR_API -code-stdin</code> with this code in place of YOUR_CODE.</p><button type="button" onClick={() => setCode('')}>Hide code</button></div>}
  </section>
}
