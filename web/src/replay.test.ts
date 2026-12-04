import { describe as d, expect, it } from 'vitest'
import { describe, replay, type Event } from './replay'

const failed: Event[] = [
  { stage: 'dev', action: 'bumped', detail: 'v1 -> v2' },
  { stage: 'dev', action: 'synced' },
  { stage: 'dev', action: 'healthy', detail: 'Healthy' },
  { stage: 'staging', action: 'bumped', detail: 'v1 -> v2' },
  { stage: 'staging', action: 'failed', detail: 'staging is Degraded' },
  { stage: 'staging', action: 'rolled_back', detail: 'tag v1' },
  { stage: 'dev', action: 'rolled_back', detail: 'tag v1' },
]

d('replay', () => {
  it('starts idle on the old tag', () => {
    expect(replay(failed, 0).map((l) => [l.tag, l.phase])).toEqual([['v1', 'idle'], ['v1', 'idle'], ['v1', 'idle']])
  })
  it('shows dev healthy on v2 and staging failing mid-run', () => {
    const l = replay(failed, 5)
    expect(l[0]).toMatchObject({ tag: 'v2', phase: 'healthy' })
    expect(l[1]).toMatchObject({ tag: 'v2', phase: 'failed' })
    expect(l[2]).toMatchObject({ tag: 'v1', phase: 'idle' })
  })
  it('ends with both changed stages back on v1 and prod untouched', () => {
    const l = replay(failed, failed.length)
    expect(l.map((x) => [x.tag, x.phase])).toEqual([['v1', 'rolled_back'], ['v1', 'rolled_back'], ['v1', 'idle']])
  })
  it('ignores events for stages it does not know', () => {
    expect(() => replay([{ stage: 'qa', action: 'bumped', detail: 'v1 -> v2' }], 1)).not.toThrow()
  })
})

d('describe', () => {
  it('uses plain words', () => {
    expect(describe({ stage: 'prod', action: 'waiting_approval' })).toBe('prod: waiting for a person')
    expect(describe({ stage: 'dev', action: 'bumped', detail: 'v1 -> v2' })).toBe('dev: tag changed in git (v1 -> v2)')
  })
})
