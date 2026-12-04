import { useEffect, useMemo, useState } from 'react'
import { describe, replay, type Lane, type Scenario, type Status } from './replay'

const PHASE_TEXT: Record<Lane['phase'], string> = {
  idle: 'idle',
  deploying: 'tag changed',
  synced: 'syncing',
  waiting: 'rolling out',
  approval: 'needs approval',
  healthy: 'healthy',
  failed: 'failed',
  rolled_back: 'rolled back',
}

export function Lanes({ lanes }: { lanes: Lane[] }) {
  return (
    <div className="lanes">
      {lanes.map((l) => (
        <div key={l.stage} className={`lane ${l.phase}`} data-testid={`lane-${l.stage}`}>
          <div className="stage">{l.stage}</div>
          <div className="tag">{l.tag}</div>
          <div className="phase">{PHASE_TEXT[l.phase]}</div>
        </div>
      ))}
    </div>
  )
}

export function Timeline({ status, upto, onPick }: { status: Status; upto: number; onPick?: (n: number) => void }) {
  return (
    <ol className="log">
      {status.events.map((e, i) => (
        <li
          key={i}
          className={`${i < upto ? 'seen' : ''} ${e.action}`}
          onClick={onPick ? () => onPick(i + 1) : undefined}
        >
          {describe(e)}
        </li>
      ))}
    </ol>
  )
}

function Replay({ s }: { s: Scenario }) {
  const [n, setN] = useState(0)
  useEffect(() => setN(0), [s.name])
  const lanes = useMemo(() => replay(s.status.events, n), [s, n])
  const total = s.status.events.length
  return (
    <section>
      <h2>{s.title}</h2>
      <p className="about">{s.about}</p>
      <Lanes lanes={lanes} />
      <div className="controls">
        <button onClick={() => setN(Math.max(0, n - 1))} disabled={n === 0}>Back</button>
        <button onClick={() => setN(Math.min(total, n + 1))} disabled={n === total}>Step</button>
        <button onClick={() => setN(0)}>Reset</button>
        <span className="count">{n} of {total} events</span>
      </div>
      <Timeline status={s.status} upto={n} onPick={setN} />
      <p className={`result ${s.status.state}`}>
        Result: <b>{s.status.state.replace('_', ' ')}</b>
        {s.status.reason ? `. ${s.status.reason}.` : '.'} Final tags:{' '}
        {Object.entries(s.tagsAfter).map(([k, v]) => `${k} ${v}`).join(', ')}
      </p>
    </section>
  )
}

function Live({ api, id }: { api: string; id: string }) {
  const [st, setSt] = useState<Status | null>(null)
  const [err, setErr] = useState('')
  const [token, setToken] = useState('')
  const [by, setBy] = useState('')
  useEffect(() => {
    let stop = false
    const tick = async () => {
      try {
        const r = await fetch(`${api}/rollouts/${id}`)
        if (!r.ok) throw new Error(`${r.status} ${(await r.json()).error ?? ''}`)
        if (!stop) { setSt(await r.json()); setErr('') }
      } catch (e) { if (!stop) setErr(String(e)) }
    }
    tick()
    const h = setInterval(tick, 2000)
    return () => { stop = true; clearInterval(h) }
  }, [api, id])

  const decide = async (approve: boolean) => {
    const r = await fetch(`${api}/rollouts/${id}/approve`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({ approve, by }),
    })
    if (!r.ok) setErr(`${r.status} ${(await r.json()).error ?? ''}`)
  }

  if (err && !st) return <p className="err">Could not read {id}: {err}</p>
  if (!st) return <p>Loading {id}...</p>
  return (
    <section>
      <h2>{id}</h2>
      <Lanes lanes={replay(st.events, st.events.length)} />
      <Timeline status={st} upto={st.events.length} />
      <p className={`result ${st.state}`}>State: <b>{st.state.replace('_', ' ')}</b>{st.reason ? `. ${st.reason}.` : ''}</p>
      {st.state === 'waiting_approval' && (
        <div className="approve">
          <input placeholder="your name" value={by} onChange={(e) => setBy(e.target.value)} />
          <input placeholder="hub token" type="password" value={token} onChange={(e) => setToken(e.target.value)} />
          <button disabled={!by || !token} onClick={() => decide(true)}>Approve</button>
          <button disabled={!by || !token} onClick={() => decide(false)}>Reject</button>
        </div>
      )}
      {err && <p className="err">{err}</p>}
    </section>
  )
}

export function App() {
  const q = new URLSearchParams(window.location.search)
  const api = q.get('api'), id = q.get('id')
  const [all, setAll] = useState<Scenario[]>([])
  const [pick, setPick] = useState(0)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    fetch('data/scenarios.json').then((r) => r.json()).then(setAll).catch(() => setFailed(true))
  }, [])

  return (
    <main>
      <h1>deploy-hub</h1>
      <p className="lede">
        One release, three environments, one approval. These are real runs of the Go and Temporal workflow,
        recorded and played back here. Step through them.
      </p>
      {api && id ? (
        <Live api={api} id={id} />
      ) : failed ? (
        <p className="err">Could not load data/scenarios.json.</p>
      ) : all.length === 0 ? (
        <p>Loading...</p>
      ) : (
        <>
          <nav>
            {all.map((s, i) => (
              <button key={s.name} className={i === pick ? 'on' : ''} onClick={() => setPick(i)}>{s.title}</button>
            ))}
          </nav>
          <Replay s={all[pick]} />
        </>
      )}
      <footer>
        <a href="https://github.com/gerardrecinto/deploy-hub">Source and tests on GitHub</a>
      </footer>
    </main>
  )
}
