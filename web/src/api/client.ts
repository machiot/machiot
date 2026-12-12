import createClient from 'openapi-fetch'
import type { paths } from './schema'

let csrf = ''

export function setCsrf(token: string): void {
  csrf = token
}

export const api = createClient<paths>({
  baseUrl: location.origin,
  fetch: (req) => globalThis.fetch(req),
})

api.use({
  onRequest({ request }) {
    if (csrf && !['GET', 'HEAD', 'OPTIONS'].includes(request.method)) {
      request.headers.set('X-CSRF-Token', csrf)
    }
    return request
  },
})

export class ApiError extends Error {
  constructor(readonly status: number, readonly code: string, message: string, readonly details?: unknown) {
    super(message)
  }
}

export function unwrap<T>(res: { data?: T; error?: unknown; response: Response }): T {
  if (!res.response.ok) {
    const e = (res.error ?? {}) as { code?: string; message?: string; details?: unknown }
    throw new ApiError(res.response.status, e.code ?? 'http_error', e.message ?? res.response.statusText, e.details)
  }
  return res.data as T
}
