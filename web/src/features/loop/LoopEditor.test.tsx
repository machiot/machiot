import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import type { Graph } from '@/api/loop'
import { mockReactFlow } from '@/test/flow'
import { doorLamp } from '@/test/mockApi'
import { LoopEditor } from './LoopEditor'

mockReactFlow()

it('draws each node with its label, type, pin and typed ports', () => {
  render(<LoopEditor deviceId="d1" boardId="esp32-devkit" graph={doorLamp} canEdit />)
  const door = screen.getByTestId('rf__node-door')
  expect(door).toHaveTextContent('Door')
  expect(door).toHaveTextContent('Digital input · GPIO 4')
  expect(door.querySelector('[data-handleid="out"]')).toHaveAttribute('title', 'out: boolean')
  const lamp = screen.getByTestId('rf__node-lamp')
  expect(lamp.querySelector('[data-handleid="in0"]')).toHaveAttribute('title', 'in: boolean')
})

it('groups the palette and adds a node from it', async () => {
  const onChange = vi.fn<(g: Graph) => void>()
  render(<LoopEditor deviceId="d1" boardId="esp32-devkit" graph={doorLamp} canEdit onChange={onChange} />)
  expect(onChange.mock.lastCall![0]).toEqual(doorLamp)
  const logic = screen.getByRole('region', { name: 'Logic' })
  expect(within(logic).getAllByRole('button').map((b) => b.firstChild!.textContent)).toEqual(['All of', 'Any of', 'Exclusive or', 'Invert'])

  await userEvent.click(within(logic).getByRole('button', { name: 'All of' }))
  expect(screen.getByTestId('rf__node-and1')).toHaveTextContent('All of')
  const g = onChange.mock.lastCall![0]
  expect(g.nodes.map((n) => [n.id, n.type])).toEqual([['door', 'DIN'], ['lamp', 'DOUT'], ['and1', 'AND']])
  expect(g.wires).toEqual(doorLamp.wires)
})

it('adds nothing while a save or deploy is running', async () => {
  render(<LoopEditor deviceId="d1" boardId="esp32-devkit" graph={doorLamp} canEdit busy />)
  await userEvent.click(within(screen.getByRole('region', { name: 'Logic' })).getByRole('button', { name: 'All of' }))
  expect(screen.queryByTestId('rf__node-and1')).not.toBeInTheDocument()
})

it('shows a viewer the graph without the palette', () => {
  render(<LoopEditor deviceId="d1" boardId="esp32-devkit" graph={doorLamp} canEdit={false} />)
  expect(screen.getByTestId('rf__node-door')).toBeInTheDocument()
  expect(screen.queryByRole('navigation', { name: 'Palette' })).not.toBeInTheDocument()
})
