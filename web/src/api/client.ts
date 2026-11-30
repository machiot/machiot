import createClient from 'openapi-fetch'
import type { paths } from './schema'

let csrf = ''

/** setCsrf stores the session's CSRF token, from login or /auth/me. */
export function setCsrf(token: string): void {
  csrf = token
}

/** api is the one typed client; paths are the full /api/v1/... paths. */
export const api = createClient<paths>({
  baseUrl: location.origin,
  // Late-bound, so tests can stub fetch after this module loads.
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

/** ApiError is a non-2xx reply; code is the server's snake_case code, details its optional extra data. */
export class ApiError extends Error {
  constructor(readonly status: number, readonly code: string, message: string, readonly details?: unknown) {
    super(message)
  }
}

/** unwrap returns the reply's data or throws ApiError. */
export function unwrap<T>(res: { data?: T; error?: unknown; response: Response }): T {
  if (!res.response.ok) {
    const e = (res.error ?? {}) as { code?: string; message?: string; details?: unknown }
    throw new ApiError(res.response.status, e.code ?? 'http_error', e.message ?? res.response.statusText, e.details)
  }
  return res.data as T
}
