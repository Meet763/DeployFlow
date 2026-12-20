import { useEffect, useState } from 'react'

type Resource = { id: number; name: string; alias: string; server_id: number; interval_hours?: number; retention_days?: number; enabled?: boolean }
type Server = { id: number; name: string; status: string; online: boolean }
type Job = { id: number; kind: string; status: string; file_root_id?: number; database_target_id?: number; args: Record<string, unknown>; result?: Record<string, unknown>; error_code?: string; created_at: string }
type Entry = { name: string; type: string; size: number; modified_at: string }
type Setting = { version: number; trash_retention_days: number; backup_retention_days: number }
type Credential = { id: number; name: string; purpose: string; agent_key: string; status: string }
type Audit = { id: number; actor_type: string; action: string; target_type: string; target_id: number | null; outcome: string; created_at: string }
async function api<T>(path: string, method = 'GET', value?: unknown): Promise<T> {
  const response = await fetch(path, { method, headers: value === undefined ? undefined : { 'Content-Type': 'application/json' }, body: value === undefined ? undefined : JSON.stringify(value) })
  const body = await response.json()
  if (!response.ok) throw new Error(body.message || 'Operation service unavailable.')
  return body.result as T
}
const idempotency = () => crypto.randomUUID()
const errorNames: Record<string, string> = { path_denied: 'Path is outside the registered root.', version_changed: 'File changed. Preview it again.', not_found: 'File was not found.', destination_exists: 'A file already exists at the restore destination.', backup_failed: 'Database backup failed.', storage_failed: 'Backup storage failed.', restore_failed: 'Isolated restore failed.', validation_failed: 'Restored data failed validation.', configuration_missing: 'Agent configuration is missing.', agent_disconnected: 'Agent disconnected after retries.', operation_failed: 'Operation failed.' }

export function OperationsPanel({ workspaceID, canManage }: { workspaceID: number; canManage: boolean }) {
  const base = `/api/v1/workspaces/${workspaceID}`
  const [roots, setRoots] = useState<Resource[]>([])
  const [databases, setDatabases] = useState<Resource[]>([])
  const [servers, setServers] = useState<Server[]>([])
  const [jobs, setJobs] = useState<Job[]>([])
  const [settings, setSettings] = useState<Setting | null>(null)
  const [credentials, setCredentials] = useState<Credential[]>([])
  const [audits, setAudits] = useState<Audit[]>([])
  const [rootName, setRootName] = useState('')
  const [rootAlias, setRootAlias] = useState('UPLOADS')
  const [databaseName, setDatabaseName] = useState('')
  const [databaseAlias, setDatabaseAlias] = useState('MAIN')
  const [serverID, setServerID] = useState('')
  const [selectedRoot, setSelectedRoot] = useState('')
  const [selectedDatabase, setSelectedDatabase] = useState('')
  const [relativePath, setRelativePath] = useState('')
  const [previewJobID, setPreviewJobID] = useState<number | null>(null)
  const [listJobID, setListJobID] = useState<number | null>(null)
  const [credentialName, setCredentialName] = useState('')
  const [credentialPurpose, setCredentialPurpose] = useState('database')
  const [credentialKey, setCredentialKey] = useState('MAIN')
  const [trashDays, setTrashDays] = useState('14')
  const [backupDays, setBackupDays] = useState('14')
  const [policyHours, setPolicyHours] = useState('24')
  const [policyDays, setPolicyDays] = useState('14')
  const [policyEnabled, setPolicyEnabled] = useState(false)
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  useEffect(() => {
    let mounted = true
    const load = async () => {
      try {
        const [nextRoots, nextDatabases, nextServers, nextJobs, nextSettings] = await Promise.all([
          api<Resource[]>(`${base}/file-roots`), api<Resource[]>(`${base}/databases`), api<Server[]>(`${base}/servers`),
          api<Job[]>(`${base}/operations`), api<Setting>(`${base}/settings`),
        ])
        if (!mounted) return
        setRoots(nextRoots); setDatabases(nextDatabases); setServers(nextServers); setJobs(nextJobs); setSettings(nextSettings)
        setSelectedRoot(current => current || String(nextRoots[0]?.id || ''))
        setSelectedDatabase(current => current || String(nextDatabases[0]?.id || ''))
        setServerID(current => current || String(nextServers.find(item => item.status === 'active')?.id || ''))
        setTrashDays(current => current === '14' ? String(nextSettings.trash_retention_days) : current)
        setBackupDays(current => current === '14' ? String(nextSettings.backup_retention_days) : current)
      } catch (err) { if (mounted) setError((err as Error).message) }
      finally { if (mounted) setLoading(false) }
    }
    void load()
    const timer = window.setInterval(() => { if (document.visibilityState === 'visible') void api<Job[]>(`${base}/operations`).then(value => { if (mounted) setJobs(value) }).catch(() => {}) }, 5000)
    return () => { mounted = false; clearInterval(timer) }
  }, [base])
  useEffect(() => { if (!canManage) return; let mounted = true; Promise.all([api<Credential[]>(`${base}/credential-references`), api<Audit[]>(`${base}/audit`)]).then(([refs, events]) => { if (mounted) { setCredentials(refs); setAudits(events) } }).catch(() => {}); return () => { mounted = false } }, [base, canManage])
  useEffect(() => { const current = databases.find(item => item.id === Number(selectedDatabase)); if (current) { setPolicyHours(String(current.interval_hours || 24)); setPolicyDays(String(current.retention_days || 14)); setPolicyEnabled(Boolean(current.enabled)) } }, [databases, selectedDatabase])

  const preview = jobs.find(item => item.id === previewJobID)
  const listing = jobs.find(item => item.id === listJobID)
  const entries = listing?.status === 'succeeded' && Array.isArray(listing.result?.entries) ? listing.result.entries as Entry[] : []
  const safePreview = preview?.status === 'succeeded' && preview.args?.path === relativePath ? preview.result : null
  const activeServer = servers.find(item => item.id === Number(serverID))
  const rootServer = servers.find(item => item.id === roots.find(root => root.id === Number(selectedRoot))?.server_id)
  const databaseServer = servers.find(item => item.id === databases.find(database => database.id === Number(selectedDatabase))?.server_id)
  async function action<T>(run: () => Promise<T>, success: string, after?: (result: T) => void) {
    setBusy(true); setError(''); setNotice('')
    try { const value = await run(); after?.(value); setNotice(success) }
    catch (err) { setError((err as Error).message) }
    finally { setBusy(false) }
  }
  async function queue(resource: 'file-roots' | 'databases', id: number, kind: string, fields: Record<string, unknown>, after?: (job: Job) => void) {
    await action(() => api<Job>(`${base}/${resource}/${id}/operations`, 'POST', { kind, idempotency_key: idempotency(), ...fields }), `${kind.replace('_', ' ')} queued.`, job => { setJobs(current => [job, ...current]); after?.(job) })
  }
  const rootID = Number(selectedRoot), databaseID = Number(selectedDatabase)
  const backups = jobs.filter(item => item.kind === 'backup' && item.database_target_id === databaseID && item.status === 'succeeded')
  const trash = jobs.filter(item => item.kind === 'file_trash' && item.file_root_id === rootID && item.status === 'succeeded' && !jobs.some(restore => restore.kind === 'file_restore' && restore.status === 'succeeded' && restore.args?.trash_job_id === item.id))

  return <section id="operations" className="card operations-panel" aria-label="Operations">
    <h2>Files, databases and operations</h2>
    {loading && <p role="status">Loading operational resources...</p>}
    {error && <p className="error" role="alert">{error}</p>}
    {notice && <p className="success" role="status">{notice}</p>}
    {!loading && <>
      {canManage && <div className="operations-grid">
        <form onSubmit={event => { event.preventDefault(); void action(() => api<Resource>(`${base}/file-roots`, 'POST', { server_id: Number(serverID), name: rootName, alias: rootAlias }), 'File root registered.', value => { setRoots(current => [...current, value]); setSelectedRoot(String(value.id)); setRootName('') }) }}>
          <h3>Register file root</h3><p className="muted">The agent must map this alias to an approved host directory.</p>
          <label htmlFor={`ops-server-${workspaceID}`}>Server</label><select id={`ops-server-${workspaceID}`} required value={serverID} onChange={event => setServerID(event.target.value)}><option value="">Choose a server</option>{servers.filter(item => item.status === 'active').map(item => <option key={item.id} value={item.id}>{item.name} ({item.online ? 'online' : 'offline'})</option>)}</select>
          <label htmlFor={`root-name-${workspaceID}`}>Root name</label><input id={`root-name-${workspaceID}`} required maxLength={100} value={rootName} onChange={event => setRootName(event.target.value)} />
          <label htmlFor={`root-alias-${workspaceID}`}>Agent root alias</label><input id={`root-alias-${workspaceID}`} required pattern="[A-Z][A-Z0-9_]{1,31}" value={rootAlias} onChange={event => setRootAlias(event.target.value.toUpperCase())} />
          <button className="primary compact" disabled={busy || !activeServer}>Register root</button>
        </form>
        <form onSubmit={event => { event.preventDefault(); void action(() => api<Resource>(`${base}/databases`, 'POST', { server_id: Number(serverID), name: databaseName, alias: databaseAlias }), 'Database registered.', value => { setDatabases(current => [...current, value]); setSelectedDatabase(String(value.id)); setDatabaseName('') }) }}>
          <h3>Register PostgreSQL target</h3><p className="muted">The agent resolves the alias to a database URL; passwords stay on the host.</p>
          <label htmlFor={`db-name-${workspaceID}`}>Database name</label><input id={`db-name-${workspaceID}`} required maxLength={100} value={databaseName} onChange={event => setDatabaseName(event.target.value)} />
          <label htmlFor={`db-alias-${workspaceID}`}>Agent database alias</label><input id={`db-alias-${workspaceID}`} required pattern="[A-Z][A-Z0-9_]{1,31}" value={databaseAlias} onChange={event => setDatabaseAlias(event.target.value.toUpperCase())} />
          <button className="primary compact" disabled={busy || !activeServer}>Register database</button>
        </form>
      </div>}
      <div className="operations-grid">
        <section className="operation-card" aria-label="Files"><h3>Files</h3>
          {roots.length === 0 ? <p>No file root registered yet.</p> : <><label htmlFor={`choose-root-${workspaceID}`}>Registered root</label><select id={`choose-root-${workspaceID}`} value={selectedRoot} onChange={event => { setSelectedRoot(event.target.value); setPreviewJobID(null); setListJobID(null) }}>{roots.map(root => <option key={root.id} value={root.id}>{root.name} ({root.alias})</option>)}</select>
          {rootServer && !rootServer.online && <p className="notice">Agent offline. Requests will remain queued.</p>}
          <label htmlFor={`relative-path-${workspaceID}`}>Relative path inside root</label><input id={`relative-path-${workspaceID}`} value={relativePath} onChange={event => { setRelativePath(event.target.value); setPreviewJobID(null) }} placeholder="folder or file.txt" />
          <div className="action-row"><button type="button" disabled={busy} onClick={() => void queue('file-roots', rootID, 'file_list', { path: relativePath }, job => setListJobID(job.id))}>Browse folder</button><button type="button" disabled={busy || !relativePath} onClick={() => void queue('file-roots', rootID, 'file_stat', { path: relativePath }, job => setPreviewJobID(job.id))}>Preview file</button></div>
          {listing?.status === 'leased' && <p role="status">Listing in progress...</p>}{listing?.status === 'queued' && <p role="status">Listing queued...</p>}
          {listing?.status === 'succeeded' && (entries.length === 0 ? <p>Folder is empty.</p> : <ul className="file-entries">{entries.map(entry => <li key={entry.name}><button type="button" onClick={() => { setRelativePath([String(listing.args?.path || ''), entry.name].filter(Boolean).join('/')); setPreviewJobID(null) }}>{entry.name}</button><span>{entry.type} · {entry.size} bytes</span></li>)}</ul>)}
          {preview?.status === 'queued' || preview?.status === 'leased' ? <p role="status">Preview in progress...</p> : null}
          {safePreview && <div className="notice"><p><strong>{relativePath}</strong> · {String(safePreview.size)} bytes · changed {new Date(String(safePreview.modified_at)).toLocaleString()}</p><p>Version: <code>{String(safePreview.version).slice(0, 16)}...</code></p>{typeof safePreview.preview === 'string' && safePreview.preview !== '' ? <pre className="file-preview">{safePreview.preview}{safePreview.truncated ? '\n… preview limited to 4 KiB' : ''}</pre> : <p>Text preview unavailable for this file.</p>}{canManage && <button type="button" disabled={busy || !rootServer?.online} onClick={() => { if (window.confirm(`Move ${relativePath} to trash?`)) void queue('file-roots', rootID, 'file_trash', { path: relativePath, expected_version: safePreview.version, confirmed: true }) }}>Move to trash</button>}</div>}
          <h4>Trash</h4>{trash.length === 0 ? <p>No files in trash.</p> : <ul className="file-entries">{trash.map(item => <li key={item.id}><span>{String(item.result?.path || item.args?.path)}</span>{canManage && <button type="button" disabled={busy || !rootServer?.online} onClick={() => { if (window.confirm(`Restore ${String(item.result?.path || item.args?.path)}? Existing files will not be overwritten.`)) void queue('file-roots', rootID, 'file_restore', { trash_job_id: item.id, confirmed: true }) }}>Restore</button>}</li>)}</ul>}</>}
        </section>
        <section className="operation-card" aria-label="Databases"><h3>Database backups</h3>
          {databases.length === 0 ? <p>No PostgreSQL target registered yet.</p> : <><label htmlFor={`choose-db-${workspaceID}`}>Database target</label><select id={`choose-db-${workspaceID}`} value={selectedDatabase} onChange={event => setSelectedDatabase(event.target.value)}>{databases.map(item => <option key={item.id} value={item.id}>{item.name} ({item.alias})</option>)}</select>
          {databaseServer && !databaseServer.online && <p className="notice">Agent offline. Backups will remain queued.</p>}
          {canManage && <><form onSubmit={event => { event.preventDefault(); void action(() => api<Resource>(`${base}/databases/${databaseID}/policy`, 'PUT', { interval_hours: Number(policyHours), retention_days: Number(policyDays), enabled: policyEnabled }), 'Backup policy saved.', value => setDatabases(current => current.map(item => item.id === value.id ? value : item))) }}>
            <label htmlFor={`interval-${workspaceID}`}>Interval in hours</label><input id={`interval-${workspaceID}`} type="number" min="1" max="168" value={policyHours} onChange={event => setPolicyHours(event.target.value)} />
            <label htmlFor={`retention-${workspaceID}`}>Retention days</label><input id={`retention-${workspaceID}`} type="number" min="1" max="365" value={policyDays} onChange={event => setPolicyDays(event.target.value)} />
            <label className="inline-check"><input type="checkbox" checked={policyEnabled} onChange={event => setPolicyEnabled(event.target.checked)} /> Enable scheduled backups</label>
            <button type="submit" disabled={busy}>Save policy</button>
          </form><button type="button" className="primary compact" disabled={busy || !databaseServer?.online} onClick={() => void queue('databases', databaseID, 'backup', {})}>Run backup now</button></>}
          <h4>Recovery points</h4>{backups.length === 0 ? <p>No successful backups yet.</p> : <ul className="file-entries">{backups.map(item => <li key={item.id}><div><strong>Backup #{item.id}</strong><small>{String(item.result?.bytes || 0)} bytes · {new Date(item.created_at).toLocaleString()}</small></div>{canManage && <button type="button" disabled={busy || !databaseServer?.online} onClick={() => void queue('databases', databaseID, 'restore_test', { backup_job_id: item.id })}>Test restore</button>}</li>)}</ul>}</>}
        </section>
      </div>
      <section className="operation-card"><h3>Operation progress</h3>{jobs.length === 0 ? <p>No operations yet.</p> : <ul className="operation-jobs">{jobs.slice(0, 20).map(job => <li key={job.id}><strong>#{job.id} {job.kind.replace('_', ' ')}</strong><span>{job.status}</span>{job.error_code && <small className="error">{errorNames[job.error_code] || 'Operation failed.'}</small>}{job.kind === 'restore_test' && job.status === 'succeeded' && <small>Restore validated: {String(job.result?.validation_result || 'completed')}</small>}</li>)}</ul>}</section>
      {canManage && <div className="operations-grid">
        <section className="operation-card"><h3>Credential references</h3><p className="muted">Only names and agent keys are stored here. Configure values in the agent environment.</p>
          <form onSubmit={event => { event.preventDefault(); void action(() => api<Credential>(`${base}/credential-references`, 'POST', { name: credentialName, purpose: credentialPurpose, agent_key: credentialKey }), 'Credential reference added.', value => { setCredentials(current => [value, ...current]); setCredentialName('') }) }}><label htmlFor={`cred-name-${workspaceID}`}>Reference name</label><input id={`cred-name-${workspaceID}`} value={credentialName} onChange={event => setCredentialName(event.target.value)} required /><label htmlFor={`cred-purpose-${workspaceID}`}>Purpose</label><select id={`cred-purpose-${workspaceID}`} value={credentialPurpose} onChange={event => setCredentialPurpose(event.target.value)}><option value="database">Database</option><option value="registry">Registry</option><option value="backup_storage">Backup storage</option><option value="application">Application</option></select><label htmlFor={`cred-key-${workspaceID}`}>Agent key</label><input id={`cred-key-${workspaceID}`} value={credentialKey} onChange={event => setCredentialKey(event.target.value.toUpperCase())} pattern="[A-Z][A-Z0-9_]{1,63}" required /><button type="submit" disabled={busy}>Add reference</button></form>
          <ul className="file-entries">{credentials.map(item => <li key={item.id}><span>{item.name} · {item.purpose} · {item.agent_key} · {item.status}</span>{item.status === 'active' && <button type="button" onClick={() => { if (window.confirm(`Revoke reference ${item.name}?`)) void action(() => api(`${base}/credential-references/${item.id}/revoke`, 'POST', { confirmed: true }), 'Reference revoked.', () => setCredentials(current => current.map(ref => ref.id === item.id ? { ...ref, status: 'revoked' } : ref))) }}>Revoke</button>}</li>)}</ul>
        </section>
        <section className="operation-card"><h3>Workspace settings</h3>{settings && <form onSubmit={event => { event.preventDefault(); void action(() => api<Setting>(`${base}/settings`, 'PUT', { version: settings.version, trash_retention_days: Number(trashDays), backup_retention_days: Number(backupDays) }), 'Settings saved.', setSettings) }}><label htmlFor={`trash-days-${workspaceID}`}>Trash retention days</label><input id={`trash-days-${workspaceID}`} type="number" min="1" max="90" value={trashDays} onChange={event => setTrashDays(event.target.value)} /><label htmlFor={`backup-days-${workspaceID}`}>Default backup retention days</label><input id={`backup-days-${workspaceID}`} type="number" min="1" max="365" value={backupDays} onChange={event => setBackupDays(event.target.value)} /><button type="submit" disabled={busy}>Save settings</button></form>}</section>
      </div>}
      {canManage && <section className="operation-card"><h3>Workspace audit</h3>{audits.length === 0 ? <p>No audit events yet.</p> : <ul className="operation-jobs">{audits.slice(0, 20).map(item => <li key={item.id}><strong>{item.action.replaceAll('_', ' ')}</strong><span>{item.outcome}</span><small>{item.target_type} #{item.target_id} · {new Date(item.created_at).toLocaleString()}</small></li>)}</ul>}</section>}
    </>}
  </section>
}
