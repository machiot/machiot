import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render } from '@testing-library/react'
import { meKey, type Role } from '@/api/auth'
import { session } from '@/test/mockApi'

/** wrap renders a widget with a query client whose session is already loaded, signed in as role. */
export function wrap(ui: React.ReactElement, role: Role = 'owner') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  qc.setQueryData(meKey, { ...session, user: { ...session.user, role } })
  return render(ui, { wrapper: ({ children }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider> })
}
