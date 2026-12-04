import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { App } from './App'
import type { Scenario } from './replay'

const data: Scenario[] = [
  {
    name: 'degraded', title: 'Staging goes Degraded', about: 'about', tagsAfter: { dev: 'v1', staging: 'v1', prod: 'v1' },
    status: {
      state: 'rolled_back', stage: '', reason: 'staging is Degraded',
      events: [
        { stage: 'dev', action: 'bumped', detail: 'v1 -> v2' },
        { stage: 'dev', action: 'healthy', detail: 'Healthy' },
        { stage: 'dev', action: 'rolled_back', detail: 'tag v1' },
      ],
    },
  },
]

beforeEach(() => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, json: async () => data }))
})
afterEach(() => vi.unstubAllGlobals())

it('steps through a recorded run and shows the final result', async () => {
  render(<App />)
  expect(await screen.findByText('Staging goes Degraded', { selector: 'h2' })).toBeTruthy()
  expect(screen.getByTestId('lane-dev').textContent).toContain('v1')
  fireEvent.click(screen.getByText('Step'))
  expect(screen.getByTestId('lane-dev').textContent).toContain('v2')
  fireEvent.click(screen.getByText('Step'))
  expect(screen.getByTestId('lane-dev').textContent).toContain('healthy')
  fireEvent.click(screen.getByText('Step'))
  expect(screen.getByTestId('lane-dev').textContent).toContain('rolled back')
  expect(screen.getByText(/staging is Degraded/, { selector: '.result' })).toBeTruthy()
  expect((screen.getByText('Step') as HTMLButtonElement).disabled).toBe(true)
})

it('tells the user when the data file is missing', async () => {
  vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('nope')))
  render(<App />)
  expect(await screen.findByText(/Could not load data\/scenarios.json/)).toBeTruthy()
})
