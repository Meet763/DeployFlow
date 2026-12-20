export class ApiError extends Error {
  constructor(readonly status: number, readonly code: string, message: string) {
    super(message)
  }
}

export async function currentUser(): Promise<{ id: number; email: string } | null> {
  const response = await fetch('/api/v1/me', { credentials: 'include' })
  if (response.status === 401) return null
  const body = await response.json()
  if (!response.ok || body.status_code !== response.status ||
      typeof body.result?.email !== 'string' || typeof body.result?.id !== 'number') {
    throw new Error('Unable to load your session.')
  }
  return body.result
}

export async function logout(): Promise<void> {
  const response = await fetch('/api/v1/auth/logout', { method: 'POST', credentials: 'include' })
  if (!response.ok) throw new Error('Unable to sign out. Please try again.')
}

export async function signup(email: string, password: string): Promise<{ accepted: true }> {
  const response = await fetch('/api/v1/auth/signup', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email, password }),
  })
  const body = await response.json()
  if (!body || body.status_code !== response.status || typeof body.message !== 'string' ||
      typeof body.request_id !== 'string') {
    throw new Error('Unexpected API response.')
  }
  if (!response.ok) {
    throw new ApiError(response.status, body.error?.code ?? 'unknown_error', body.message)
  }
  if (response.status !== 202 || body.result?.accepted !== true) {
    throw new Error('Unexpected signup response.')
  }
  return { accepted: true }
}

export async function login(email: string, password: string): Promise<{ authenticated: true }> {
  const response = await fetch('/api/v1/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'include',
    body: JSON.stringify({ email, password }),
  })
  const body = await response.json()
  if (!body || body.status_code !== response.status || typeof body.message !== 'string') {
    throw new Error('Unexpected API response.')
  }
  if (!response.ok) {
    throw new ApiError(response.status, body.error?.code ?? 'unknown_error', body.message)
  }
  if (body.result?.authenticated !== true) {
    throw new Error('Unexpected login response.')
  }
  return { authenticated: true }
}
