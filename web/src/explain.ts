// Everything the UI says about what an algorithm is doing, derived from the
// real data the server returned for the chosen A and B. Pure functions, no
// React, so the same numbers can drive both the map animation and the text.

import { elapsedSec } from './playback'
import type { Animation } from './playback'
import type { Algorithm, CHTrace, LatLon, RouteResponse, TracePoint } from './api'

// ---- formatting ----

export function haversineMeters(a: LatLon, b: LatLon): number {
  const rad = Math.PI / 180
  const dLat = (b[0] - a[0]) * rad
  const dLon = (b[1] - a[1]) * rad
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(a[0] * rad) * Math.cos(b[0] * rad) * Math.sin(dLon / 2) ** 2
  return 2 * 6371008.8 * Math.asin(Math.min(1, Math.sqrt(h)))
}

export function fmtDist(m: number): string {
  if (m >= 10000) return `${(m / 1000).toFixed(0)} km`
  if (m >= 1000) return `${(m / 1000).toFixed(1)} km`
  return `${Math.round(m)} m`
}

export function fmtDuration(s: number): string {
  if (s < 60) return `${s.toFixed(0)} s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m} min ${Math.round(s - m * 60)} s`
  return `${Math.floor(m / 60)} h ${m % 60} min`
}

export function fmtMicros(us: number): string {
  return us >= 1000 ? `${(us / 1000).toFixed(1)} ms` : `${us} µs`
}

const n = (x: number) => x.toLocaleString()

/** "top 0.3%" for a rank of 0.997. */
export function topPercent(rank: number): string {
  const p = Math.max(0, (1 - rank) * 100)
  const digits = p < 1 ? 2 : p < 10 ? 1 : 0
  return `top ${p.toFixed(digits)}%`
}

export function importanceWord(rank: number): string {
  if (rank >= 0.99) return 'a major junction'
  if (rank >= 0.9) return 'a main-road junction'
  if (rank >= 0.5) return 'a local junction'
  return 'a minor street corner'
}

// ---- static descriptions ----

export interface MethodInfo {
  name: string
  idea: string
  how: string[]
  cost: string
}

export const METHOD_INFO: Record<Algorithm, MethodInfo> = {
  dijkstra: {
    name: 'Dijkstra',
    idea: 'Explores the map outward from A like a ripple on water, always finishing the closest unfinished junction first.',
    how: [
      'It keeps a queue of junctions ordered by travel time from A, and repeatedly takes the cheapest one.',
      'When it takes B, the route is guaranteed to be the fastest.',
      'It has no sense of where B is, so it also explores the streets behind A and to the sides.',
    ],
    cost: 'No preprocessing. Every junction closer to A than B is must be visited.',
  },
  bidir: {
    name: 'Bidirectional Dijkstra',
    idea: 'Runs two Dijkstra searches at once, one forward from A and one backward from B, until they meet in the middle.',
    how: [
      'Each ripple only has to reach about half the distance, and two small circles cover far less area than one big one.',
      'It does not stop at the first touch: it continues until no shorter route through any meeting point can exist.',
      'The backward search follows roads in reverse, so one-way streets are respected.',
    ],
    cost: 'No preprocessing. Still explores a wide area around A and B.',
  },
  astar: {
    name: 'A*',
    idea: 'Dijkstra with a compass: it prefers junctions that are both cheap to reach and look close to B.',
    how: [
      'Each junction is scored as (travel time so far) + (an optimistic estimate of the time left).',
      'The estimate is the straight-line distance to B divided by the fastest speed on the map, so it never overestimates and the route stays exact.',
      'Junctions toward B score better, so the search leans toward B instead of spreading evenly.',
    ],
    cost: 'No preprocessing. The estimate is cheap to compute but is only a lower bound, so it still explores a sizeable area.',
  },
  ch: {
    name: 'Contraction Hierarchies',
    idea: 'Does the hard work in advance: junctions are ranked by importance and shortcut roads skip over the unimportant ones.',
    how: [
      'Preprocessing removes junctions from least to most important. Where a removal would break a shortest path, it adds a shortcut that stands for the skipped stretch.',
      'A query runs two searches, from A and from B, that may only move to more important junctions. They climb onto the main roads from both ends and meet at the top.',
      'The shortcuts on the route are then unpacked, level by level, back into real road segments.',
    ],
    cost: 'Heavy one-time preprocessing and extra memory for the shortcuts. Queries then touch only tens to hundreds of junctions.',
  },
}

// ---- narration model ----

export type Tone = 'fw' | 'bw' | 'info' | 'meet' | 'stage' | 'done'

export interface LogEntry {
  /** Position at which the line appears: a fraction (0..1) for frontier
   * replays, or story seconds for the CH story. */
  at: number
  text: string
  tone: Tone
}

export type PhaseId = 'climb' | 'meet' | 'hier' | 'unpack'

export interface Phase {
  id: PhaseId
  label: string
  start: number
  end: number
}

export interface Narration {
  unit: 'fraction' | 'seconds'
  /** Position at which playback is finished (1 for fractions). */
  total: number
  entries: LogEntry[]
  phases: Phase[]
}

// ---- Contraction Hierarchies story timeline ----

const CLIMB_TAIL = 0.7
const MEET_SEC = 1.3
const HOLD_SEC = 1.6
const UNPACK_SEC = 1.1
const END_TAIL = 1.0

export interface ChTimeline {
  /** Number of climb steps (the longer of the two search lists). */
  steps: number
  stepSec: number
  climbEnd: number
  meetEnd: number
  hierEnd: number
  total: number
  /** Number of stages (>= 1); the last stage is the real route. */
  stages: number
}

export function chTimeline(ch: CHTrace): ChTimeline {
  const steps = Math.max(ch.forward.length, ch.backward.length, 1)
  // About 10 seconds of climbing however many steps there are, but never so
  // fast that individual steps are unreadable.
  const stepSec = Math.min(0.5, Math.max(0.08, 10 / steps))
  const climbEnd = (steps - 1) * stepSec + CLIMB_TAIL
  const meetEnd = climbEnd + MEET_SEC
  const stages = Math.max(1, ch.stages.length)
  const hierEnd = meetEnd + (stages > 1 ? HOLD_SEC : 0)
  const unpackEnd = hierEnd + Math.max(0, stages - 2) * UNPACK_SEC
  return { steps, stepSec, climbEnd, meetEnd, hierEnd, total: unpackEnd + END_TAIL, stages }
}

/** When stage j (j >= 1) becomes visible. */
const stageStart = (tl: ChTimeline, j: number) => tl.hierEnd + (j - 1) * UNPACK_SEC

export interface ChFrame {
  /** Number of forward / backward nodes revealed. */
  fw: number
  bw: number
  /** -1 before the meeting, 0..1 while it pulses, 1 afterwards. */
  meet: number
  /** Stage to show, or -1 for none. */
  stage: number
  done: boolean
}

export function chFrame(tl: ChTimeline, ch: CHTrace, t: number): ChFrame {
  const revealed = (len: number) => (t < 0 ? 0 : Math.min(len, Math.floor(t / tl.stepSec) + 1))
  const meet = t < tl.climbEnd ? -1 : t >= tl.meetEnd ? 1 : (t - tl.climbEnd) / MEET_SEC
  let stage = -1
  if (t >= tl.meetEnd) {
    stage = tl.stages === 1 || t < tl.hierEnd ? 0 : Math.min(tl.stages - 1, 1 + Math.floor((t - tl.hierEnd) / UNPACK_SEC))
  }
  return { fw: revealed(ch.forward.length), bw: revealed(ch.backward.length), meet, stage, done: t >= tl.total }
}

/** Short label for the current part of the story, shown above the map. */
export function chPhaseLabel(tl: ChTimeline, f: ChFrame): string {
  if (f.done) return 'Done'
  if (f.stage < 0 && f.meet < 0) return `Climbing · step ${Math.min(Math.max(f.fw, f.bw), tl.steps)} / ${tl.steps}`
  if (f.stage < 0) return 'Searches meet'
  if (f.stage === 0 && tl.stages > 1) return 'Route in the hierarchy'
  if (f.stage === tl.stages - 1) return 'Unpacked into real roads'
  return `Unpacking · round ${f.stage} / ${tl.stages - 1}`
}

// ---- narration builders ----

function chNarration(r: RouteResponse, a: LatLon, b: LatLon): Narration | null {
  const ch = r.debug?.ch
  if (!ch) return null
  const tl = chTimeline(ch)
  const entries: LogEntry[] = []
  const pt = (p: { lat: number; lon: number }): LatLon => [p.lat, p.lon]

  const step = (p: TracePoint, forward: boolean): LogEntry => {
    const origin = forward ? 'A' : 'B'
    const from = forward ? a : b
    const dir = forward ? 'Forward' : 'Backward'
    const tone: Tone = forward ? 'fw' : 'bw'
    if (p.parent < 0) {
      return {
        at: 0,
        tone,
        text: `${dir} search starts at ${origin}, ${importanceWord(p.rank)} (${topPercent(p.rank)}). It may only move to more important junctions.`,
      }
    }
    const via = p.shortcut
      ? `via a shortcut that skips ${fmtDist(p.span_meters)} of road`
      : `along a single road segment (${fmtDist(p.span_meters)})`
    const choices =
      p.up_edges === 0
        ? 'Nothing more important is reachable from here.'
        : `${p.up_edges} way${p.up_edges === 1 ? '' : 's'} up from here${p.up_shortcuts ? `, ${p.up_shortcuts} of them shortcuts` : ''}.`
    return {
      at: 0,
      tone,
      text: `${dir}: climbs ${via} to ${importanceWord(p.rank)} (${topPercent(p.rank)}), ${fmtDist(haversineMeters(pt(p), from))} from ${origin}. ${choices}`,
    }
  }
  for (let k = 0; k < tl.steps; k++) {
    const t = k * tl.stepSec
    const f = ch.forward[k]
    const g = ch.backward[k]
    if (f) entries.push({ ...step(f, true), at: t })
    if (g) entries.push({ ...step(g, false), at: t })
  }

  const meetAt = pt(ch.meet)
  entries.push({
    at: tl.climbEnd,
    tone: 'meet',
    text: `The two searches meet at a ${topPercent(ch.meet.rank)} junction, ${fmtDist(haversineMeters(meetAt, a))} from A and ${fmtDist(haversineMeters(meetAt, b))} from B. It is the cheapest meeting point either search found, so both stop. Travel time: ${fmtDuration(r.duration_seconds)}.`,
  })

  const sizes = ch.stages.map((s) => s.length)
  if (tl.stages === 1) {
    entries.push({
      at: tl.meetEnd,
      tone: 'done',
      text: `This route needed no shortcuts: it is ${n(sizes[0] ?? 0)} ordinary road junctions.`,
    })
  } else {
    entries.push({
      at: tl.meetEnd,
      tone: 'stage',
      text: `In the hierarchy the whole route is just ${n(sizes[0] ?? 0)} junctions joined by shortcuts. The straight lines are shortcuts, not real roads yet.`,
    })
    for (let j = 1; j < tl.stages; j++) {
      const last = j === tl.stages - 1
      entries.push({
        at: stageStart(tl, j),
        tone: last ? 'done' : 'stage',
        text: last
          ? `Fully unpacked: ${n(sizes[j])} junctions on real roads, ${(r.distance_meters / 1000).toFixed(1)} km, ${fmtDuration(r.duration_seconds)}. This is the exact shortest route.`
          : `Unpacking round ${j}: each shortcut is replaced by the two roads it skips (${n(sizes[j - 1])} → ${n(sizes[j])} junctions).`,
      })
    }
  }

  const phases: Phase[] = [
    { id: 'climb', label: 'Climb', start: 0, end: tl.climbEnd },
    { id: 'meet', label: 'Meet', start: tl.climbEnd, end: tl.meetEnd },
  ]
  if (tl.stages > 1) {
    phases.push({ id: 'hier', label: 'Hierarchy route', start: tl.meetEnd, end: tl.hierEnd })
    phases.push({ id: 'unpack', label: 'Unpack', start: tl.hierEnd, end: tl.total })
  }
  return { unit: 'seconds', total: tl.total, entries, phases }
}

/** Running statistics over one search's settled points, so each milestone is O(1). */
function prefixStats(points: LatLon[], origin: LatLon, target: LatLon) {
  const dOriginTarget = haversineMeters(origin, target)
  const maxFromOrigin: number[] = []
  const minToTarget: number[] = []
  const behind: number[] = []
  let mx = 0
  let mn = Infinity
  let bh = 0
  for (const p of points) {
    mx = Math.max(mx, haversineMeters(p, origin))
    const dt = haversineMeters(p, target)
    mn = Math.min(mn, dt)
    if (dt > dOriginTarget) bh++
    maxFromOrigin.push(mx)
    minToTarget.push(mn)
    behind.push(bh)
  }
  return { maxFromOrigin, minToTarget, behind }
}

function frontierNarration(r: RouteResponse): Narration | null {
  const d = r.debug
  if (!d || r.algo === 'ch') return null
  const A: LatLon = [r.snapped.from.lat, r.snapped.from.lon]
  const B: LatLon = [r.snapped.to.lat, r.snapped.to.lon]
  const dAB = haversineMeters(A, B)
  const fw = prefixStats(d.forward, A, B)
  const bw = prefixStats(d.backward, B, A)
  const total = d.total_settled
  const at = (len: number, q: number) => Math.max(0, Math.min(len - 1, Math.ceil(q * len) - 1))
  const entries: LogEntry[] = []
  const marks = [0.03, 0.12, 0.3, 0.55, 0.8, 1]

  for (const q of marks) {
    const done = q === 1
    const settled = Math.round(q * total)
    const i = at(d.forward.length, q)
    const rF = fw.maxFromOrigin[i] ?? 0
    const closest = fw.minToTarget[i] ?? dAB
    const behindPct = d.forward.length ? Math.round((100 * (fw.behind[i] ?? 0)) / (i + 1)) : 0

    if (r.algo === 'dijkstra') {
      entries.push({
        at: q,
        tone: done ? 'done' : 'fw',
        text: done
          ? `Reached B after settling ${n(total)} nodes (${n(r.stats.edges_relaxed)} edges relaxed). It explored a disc about ${fmtDist(rF)} around A, although B is only ${fmtDist(dAB)} away, because it cannot know which direction B lies in.`
          : `${n(settled)} nodes settled. The ripple now reaches ${fmtDist(rF)} from A. B is ${fmtDist(dAB)} away; the closest explored node is ${fmtDist(closest)} from B. ${behindPct}% of what it explored lies behind A, away from B.`,
      })
    } else if (r.algo === 'astar') {
      const progress = dAB > 0 ? Math.max(0, Math.round((100 * (dAB - closest)) / dAB)) : 100
      entries.push({
        at: q,
        tone: done ? 'done' : 'fw',
        text: done
          ? `Reached B after settling ${n(total)} nodes (${n(r.stats.edges_relaxed)} edges relaxed). The straight-line estimate kept the search biased toward B.`
          : `${n(settled)} nodes settled. The closest explored node is ${fmtDist(closest)} from B (${progress}% of the straight-line way). ${behindPct}% of explored nodes are behind A, so the estimate is steering the search toward B.`,
      })
    } else {
      const j = at(d.backward.length, q)
      const rB = bw.maxFromOrigin[j] ?? 0
      const gap = dAB - rF - rB
      entries.push({
        at: q,
        tone: done ? 'done' : 'fw',
        text: done
          ? `The two searches met and no shorter route through any meeting point was possible. ${n(total)} nodes settled in total (${n(r.stats.edges_relaxed)} edges relaxed).`
          : `${n(settled)} nodes settled. The forward ripple from A reaches ${fmtDist(rF)} and the backward ripple from B reaches ${fmtDist(rB)}. ${gap > 0 ? `The frontiers are still about ${fmtDist(gap)} apart.` : 'The frontiers overlap, so it is checking that no shorter route exists.'}`,
      })
    }
  }
  return { unit: 'fraction', total: 1, entries, phases: [] }
}

export function buildNarration(r: RouteResponse | null, a: LatLon | null, b: LatLon | null): Narration | null {
  if (!r?.debug || !a || !b) return null
  return chNarration(r, a, b) ?? frontierNarration(r)
}

/** True if this result is played as a story rather than a frontier replay. */
export const hasStory = (r: RouteResponse | null | undefined): boolean => !!r?.debug?.ch

/** Current playback position in the narration's units (-1 = not started,
 * Infinity = finished). */
export function positionOf(anim: Animation, r: RouteResponse, now: number): number {
  if (anim.skipped) return Infinity
  if (anim.startedAt === null) return -1
  const el = elapsedSec(anim, now)
  if (hasStory(r)) return el * anim.pace
  const total = r.debug?.total_settled ?? 0
  return total > 0 ? Math.min(1, (el * anim.rate) / total) : 1
}
