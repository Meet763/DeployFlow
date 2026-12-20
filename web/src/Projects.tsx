import { useEffect, useState } from 'react'
import { Environments } from './Environments'
import { GitHubConnection } from './GitHubConnection'

type Project = { id: number; name: string }

export function Projects({ workspaceID, canCreate }: { workspaceID: number; canCreate: boolean }) {
  const [projects, setProjects] = useState<Project[]>([])
  const [name, setName] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [selectedProject, setSelectedProject] = useState<number | null>(null)
  const [rename, setRename] = useState('')
  const endpoint = '/api/v1/workspaces/' + workspaceID + '/projects'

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
    {loading && <p role="status">Loading projects…</p>}
    {error && <p className="error" role="alert">{error}</p>}
    {!loading && projects.length === 0 && <p>No projects in this workspace yet.</p>}
    {projects.map(project => <div className="setup-step" key={project.id}><span>P</span><button className="text-button" onClick={() => { setSelectedProject(project.id); setRename(project.name) }} aria-pressed={selectedProject === project.id}>{project.name}</button><span>Project</span></div>)}
    {selectedProject && <Environments key={selectedProject} endpoint={endpoint + '/' + selectedProject + '/environments'} workspaceID={workspaceID} projectID={selectedProject} canCreate={canCreate} />}
    {selectedProject && <GitHubConnection workspaceID={workspaceID} projectID={selectedProject} canEdit={canCreate} />}
    {selectedProject && canCreate && <form onSubmit={renameProject}>
      <label htmlFor="rename-project">Rename selected project</label>
      <input id="rename-project" required maxLength={100} value={rename} onChange={event => setRename(event.target.value)} />
      <button className="primary" disabled={saving}>Save project name</button>
    </form>}
    {canCreate && <form onSubmit={create}>
      <label htmlFor="project-name">Project name</label>
      <input id="project-name" required maxLength={100} value={name} onChange={event => setName(event.target.value)} />
      <button className="primary" disabled={saving}>{saving ? 'Creating…' : 'Create project'}</button>
    </form>}
  </section>
}
