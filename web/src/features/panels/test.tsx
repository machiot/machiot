import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render } from '@testing-library/react'
import { meKey, type Role } from '@/api/auth'
import { device, json, mockApi, pin, session } from '@/test/mockApi'

export const panel = {
  id: 'p1', name: 'Greenhouse', icon: 'sprout', position: 0, version: 3, updated_by: 'user:u1',
  updated_at: '2026-12-05T10:00:00Z', public: false, public_controls: false,
  doc: { widgets: [{ id: 'w1', type: 'value', title: 'Level', layout: { x: 0, y: 0, w: 3, h: 2 }, targets: [{ device: 'd1', pin: 34 }] }] },
}

/** handlers is the panel page's mock API; tests spread it and override single routes. */
export const handlers = (role = 'operator', p: unknown = panel) => ({
  'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role } }),
  'GET /api/v1/panels': () => json(200, { panels: [{ id: 'p1', name: 'Greenhouse', icon: 'sprout', position: 0, public: false, public_controls: false }] }),
  'GET /api/v1/panels/p1': () => (p ? json(200, p) : json(404, { code: 'not_found', message: 'no such panel' })),
  'GET /api/v1/devices': () => json(200, { devices: [{ ...device, id: 'd1', name: 'Tank', online: true }] }),
  'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(34, { reported_mode: 'input', reported_value: 7 })] }),
  'POST /api/v1/panels': () => json(201, { ...panel, id: 'p2', name: 'Pumps', doc: { widgets: [] }, version: 1 }),
})

export const server = (role = 'operator', p: unknown = panel) => mockApi(handlers(role, p))

/** wrap renders a widget with a query client whose session is already loaded, signed in as role. */
export function wrap(ui: React.ReactElement, role: Role = 'owner') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(meKey, { ...session, user: { ...session.user, role } })
  return render(ui, { wrapper: ({ children }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider> })
}
