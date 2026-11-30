import { createMemoryHistory } from '@tanstack/react-router'
import { render } from '@testing-library/react'
import { App } from '@/app/App'
import { createApp } from '@/app/createApp'

/** renderApp mounts the whole app at path with a fresh cache. */
export function renderApp(path: string) {
  const app = createApp(createMemoryHistory({ initialEntries: [path] }))
  render(<App {...app} />)
  return app
}
