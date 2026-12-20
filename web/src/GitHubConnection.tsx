import { useEffect, useState } from 'react'

type Repo = { id: number; full_name: string; private: boolean; default_branch: string; archived: boolean }
type Installation = { id: number; account: string; status: string }
type Connection = { full_name: string; branch: string; private: boolean; status: string } | null

async function api<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
  const response = await fetch(path, { method, headers: body ? { 'Content-Type': 'application/json' } : undefined, body: body ? JSON.stringify(body) : undefined })
  const envelope = await response.json()
  if (!response.ok) throw new Error(envelope.message || 'GitHub request failed.')
  return envelope.result as T
}

export function GitHubConnection({ workspaceID, projectID, canEdit }: { workspaceID: number; projectID: number; canEdit: boolean }) {
  const base = `/api/v1/workspaces/${workspaceID}`
  const project = `${base}/projects/${projectID}/github`
  const [connection, setConnection] = useState<Connection>(null)
  const [installations, setInstallations] = useState<Installation[]>([])
  const [installationID, setInstallationID] = useState(0)
  const [repos, setRepos] = useState<Repo[]>([])
  const [name, setName] = useState('')
  const [branch, setBranch] = useState('')
  const [branches, setBranches] = useState<string[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let active = true
    Promise.all([api<Connection>(project), api<Installation[]>(`${base}/github/installations`)]).then(([link, installs]) => {
      if (active) { setConnection(link); setInstallations(installs) }
    }).catch(err => { if (active) setError(err.message) })
    return () => { active = false }
  }, [base, project])

  async function install() {
    setError('')
    try { const result = await api<{ url: string }>(`${base}/github/setup`, 'POST', {}); window.location.assign(result.url) }
    catch (err) { setError((err as Error).message) }
  }
  async function lookup() {
    setBusy(true); setError('')
    try {
      if (installationID) {
        const list = await api<Repo[]>(`${base}/github/installations/${installationID}/repositories`)
        setRepos(list); setName(list[0]?.full_name || '')
      } else {
        const repo = await api<Repo>(`/api/v1/github/public-repository?full_name=${encodeURIComponent(name.trim())}`)
        setRepos([repo]); setName(repo.full_name)
      }
    } catch (err) { setError((err as Error).message) }
    finally { setBusy(false) }
  }
  async function loadBranches(fullName: string) {
    setName(fullName); setBusy(true); setError('')
    try {
      const list = await api<{ name: string }[]>(`${project}/branches?full_name=${encodeURIComponent(fullName)}&installation_id=${installationID}`)
      setBranches(list.map(item => item.name)); setBranch(list[0]?.name || '')
    } catch (err) { setError((err as Error).message) }
    finally { setBusy(false) }
  }
  async function connect() {
    setBusy(true); setError('')
    try {
      await api(project, 'PUT', { installation_id: installationID, full_name: name, branch })
      setConnection(await api<Connection>(project))
    } catch (err) { setError((err as Error).message) }
    finally { setBusy(false) }
  }
  async function disconnect() {
    setBusy(true); setError('')
    try { await api(project, 'DELETE', {}); setConnection(null) }
    catch (err) { setError((err as Error).message) }
    finally { setBusy(false) }
  }

  return <section className="github-connection" aria-label="GitHub repository">
    <h3>GitHub repository</h3>
    {error && <p className="error" role="alert">{error}</p>}
    {connection ? <div><p><strong>{connection.full_name}</strong> · {connection.branch} · {connection.private ? 'Private' : 'Public'}</p><p>Access: {connection.status}</p>{canEdit && <button className="text-button" disabled={busy} onClick={disconnect}>Disconnect repository</button>}</div> : <p>No repository connected to this project.</p>}
    {canEdit && <div>
      <p>Connect a public repository by name, or install the DeployFlow GitHub App for private repositories.</p>
      <button type="button" className="text-button" onClick={install}>Install or update GitHub App</button>
      <label htmlFor={`github-install-${projectID}`}>Repository access</label>
      <select id={`github-install-${projectID}`} value={installationID} onChange={event => { setInstallationID(Number(event.target.value)); setRepos([]); setBranches([]) }}>
        <option value={0}>Public repository</option>
        {installations.map(item => <option key={item.id} value={item.id} disabled={item.status !== 'active'}>{item.account} ({item.status})</option>)}
      </select>
      {!installationID && <><label htmlFor={`github-name-${projectID}`}>Owner/repository</label><input id={`github-name-${projectID}`} value={name} onChange={event => setName(event.target.value)} placeholder="owner/repository" /></>}
      <button type="button" disabled={busy || (!installationID && !name.trim())} onClick={lookup}>{busy ? 'Loading…' : 'Find repositories'}</button>
      {repos.length > 0 && <><label htmlFor={`github-repo-${projectID}`}>Repository</label><select id={`github-repo-${projectID}`} value={name} onChange={event => { setName(event.target.value); setBranches([]) }}><option value="">Choose repository</option>{repos.filter(item => !item.archived).map(item => <option value={item.full_name} key={item.id}>{item.full_name}{item.private ? ' (private)' : ''}</option>)}</select><button type="button" disabled={busy || !name} onClick={() => loadBranches(name)}>Load branches</button></>}
      {branches.length > 0 && <><label htmlFor={`github-branch-${projectID}`}>Deployment branch</label><select id={`github-branch-${projectID}`} value={branch} onChange={event => setBranch(event.target.value)}>{branches.map(item => <option key={item} value={item}>{item}</option>)}</select><button type="button" className="primary" disabled={busy || !branch} onClick={connect}>Connect repository</button></>}
    </div>}
  </section>
}
