import { useEffect, useState } from 'react'
import { DeploymentPanel } from './DeploymentPanel'

type Environment = { id: number; name: string }

export function Environments({ endpoint, workspaceID, projectID, canCreate }: { endpoint: string; workspaceID: number; projectID: number; canCreate: boolean }) {
  const [items, setItems] = useState<Environment[]>([])
  const [name, setName] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [selected, setSelected] = useState<Environment | null>(null)
  const [rename, setRename] = useState('')

  useEffect(() => {
    let active = true
    fetch(endpoint).then(async response => {
      const body = await response.json()
      if (!response.ok) throw new Error(body.message)
      if (active) setItems(body.result)
    }).catch(() => { if (active) setError('Unable to load environments.') })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [endpoint])

  async function create(event: React.FormEvent) {
    event.preventDefault()
    setSaving(true)
    setError('')
    try {
      const response = await fetch(endpoint, {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name }),
      })
      const body = await response.json()
      if (!response.ok) throw new Error(body.message)
      setItems(previous => [...previous, body.result])
      setName('')
    } catch (error) {
      setError(error instanceof Error ? error.message : 'Unable to create environment.')
    } finally { setSaving(false) }
  }

  async function renameEnvironment(event: React.FormEvent) {
    event.preventDefault()
    if (!selected) return
    setSaving(true)
    setError('')
    try {
      const response = await fetch(endpoint + '/' + selected.id, {
        method: 'PATCH', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: rename }),
      })
      const body = await response.json()
      if (!response.ok) throw new Error(body.message)
      setItems(previous => previous.map(item => item.id === selected.id ? body.result : item))
      setSelected(body.result)
    } catch (error) {
      setError(error instanceof Error ? error.message : 'Unable to rename environment.')
    } finally { setSaving(false) }
  }

  return <div className="environment-list">
    <h3>Environments {!loading && <span className="muted">({items.length})</span>}</h3>
    {loading && <p role="status">Loading environments…</p>}
    {error && <p className="error" role="alert">{error}</p>}
    {items.map(item => <button key={item.id} className="environment-item" onClick={() => { setSelected(item); setRename(item.name) }}>{item.name}</button>)}
    {selected && <DeploymentPanel key={selected.id} workspaceID={workspaceID} projectID={projectID} environmentID={selected.id} canManage={canCreate} />}
    {selected && canCreate && <form onSubmit={renameEnvironment}>
      <label htmlFor="rename-environment">Rename selected environment</label>
      <input id="rename-environment" required maxLength={100} value={rename} onChange={event => setRename(event.target.value)} />
      <button className="primary" disabled={saving}>Save environment name</button>
    </form>}
    {canCreate && <form onSubmit={create}>
      <label htmlFor="environment-name">New environment</label>
      <input id="environment-name" required maxLength={100} value={name} onChange={event => setName(event.target.value)} />
      <button className="primary" disabled={saving}>{saving ? 'Creating…' : 'Add environment'}</button>
    </form>}
  </div>
}
