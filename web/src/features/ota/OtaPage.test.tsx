import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { Firmware } from '@/api/ota'
import { firmware, json, mockApi, rollout, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

const bin = (n: number) => new File([new Uint8Array(n)], 'fw.bin')
const sig = () => new File(['MEUCIQ==\n'], 'fw.bin.sig')

function server(upload: (r: Request) => Response) {
  let images: Firmware[] = [firmware]
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/firmware': () => json(200, { firmware: images }),
    'GET /api/v1/rollouts': () => json(200, { rollouts: [rollout] }),
    'POST /api/v1/firmware': (r) => {
      const res = upload(r)
      if (res.status === 201) images = [{ ...firmware, id: 'fw2', version: '1.2.0' }, ...images]
      return res
    },
  })
  return calls
}

async function fill(image: File) {
  const user = userEvent.setup()
  await user.selectOptions(screen.getByLabelText('Board'), 'esp32-devkit')
  await user.clear(screen.getByLabelText('Version'))
  await user.type(screen.getByLabelText('Version'), '1.2.0')
  await user.upload(screen.getByLabelText('Image'), image)
  await user.upload(screen.getByLabelText('Signature (.sig)'), sig())
  await user.click(screen.getByRole('button', { name: 'Upload' }))
}

it('lists images and rollouts, and an admin uploads a signed image', async () => {
  const calls = server(() => json(201, { ...firmware, id: 'fw2', version: '1.2.0' }))
  renderApp('/ota')

  const images = await screen.findByRole('region', { name: 'Firmware images' })
  expect(within(images).getByRole('link', { name: '1.1.0' })).toHaveAttribute('href', '/ota/firmware/fw1')
  const rollouts = screen.getByRole('region', { name: 'Rollouts' })
  expect(within(rollouts).getByRole('link', { name: '1.1.0' })).toHaveAttribute('href', '/ota/rollouts/r1')
  expect(within(rollouts).getByText('0 of 2 finished')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'OTA' })).toBeInTheDocument()

  await fill(bin(10))
  expect(await within(images).findByRole('link', { name: '1.2.0' })).toBeInTheDocument()
  const post = calls.find((r) => r.method === 'POST')!
  const url = new URL(post.url)
  expect(url.searchParams.get('board')).toBe('esp32-devkit')
  expect(url.searchParams.get('version')).toBe('1.2.0')
  expect(post.headers.get('X-Signature')).toBe('MEUCIQ==')
  expect(post.headers.get('Content-Type')).toBe('application/octet-stream')
  expect((await post.arrayBuffer()).byteLength).toBe(10)
})

it('refuses an oversized image before sending and explains a bad signature', async () => {
  const calls = server(() => json(422, { code: 'bad_signature', message: 'signature does not verify' }))
  renderApp('/ota')
  await screen.findByRole('region', { name: 'Firmware images' })

  await fill(bin((4 << 20) + 1))
  expect(await screen.findByRole('alert')).toHaveTextContent('The image is larger than 4 MiB.')
  expect(calls.some((r) => r.method === 'POST')).toBe(false)

  await fill(bin(10))
  expect(await screen.findByText(/The signature does not match this image/)).toBeInTheDocument()
})

it('shows no upload form below admin', async () => {
  mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role: 'operator' } }),
    'GET /api/v1/firmware': () => json(200, { firmware: [firmware] }),
    'GET /api/v1/rollouts': () => json(200, { rollouts: [] }),
  })
  renderApp('/ota')
  await screen.findByRole('region', { name: 'Firmware images' })
  expect(screen.queryByRole('button', { name: 'Upload' })).not.toBeInTheDocument()
  expect(screen.getByText('No rollouts yet.')).toBeInTheDocument()
})
