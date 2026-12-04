export type Event = { stage: string; action: string; detail?: string }
export type Status = { state: string; stage: string; reason?: string; events: Event[] }
export type Scenario = { name: string; title: string; about: string; tagsAfter: Record<string, string>; status: Status }

export type Phase = 'idle' | 'deploying' | 'synced' | 'waiting' | 'approval' | 'healthy' | 'failed' | 'rolled_back'
export type Lane = { stage: string; tag: string; phase: Phase }

export const STAGES = ['dev', 'staging', 'prod']

// replay folds the first `upto` events into what each stage looks like at that moment.
export function replay(events: Event[], upto: number, before = 'v1'): Lane[] {
  const lanes: Record<string, Lane> = {}
  for (const s of STAGES) lanes[s] = { stage: s, tag: before, phase: 'idle' }
  for (const e of events.slice(0, upto)) {
    const l = lanes[e.stage]
    if (!l) continue
    switch (e.action) {
      case 'bumped': l.tag = (e.detail ?? '').split('->').pop()!.trim(); l.phase = 'deploying'; break
      case 'synced': l.phase = 'synced'; break
      case 'waiting': l.phase = 'waiting'; break
      case 'waiting_approval': l.phase = 'approval'; break
      case 'approved': l.phase = 'idle'; break
      case 'healthy': l.phase = 'healthy'; break
      case 'failed': l.phase = 'failed'; break
      case 'rolled_back': l.tag = (e.detail ?? '').replace('tag ', ''); l.phase = 'rolled_back'; break
    }
  }
  return STAGES.map((s) => lanes[s])
}

const WORDS: Record<string, string> = {
  bumped: 'tag changed in git',
  synced: 'Argo CD sync started',
  waiting: 'still rolling out',
  healthy: 'healthy',
  waiting_approval: 'waiting for a person',
  approved: 'approved',
  failed: 'failed',
  rolled_back: 'rolled back',
  rollback_error: 'rollback error',
}

export function describe(e: Event): string {
  const base = WORDS[e.action] ?? e.action
  if (e.action === 'bumped') return `${e.stage}: ${base} (${e.detail})`
  return e.detail ? `${e.stage}: ${base} (${e.detail})` : `${e.stage}: ${base}`
}
