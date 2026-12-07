const date = new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeZone: 'UTC' })
const dateTime = new Intl.DateTimeFormat('en-GB', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC' })

// UTC, so the server and the browser render the same text.
export const formatDate = (iso: string) => date.format(new Date(iso))
export const formatDateTime = (iso: string) => `${dateTime.format(new Date(iso))} UTC`

export type KeyStatus = 'active' | 'expired' | 'revoked'

export function keyStatus(key: { revoked_at?: string; expires_at?: string }, now = new Date()): KeyStatus {
  if (key.revoked_at) return 'revoked'
  if (key.expires_at && new Date(key.expires_at) <= now) return 'expired'
  return 'active'
}

/** An ISO time as the value of a datetime-local input, which uses the browser's time zone. */
export function toLocalInput(iso?: string) {
  if (!iso) return ''
  const d = new Date(iso)
  return new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
}

export const fromLocalInput = (value: string) => (value ? new Date(value).toISOString() : undefined)

/** Model names, one per line or separated by commas, without blanks and repeats. */
export const parseModels = (text: string) => [
  ...new Set(
    text
      .split(/[\n,]/)
      .map((m) => m.trim())
      .filter(Boolean),
  ),
]
