import { useEffect, useState } from 'react'

type Release = { id: number; commit_sha: string; image_repository: string; image_digest: string; run_id: number; created_at: string }
type Job = { id: number; release_id: number; operation: string; status: string; generation: number; failure: string; created_at: string }
type Target = { server_id: number; container_port: number; traffic_port: number; health_path: string; live_release_id: number | null; previous_release_id: number | null }
type Server = { id: number; name: string; status: string; online: boolean }
type Event = { event: string; message: string; created_at: string }

async function api<T>(path: string, method = 'GET', value?: unknown): Promise<T> {
  const response = await fetch(path, { method, headers: value === undefined ? undefined : { 'Content-Type': 'application/json' }, body: value === undefined ? undefined : JSON.stringify(value) })
  const body = await response.json()
  if (!response.ok) throw new Error(body.message || 'Deployment service unavailable.')
  return body.result as T
}
const active = (status: string) => ['queued', 'leased', 'checking', 'activating'].includes(status)
const stages = ['queued', 'leased', 'checking', 'activating', 'succeeded']
const stageNames: Record<string, string> = { queued: 'Queued', leased: 'Agent accepted', checking: 'Checking candidate health', activating: 'Switching traffic', succeeded: 'Live', failed: 'Failed' }
const shortSHA = (value: string) => value.slice(0, 12)

export function DeploymentPanel({ workspaceID, projectID, environmentID, canManage }: { workspaceID: number; projectID: number; environmentID: number; canManage: boolean }) {
  const base = `/api/v1/workspaces/${workspaceID}/projects/${projectID}`
  const environment = `${base}/environments/${environmentID}`
  const [target, setTarget] = useState<Target | null>(null)
  const [releases, setReleases] = useState<Release[]>([])
  const [jobs, setJobs] = useState<Job[]>([])
  const [servers, setServers] = useState<Server[]>([])
  const [serverID, setServerID] = useState('')
  const [containerPort, setContainerPort] = useState('8080')
  const [trafficPort, setTrafficPort] = useState('18080')
  const [healthPath, setHealthPath] = useState('/health')
  const [releaseID, setReleaseID] = useState('')
  const [selectedJob, setSelectedJob] = useState<number | null>(null)
  const [events, setEvents] = useState<Event[]>([])
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [loadError, setLoadError] = useState('')
  const [notice, setNotice] = useState('')

  useEffect(() => {
    let mounted = true
    let first = true
    const refresh = async () => {
      try {
        const [nextTarget, nextReleases, nextJobs, nextServers] = await Promise.all([
          api<Target | null>(`${environment}/target`), api<Release[]>(`${base}/releases`),
          api<Job[]>(`${environment}/deployments`), api<Server[]>(`/api/v1/workspaces/${workspaceID}/servers`),
        ])
        if (!mounted) return
        setTarget(nextTarget); setReleases(nextReleases); setJobs(nextJobs); setServers(nextServers)
        if (first) {
          setServerID(nextTarget ? String(nextTarget.server_id) : '')
          setContainerPort(nextTarget ? String(nextTarget.container_port) : '8080')
          setTrafficPort(nextTarget ? String(nextTarget.traffic_port) : '18080')
          setHealthPath(nextTarget?.health_path || '/health')
          setReleaseID(nextReleases[0] ? String(nextReleases[0].id) : '')
          setSelectedJob(nextJobs[0]?.id ?? null)
          first = false
        }
        setLoadError('')
      } catch (err) { if (mounted) setLoadError((err as Error).message) }
      finally { if (mounted) setLoading(false) }
    }
    void refresh()
    const timer = window.setInterval(() => { if (document.visibilityState === 'visible') void refresh() }, 5000)
    return () => { mounted = false; window.clearInterval(timer) }
  }, [base, environment, workspaceID])

  useEffect(() => {
    if (!selectedJob) { setEvents([]); return }
    setEvents([])
    let mounted = true
    const refresh = async () => {
      try { const result = await api<Event[]>(`${environment}/deployments/${selectedJob}/events`); if (mounted) setEvents(result) }
      catch { if (mounted) setEvents([]) }
    }
    void refresh()
    const timer = window.setInterval(() => { if (document.visibilityState === 'visible') void refresh() }, 5000)
    return () => { mounted = false; window.clearInterval(timer) }
  }, [environment, selectedJob])

  const live = releases.find(item => item.id === target?.live_release_id)
  const latest = jobs[0]
  const running = jobs.find(item => active(item.status))
  const candidate = releases.find(item => item.id === running?.release_id)
  const selected = jobs.find(item => item.id === selectedJob)
  const completed = new Set(events.map(item => item.event))
  const assignedServer = servers.find(item => item.id === target?.server_id)
  const serverReady = assignedServer?.status === 'active' && assignedServer.online
  const canDeploy = canManage && !!target && !!serverReady && !running && releases.length > 0

  async function configure(event: React.FormEvent) {
    event.preventDefault(); setBusy(true); setError(''); setNotice('')
    try {
      const result = await api<Target>(`${environment}/target`, 'PUT', { server_id: Number(serverID), container_port: Number(containerPort), traffic_port: Number(trafficPort), health_path: healthPath })
      setTarget(result); setNotice('Deployment target saved.')
    } catch (err) { setError((err as Error).message) }
    finally { setBusy(false) }
  }
  async function request(release: number, operation: 'deploy' | 'rollback') {
    setBusy(true); setError(''); setNotice('')
    try {
      const result = await api<Job>(`${environment}/deployments`, 'POST', { release_id: release, operation, idempotency_key: crypto.randomUUID() })
      setJobs(previous => [result, ...previous.filter(item => item.id !== result.id)])
      setSelectedJob(result.id); setEvents([])
      setNotice(operation === 'rollback' ? 'Rollback queued.' : 'Deployment queued.')
    } catch (err) { setError((err as Error).message) }
    finally { setBusy(false) }
  }
  function rollback() {
    const previous = releases.find(item => item.id === target?.previous_release_id)
    if (!previous || !canDeploy) return
    if (window.confirm(`Roll back to release ${shortSHA(previous.commit_sha)}? This changes the live application after a health check.`)) void request(previous.id, 'rollback')
  }

  return <section className="deployment-panel" aria-label="Deployment">
    <div className="card-heading"><div><h3>Deployment</h3><p className="muted">Configure the server, choose a verified release, and follow its real status.</p></div><span className="step-count">Environment {environmentID}</span></div>
    {loading && <p role="status">Loading deployment state...</p>}
    {loadError && <p className="error" role="alert">{loadError}</p>}
    {error && <p className="error" role="alert">{error}</p>}
    {notice && <p className="success" role="status">{notice}</p>}
    {!loading && <>
      <div className="release-pair">
        <article className="release-card"><span className="status-tag live">Current live release</span>{live ? <><strong>{shortSHA(live.commit_sha)}</strong><code>{live.image_digest}</code><small>Released {new Date(live.created_at).toLocaleString()}</small></> : <p>No release is live yet.</p>}</article>
        <article className="release-card"><span className="status-tag candidate">Candidate release</span>{candidate ? <><strong>{shortSHA(candidate.commit_sha)}</strong><code>{candidate.image_digest}</code><small>{stageNames[running!.status]}</small></> : <p>No candidate is being deployed.</p>}</article>
      </div>
      {latest?.status === 'failed' && <p className="error" role="alert">{latest.failure || 'Deployment failed.'} {live ? 'The recorded live release is unchanged.' : 'No release is live.'}</p>}
      {target && !serverReady && <p className="notice" role="status">The assigned server is {assignedServer?.status === 'revoked' ? 'revoked' : 'offline or pending'}. Deployment actions are unavailable until it is active and online.</p>}
      {!target && <p className="notice">Configure a deployment target before requesting a release.</p>}
      {canManage && <form className="target-form" onSubmit={configure}>
        <h4>Deployment target</h4>
        <label htmlFor={`server-${environmentID}`}>Server</label><select id={`server-${environmentID}`} required value={serverID} onChange={event => setServerID(event.target.value)}><option value="">Choose a server</option>{servers.filter(item => item.status !== 'revoked').map(item => <option key={item.id} value={item.id}>{item.name} ({item.online ? 'online' : item.status})</option>)}</select>
        {servers.length === 0 && <p className="muted">Create and enroll a server in the Servers section first.</p>}
        <div className="target-fields"><div><label htmlFor={`container-port-${environmentID}`}>Container port</label><input id={`container-port-${environmentID}`} type="number" min="1" max="65535" required value={containerPort} onChange={event => setContainerPort(event.target.value)} /></div><div><label htmlFor={`traffic-port-${environmentID}`}>Traffic port</label><input id={`traffic-port-${environmentID}`} type="number" min="1024" max="65535" required value={trafficPort} onChange={event => setTrafficPort(event.target.value)} /></div></div>
        <label htmlFor={`health-path-${environmentID}`}>Health path</label><input id={`health-path-${environmentID}`} required pattern="/[a-zA-Z0-9/_-]{0,200}" value={healthPath} onChange={event => setHealthPath(event.target.value)} />
        <button className="primary compact" disabled={busy || !serverID}>Save target</button>
      </form>}
      <div className="deploy-actions"><h4>Release action</h4>{releases.length === 0 ? <p>No verified releases yet. Publish from the trusted GitHub workflow, then refresh this page.</p> : <><label htmlFor={`release-${environmentID}`}>Verified release</label><select id={`release-${environmentID}`} value={releaseID} onChange={event => setReleaseID(event.target.value)}>{releases.map(item => <option key={item.id} value={item.id}>{shortSHA(item.commit_sha)} · {new Date(item.created_at).toLocaleDateString()}</option>)}</select></>}
        {canManage ? <div className="action-row"><button type="button" className="primary compact" disabled={busy || !canDeploy || !releaseID} onClick={() => void request(Number(releaseID), 'deploy')}>Deploy release</button><button type="button" disabled={busy || !canDeploy || !target?.previous_release_id} onClick={rollback}>Roll back to previous release</button></div> : <p className="muted">You can view deployments; an Owner or Admin must start one.</p>}
        {running && <p className="muted" role="status">Operation in progress. A second deployment is unavailable until it finishes.</p>}
      </div>
      <div className="deployment-history"><h4>Deployment history</h4>{jobs.length === 0 ? <p>No deployments for this environment yet.</p> : <ul>{jobs.map(job => <li key={job.id}><button type="button" className="history-select" aria-pressed={selectedJob === job.id} onClick={() => setSelectedJob(job.id)}><strong>#{job.id} {job.operation}</strong><span className={`status-tag ${job.status}`}>{stageNames[job.status] || job.status}</span><small>{new Date(job.created_at).toLocaleString()}</small></button>{job.status === 'failed' && <p className="error">{job.failure || 'Deployment failed.'}</p>}{job.status === 'failed' && canManage && <button type="button" disabled={busy || !canDeploy} onClick={() => void request(job.release_id, job.operation === 'rollback' ? 'rollback' : 'deploy')}>Retry {job.operation}</button>}</li>)}</ul>}</div>
      {selected && <div className="deployment-progress" aria-live="polite"><h4>Progress for deployment #{selected.id}</h4><ol>{stages.map((stage, index) => <li key={stage} className={selected.status === stage && stage !== 'succeeded' ? 'current' : completed.has(['requested', 'claimed', 'checking', 'activating', 'succeeded'][index]) ? 'done' : ''}>{stageNames[stage]}</li>)}</ol>{selected.status === 'failed' && <p>Stopped: {selected.failure || 'Deployment failed.'}</p>}</div>}
      {selected && <div className="deployment-events"><h4>Deployment event log</h4>{events.length === 0 ? <p>No events recorded yet.</p> : <ol>{events.map((item, index) => <li key={`${item.created_at}-${index}`}><time dateTime={item.created_at}>{new Date(item.created_at).toLocaleTimeString()}</time><span>{item.message}</span></li>)}</ol>}<p className="muted">Events show verified stages and safe summaries. Detailed Docker output is not stored here.</p></div>}
    </>}
  </section>
}
