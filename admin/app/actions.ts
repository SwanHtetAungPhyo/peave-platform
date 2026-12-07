'use server'

import { refresh } from 'next/cache'
import { cookies } from 'next/headers'
import { redirect } from 'next/navigation'

import type { components } from '@/lib/api'
import { SESSION_COOKIE, gateway, gatewayWith, result } from '@/lib/gateway'

// The gateway checks the session and validates the input of every action.

type Schemas = components['schemas']

export type ActionResult = { error?: string }
export type LoginState = ActionResult & { id?: string }

/** Reports a failure to the form, or reloads the page's data. */
function finish(res: { error?: string }): ActionResult {
  if (res.error !== undefined) return { error: res.error }
  refresh()
  return {}
}

export async function login(_previous: LoginState, form: FormData): Promise<LoginState> {
  const id = String(form.get('id') ?? '').trim()
  const password = String(form.get('password') ?? '')
  if (!id || !password) return { id, error: 'Enter your ID and password.' }
  const res = await result(gatewayWith().POST('/admin/login', { body: { id, password } }))
  // The gateway answers 400 to input that is too long to be right.
  if (res.status === 401 || res.status === 400) return { id, error: 'Wrong ID or password.' }
  if (res.error !== undefined) return { id, error: res.error }
  ;(await cookies()).set(SESSION_COOKIE, res.data.token, {
    httpOnly: true,
    sameSite: 'strict',
    secure: process.env.NODE_ENV === 'production',
    path: '/',
    expires: new Date(res.data.expires_at),
  })
  redirect('/teams')
}

export async function logout() {
  const jar = await cookies()
  const token = jar.get(SESSION_COOKIE)?.value
  if (token) {
    const res = await result(gatewayWith(token).POST('/admin/logout'))
    if (res.error !== undefined && res.status !== 401) console.error('the session could not be ended:', res.error)
  }
  jar.delete(SESSION_COOKIE)
  redirect('/login')
}

// Teams

export async function createTeam(id: string, body: Schemas['TeamSettings']): Promise<ActionResult> {
  // PUT would replace an existing team's settings.
  const params = { path: { team_id: id } }
  const existing = await gateway((api) => api.GET('/admin/teams/{team_id}', { params }))
  if (existing.data) return { error: `A team with the ID “${id}” already exists.` }
  if (existing.status !== 404) return { error: existing.error }
  return updateTeam(id, body)
}

export async function updateTeam(id: string, body: Schemas['TeamSettings']): Promise<ActionResult> {
  return finish(await gateway((api) => api.PUT('/admin/teams/{team_id}', { params: { path: { team_id: id } }, body })))
}

export async function deleteTeam(id: string): Promise<ActionResult> {
  const res = await gateway((api) => api.DELETE('/admin/teams/{team_id}', { params: { path: { team_id: id } } }))
  if (res.error !== undefined) return { error: res.error }
  redirect('/teams')
}

export async function saveMember(teamId: string, userId: string, body: Schemas['MemberSettings']): Promise<ActionResult> {
  return finish(
    await gateway((api) =>
      api.PUT('/admin/teams/{team_id}/members/{user_id}', { params: { path: { team_id: teamId, user_id: userId } }, body }),
    ),
  )
}

export async function removeMember(teamId: string, userId: string): Promise<ActionResult> {
  return finish(
    await gateway((api) =>
      api.DELETE('/admin/teams/{team_id}/members/{user_id}', { params: { path: { team_id: teamId, user_id: userId } } }),
    ),
  )
}

// Users

export async function createUser(body: Schemas['CreateUserRequest']): Promise<ActionResult> {
  return finish(await gateway((api) => api.POST('/admin/users', { body })))
}

export async function updateUser(id: string, body: Schemas['UserSettings']): Promise<ActionResult> {
  return finish(await gateway((api) => api.PUT('/admin/users/{user_id}', { params: { path: { user_id: id } }, body })))
}

export async function deleteUser(id: string): Promise<ActionResult> {
  return finish(await gateway((api) => api.DELETE('/admin/users/{user_id}', { params: { path: { user_id: id } } })))
}

// Keys

export async function createKey(body: Schemas['CreateKeyRequest']): Promise<ActionResult & { secret?: string }> {
  const res = await gateway((api) => api.POST('/admin/keys', { body }))
  if (res.error !== undefined) return { error: res.error }
  refresh()
  return { secret: res.data.secret }
}

export async function updateKey(id: string, body: Schemas['UpdateKeyRequest']): Promise<ActionResult> {
  return finish(await gateway((api) => api.PUT('/admin/keys/{key_id}', { params: { path: { key_id: id } }, body })))
}

export async function revokeKey(id: string): Promise<ActionResult> {
  return finish(await gateway((api) => api.DELETE('/admin/keys/{key_id}', { params: { path: { key_id: id } } })))
}
