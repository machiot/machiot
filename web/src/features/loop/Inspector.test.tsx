import { fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, it, vi } from 'vitest'
import type { Graph } from '@/api/loop'
import { mockReactFlow } from '@/test/flow'
import { doorLamp } from '@/test/mockApi'
import { LoopEditor } from './LoopEditor'

mockReactFlow()
beforeEach(() => localStorage.clear())

function editor(canEdit = true) {
  const onChange = vi.fn<(g: Graph) => void>()
  render(<LoopEditor deviceId="d1" boardId="esp32-devkit" graph={doorLamp} canEdit={canEdit} onChange={onChange} />)
  return { onChange, node: (id: string) => onChange.mock.lastCall![0].nodes.find((n) => n.id === id) }
}
// fireEvent, not userEvent: React Flow selects on click, and a pointer sequence would start its drag handler.
const select = (id: string) => fireEvent.click(screen.getByTestId(`rf__node-${id}`))
const inspector = () => screen.getByRole('complementary', { name: 'Inspector' })

it('asks for a selection, then edits the label and params of the selected node', async () => {
  const user = userEvent.setup()
  const { node } = editor()
  expect(within(inspector()).getByText('Select a node to edit it.')).toBeInTheDocument()
  select('lamp')
  expect(within(inspector()).getByRole('heading')).toHaveTextContent('Digital output')
  await user.clear(screen.getByLabelText('Label'))
  await user.type(screen.getByLabelText('Label'), 'Porch')
  await user.clear(screen.getByLabelText('Fail safe'))
  await user.type(screen.getByLabelText('Fail safe'), '0')
  expect(node('lamp')).toEqual({ id: 'lamp', type: 'DOUT', params: { pin: 2, fail_safe: 0 }, label: 'Porch', x: 240, y: 80 })
  expect(screen.getByTestId('rf__node-lamp')).toHaveTextContent('Porch')
})

it('offers only the pins whose modes fit the node', async () => {
  const user = userEvent.setup()
  const { node } = editor()
  select('door')
  const pin = within(inspector()).getByRole('group', { name: 'Pin' })
  expect(within(pin).getByRole('button', { name: /^4 · / })).toHaveAttribute('aria-pressed', 'true')
  // GPIO36 is input-only with no pull-up, and the door asks for one.
  expect(within(pin).getByRole('img', { name: /^VP · .* · cannot be input_pullup$/ })).toBeInTheDocument()

  await user.selectOptions(screen.getByLabelText('Pull'), 'none')
  await user.click(within(pin).getByRole('button', { name: /^VP · / }))
  expect(node('door')!.params).toEqual({ pin: 36, pull: 'none' })
})

it('deletes the selected node with its wires', async () => {
  const { onChange } = editor()
  select('door')
  await userEvent.click(screen.getByRole('button', { name: 'Delete node' }))
  expect(onChange.mock.lastCall![0]).toEqual({ nodes: [doorLamp.nodes[1]], wires: [] })
  expect(screen.queryByTestId('rf__node-door')).not.toBeInTheDocument()
  expect(within(inspector()).getByText('Select a node to edit it.')).toBeInTheDocument()
})

it('shows a viewer the selected node read-only', () => {
  editor(false)
  select('door')
  expect(screen.getByLabelText('Label')).toBeDisabled()
  expect(screen.getByLabelText('Pull')).toBeDisabled()
  expect(within(inspector()).getByRole('group', { name: 'Pin' })).toHaveTextContent('GPIO 4 · input_pullup')
  expect(within(inspector()).queryByRole('button')).not.toBeInTheDocument()
})

it('edits an I2C address in hex', async () => {
  const user = userEvent.setup()
  const onChange = vi.fn<(g: Graph) => void>()
  const g: Graph = { nodes: [{ id: 'adc', type: 'I2C_RD', params: { addr: 72 }, label: 'ADC', x: 0, y: 0 }], wires: [] }
  render(<LoopEditor deviceId="d1" boardId="esp32-devkit" graph={g} canEdit onChange={onChange} />)
  select('adc')
  expect(screen.getByLabelText('Addr')).toHaveValue('48')
  expect(within(inspector()).getAllByText('0x')).toHaveLength(2) // Addr and Reg
  await user.clear(screen.getByLabelText('Addr'))
  await user.type(screen.getByLabelText('Addr'), '2f')
  expect(onChange.mock.lastCall![0].nodes[0].params).toEqual({ addr: 0x2f })
  await user.type(screen.getByLabelText('Addr'), 'g') // not a hex digit: ignored, not cleared
  expect(onChange.mock.lastCall![0].nodes[0].params).toEqual({ addr: 0x2f })
  await user.clear(screen.getByLabelText('Addr'))
  expect(onChange.mock.lastCall![0].nodes[0].params ?? {}).toEqual({}) // toGraph drops an unset param
})
