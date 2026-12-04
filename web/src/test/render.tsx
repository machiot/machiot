import { createMemoryHistory } from '@tanstack/react-router'
import { render, screen, within } from '@testing-library/react'
import type { UserEvent } from '@testing-library/user-event'
import { expect } from 'vitest'
import { App } from '@/app/App'
import { createApp } from '@/app/createApp'

/** renderApp mounts the whole app at path with a fresh cache. */
export function renderApp(path: string) {
  const app = createApp(createMemoryHistory({ initialEntries: [path] }))
  render(<App {...app} />)
  return app
}

/** answer checks the open confirm dialog says text, then confirms it (or cancels when ok is false). */
export async function answer(user: UserEvent, text: string, ok = true) {
  const dialog = await screen.findByRole('alertdialog')
  expect(dialog).toHaveTextContent(text)
  const buttons = within(dialog).getAllByRole('button')
  await user.click(ok ? buttons[buttons.length - 1] : within(dialog).getByRole('button', { name: 'Cancel' }))
}
