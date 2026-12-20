import { useEffect, useState } from 'react'

type Member = { user_id: number; email: string; role: string }

export function Members({ workspaceID, role }: { workspaceID: number; role: string }) {
  const [items, setItems] = useState<Member[]>([])
  const [email, setEmail] = useState('')
  const [newRole, setNewRole] = useState('member')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const endpoint = '/api/v1/workspaces/' + workspaceID + '/members'

  useEffect(() => {
    let active = true
    fetch(endpoint).then(async response => {
      const body = await response.json()
      if (!response.ok) throw new Error(body.message)
      if (active) setItems(body.result)
    }).catch(() => { if (active) setError('Unable to load members.') })
    return () => { active = false }
  }, [endpoint])

  async function add(event: React.FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      const response = await fetch(endpoint, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ email, role: newRole }) })
      const body = await response.json()
      if (!response.ok) throw new Error(body.message)
      setItems(previous => [...previous, body.result])
      setEmail('')
    } catch (error) { setError(error instanceof Error ? error.message : 'Unable to add member.') }
    finally { setBusy(false) }
  }

  async function remove(member: Member) {
    if (!window.confirm('Remove ' + member.email + ' from this workspace?')) return
    setError('')
    try {
      const response = await fetch(endpoint + '/' + member.user_id, { method: 'DELETE', headers: { 'Content-Type': 'application/json' } })
      const body = await response.json()
      if (!response.ok) throw new Error(body.message)
      setItems(previous => previous.filter(item => item.user_id !== member.user_id))
    } catch (error) { setError(error instanceof Error ? error.message : 'Unable to remove member.') }
  }

  return <div className="environment-list">
    <h3>Members</h3>
    {error && <p className="error" role="alert">{error}</p>}
    {items.map(member => <div className="setup-step" key={member.user_id}>
      <span>{member.email.charAt(0).toUpperCase()}</span><div><strong>{member.email}</strong><small>{member.role}</small></div>
      {(role === 'owner' || role === 'admin' && member.role === 'member') && member.role !== 'owner' &&
        <button className="text-button" onClick={() => remove(member)}>Remove</button>}
    </div>)}
    {(role === 'owner' || role === 'admin') && <form onSubmit={add}>
      <label htmlFor="member-email">Existing account email</label>
      <input id="member-email" type="email" required value={email} onChange={event => setEmail(event.target.value)} />
      <label htmlFor="member-role">Role</label>
      <select id="member-role" value={newRole} onChange={event => setNewRole(event.target.value)}>
        <option value="member">Member</option>
        {role === 'owner' && <option value="admin">Admin</option>}
      </select>
      <button className="primary" disabled={busy}>{busy ? 'Adding…' : 'Add member'}</button>
    </form>}
  </div>
}
