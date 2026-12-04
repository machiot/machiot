import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render as rtlRender, screen, within } from '@testing-library/react'
import type { ReactElement } from 'react'
import { expect, it } from 'vitest'
import { deployOf } from '@/test/mockApi'
import { DeployProgress } from './DeployProgress'

const render = (ui: ReactElement) => rtlRender(<QueryClientProvider client={new QueryClient()}>{ui}</QueryClientProvider>)

it('marks the current stage and shows the log', () => {
  render(<DeployProgress deploy={deployOf({ stage: 'building', log_tail: 'Compiling .pio/build/esp32/src/loop.cpp.o' })} />)
  const stages = screen.getByRole('list', { name: 'Stages' })
  expect(within(stages).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['Queued', 'Building', 'Signing', 'Flashing', 'Verifying', 'Done'])
  expect(within(stages).getByText('Building').closest('li')).toHaveAttribute('aria-current', 'step')
  expect(screen.getByLabelText('Build log')).toHaveTextContent('loop.cpp.o')
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
})

it('says a failed deploy left the previous image running', () => {
  render(<DeployProgress deploy={deployOf({ stage: 'failed', error: 'size gate: 101% of flash' })} />)
  expect(screen.getByRole('alert')).toHaveTextContent('size gate: 101% of flash. The device still runs its previous image.')
  expect(screen.queryByLabelText('Build log')).not.toBeInTheDocument()
})
