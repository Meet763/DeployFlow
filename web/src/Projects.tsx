import { useEffect, useState } from 'react'
import { Environments } from './Environments'
import { GitHubConnection } from './GitHubConnection'

type Project = { id: number; name: string }
function projectFromPath(): number | null {
  const match = /^\/projects\/(\d+)(?:\/|$)/.exec(window.location.pathname)
  return match ? Number(match[1]) : null
}

export function Projects({ workspaceID, canCreate }: { workspaceID: number; canCreate: boolean }) {
  const [projects, setProjects] = useState<Project[]>([])
  const [name, setName] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [selectedProject, setSelectedProject] = useState<number | null>(projectFromPath)
  const [rename, setRename] = useState('')
  const endpoint = '/api/v1/workspaces/' + workspaceID + '/projects'

  useEffect(() => {
    const sync = () => setSelectedProject(projectFromPath())
    window.addEventListener('popstate', sync)
    window.addEventListener('deployflow:navigate', sync)
    return () => { window.removeEventListener('popstate', sync); window.removeEventListener('deployflow:navigate', sync) }
  }, [])
  function selectProject(project: Project) {
    window.history.pushState(null, '', `/projects/${project.id}`)
    window.dispatchEvent(new Event('deployflow:navigate'))
    setSelectedProject(project.id)
    setRename(project.name)
  }

  useEffect(() => {
    let active = true
    fetch(endpoint).then(async response => {
      const body = await response.json()
      if (!response.ok) throw new Error(body.message)
      if (active) setProjects(body.result)
    }).catch(() => { if (active) setError('Unable to load projects.') })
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
      setProjects(previous => [...previous, body.result])
      setName('')
      selectProject(body.result)
    } catch (error) {
      setError(error instanceof Error ? error.message : 'Unable to create project.')
    } finally { setSaving(false) }
  }

  async function renameProject(event: React.FormEvent) {
    event.preventDefault()
    if (!selectedProject) return
    setSaving(true)
    setError('')
    try {
      const response = await fetch(endpoint + '/' + selectedProject, {
        method: 'PATCH', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: rename }),
      })
      const body = await response.json()
      if (!response.ok) throw new Error(body.message)
      setProjects(previous => previous.map(item => item.id === selectedProject ? body.result : item))
      setRename('')
    } catch (error) {
      setError(error instanceof Error ? error.message : 'Unable to rename project.')
    } finally { setSaving(false) }
  }

  return <section id="projects" className="card">
    <h2>Projects {!loading && <span className="muted">({projects.length})</span>}</h2>
    <div className="notice" aria-label="Deployment setup steps"><strong>Set up a deployment</strong><ol><li>Create a project. A staging environment is added for you.</li><li>Select the project and connect its GitHub repository and branch.</li><li>Open Servers, enroll a Linux agent, and wait for it to show online.</li><li>Return to the project, choose the environment, and save its deployment target.</li><li>Publish a verified release through the trusted workflow, then deploy it here.</li></ol><p>Start with the project form below. Deployment needs a verified release and an online server.</p></div>
    {canCreate && <form onSubmit={create}>
      <label htmlFor="project-name">Project name</label>
      <input id="project-name" required maxLength={100} value={name} onChange={event => setName(event.target.value)} />
      <button className="primary" disabled={saving}>{saving ? 'Creating…' : 'Create project'}</button>
    </form>}
    {loading && <p role="status">Loading projects…</p>}
    {error && <p className="error" role="alert">{error}</p>}
    {!loading && projects.length === 0 && <p>No projects in this workspace yet.</p>}
    {projects.map(project => <div className="setup-step" key={project.id}><span>P</span><button className="text-button" onClick={() => selectProject(project)} aria-pressed={selectedProject === project.id}>{project.name}</button><span>Project</span></div>)}
    {selectedProject && projects.some(item => item.id === selectedProject) && <Environments key={selectedProject} endpoint={endpoint + '/' + selectedProject + '/environments'} workspaceID={workspaceID} projectID={selectedProject} canCreate={canCreate} />}
    {selectedProject && projects.some(item => item.id === selectedProject) && <GitHubConnection workspaceID={workspaceID} projectID={selectedProject} canEdit={canCreate} />}
    {selectedProject && canCreate && <form onSubmit={renameProject}>
      <label htmlFor="rename-project">Rename selected project</label>
      <input id="rename-project" required maxLength={100} value={rename} onChange={event => setRename(event.target.value)} />
      <button className="primary" disabled={saving}>Save project name</button>
    </form>}
  </section>
}
