import 'server-only'

import { cookies } from 'next/headers'
import { redirect } from 'next/navigation'
import createClient from 'openapi-fetch'

import type { components, paths } from './api'

export type Team = components['schemas']['Team']
export type User = components['schemas']['GatewayUser']
export type Member = components['schemas']['Member']
export type Key = components['schemas']['GatewayKey']

export const SESSION_COOKIE = 'gateway_admin_session'

export type Result<T> = { data: T; error?: undefined } | { data?: undefined; error: string }

/** A client for the gateway. Only the server uses it, so the session never reaches the browser's JavaScript. */
export function gatewayWith(token?: string) {
  return createClient<paths>({
    baseUrl: process.env.GATEWAY_URL ?? 'http://localhost:8080',
    headers: token ? { Authorization: `Bearer ${token}` } : {},
    // The body is sent as text because Node's fetch fails on a 401 answer to a streamed one.
    fetch: async (request) =>
      fetch(request.url, {
        method: request.method,
        headers: request.headers,
        body: request.body ? await request.text() : undefined,
        cache: 'no-store',
        signal: AbortSignal.timeout(10_000),
      }),
  })
}

export type Gateway = ReturnType<typeof gatewayWith>

type Response_ = { data?: unknown; error?: components['schemas']['Error']; response: Response }

/** Turns a gateway answer, or a failure to reach it, into data or a message to show. */
export async function result<R extends Response_>(
  request: Promise<R>,
): Promise<Result<NonNullable<R['data']>> & { status?: number }> {
  let res: R
  try {
    res = await request
  } catch (err) {
    console.error('gateway request failed:', err)
    return { error: 'Cannot reach the gateway. Check that it is running and that GATEWAY_URL is right.' }
  }
  const { status } = res.response
  if (res.response.ok) return { data: res.data as NonNullable<R['data']>, status }
  if (status === 429) return { error: 'Too many requests. Wait a few seconds, then try again.', status }
  const trace = res.error?.error?.trace_id
  const message = res.error?.error?.message ?? `The gateway answered with status ${status}.`
  return { error: trace && status >= 500 ? `${message} (${trace})` : message, status }
}

/** Calls the gateway as the signed-in admin, or goes to the login page. */
export async function gateway<R extends Response_>(call: (api: Gateway) => Promise<R>) {
  const token = (await cookies()).get(SESSION_COOKIE)?.value
  if (!token) redirect('/login')
  const res = await result(call(gatewayWith(token)))
  if (res.status === 401) redirect('/login?expired=1')
  return res
}

type Page<T> = { data: T[]; next_cursor?: string }

/**
 * Reads every page, for the choices in a form. It stops at 1,000 items, because
 * an admin can make only 60 requests a minute; switch to a search field
 * before then.
 */
async function all<T>(fetchPage: (cursor?: string) => Promise<Result<Page<T>>>): Promise<Result<T[]>> {
  const items: T[] = []
  let cursor: string | undefined
  for (let i = 0; i < 10; i++) {
    const page = await fetchPage(cursor)
    if (page.error !== undefined) return { error: page.error }
    items.push(...page.data.data)
    cursor = page.data.next_cursor
    if (!cursor) break
  }
  return { data: items }
}

export const allTeams = () =>
  all<Team>((cursor) => gateway((api) => api.GET('/admin/teams', { params: { query: { limit: 100, cursor } } })))

export const allUsers = () =>
  all<User>((cursor) => gateway((api) => api.GET('/admin/users', { params: { query: { limit: 100, cursor } } })))
