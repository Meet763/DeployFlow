import { useEffect, useState } from 'react'
import { Projects } from './Projects'
import { Members } from './Members'
import { Servers } from './Servers'
import { OperationsPanel } from './OperationsPanel'

type Workspace = { id: number; name: string; role: string }

export function Workspaces({ module, onNavigate }: { module: 'overview' | 'projects' | 'servers' | 'operations' | 'members'; onNavigate: (module: 'projects') => void }) {
  const [items, setItems] = useState<Workspace[]>([])
  const [name, setName] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [selected, setSelected] = useState<number | null>(null)
  const workspace = items.find(item => item.id === selected)

  useEffect(() => {
    let active = true
    fetch('/api/v1/workspaces').then(async response => {
      const body = await response.json()
      if (!response.ok) throw new Error(body.message)
      if (active) {
        setItems(body.result)
        setSelected(previous => {
          const saved = Number(sessionStorage.getItem('deployflow-workspace'))
          return previous ?? body.result.find((item: Workspace) => item.id === saved)?.id ?? body.result[0]?.id ?? null
        })
      }
    }).catch(() => { if (active) setError('Unable to load workspaces.') })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [])

  async function create(event: React.FormEvent) {
    event.preventDefault()
    setSaving(true)
    setError('')
    try {
      const response = await fetch('/api/v1/workspaces', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name }),
      })
      const body = await response.json()
      if (!response.ok) throw new Error(body.message)
      setItems(previous => [...previous, body.result])
      setSelected(body.result.id)
      sessionStorage.setItem('deployflow-workspace', String(body.result.id))
      setName('')
      onNavigate('projects')
    } catch (error) {
      setError(error instanceof Error ? error.message : 'Unable to create workspace.')
    } finally { setSaving(false) }
  }

  return <section id="workspaces" className="card">
    <h2>Your workspaces {!loading && <span className="muted">({items.length})</span>}</h2>
    {loading && <p role="status">Loading workspaces…</p>}
    {error && <p className="error" role="alert">{error}</p>}
    {!loading && !error && items.length === 0 && <p>Create a workspace to organize your projects and servers.</p>}
    {items.map(item => <div className="setup-step" key={item.id}><span>{item.name.charAt(0).toUpperCase()}</span><button className="text-button" onClick={() => { setSelected(item.id); sessionStorage.setItem('deployflow-workspace', String(item.id)) }} aria-pressed={selected === item.id}>{item.name}</button><span>{item.role}</span></div>)}
    {workspace && module === 'projects' && <Projects key={workspace.id} workspaceID={workspace.id} canCreate={workspace.role === 'owner' || workspace.role === 'admin'} />}
    {workspace && module === 'servers' && <Servers key={'servers-' + workspace.id} workspaceID={workspace.id} canManage={workspace.role === 'owner' || workspace.role === 'admin'} />}
    {workspace && module === 'operations' && <OperationsPanel key={'operations-' + workspace.id} workspaceID={workspace.id} canManage={workspace.role === 'owner' || workspace.role === 'admin'} />}
    {workspace && module === 'members' && <Members key={'members-' + workspace.id} workspaceID={workspace.id} role={workspace.role} />}
    {module === 'overview' && <form onSubmit={create}>
      <label htmlFor="workspace-name">New workspace name</label>
      <input id="workspace-name" required maxLength={100} value={name} onChange={event => setName(event.target.value)} />
      <button className="primary" disabled={saving}>{saving ? 'Creating…' : 'Create workspace'}</button>
    </form>}
  </section>
}
