// Shared playback clock for the two map panes and their explanations.
//
// Two kinds of playback share one clock:
//   - Frontier replay (Dijkstra, bidirectional, A*): progress is the fraction
//     of settled nodes revealed, advancing at `rate` nodes per second.
//   - The Contraction Hierarchies story: progress is story time in seconds,
//     advancing at `pace` story-seconds per real second.

export interface Animation {
  /** performance.now() when playback started, or null before the first run. */
  startedAt: number | null
  /** performance.now() when paused, or null while running. */
  pausedAt: number | null
  /** Frontier replay speed: settled nodes revealed per second. */
  rate: number
  /** Story speed multiplier for Contraction Hierarchies (1 = normal). */
  pace: number
  /** Jump straight to the finished state. */
  skipped: boolean
}

export const initialAnimation = (): Animation => ({
  startedAt: null,
  pausedAt: null,
  rate: 20000,
  pace: 1,
  skipped: false,
})

/** Real seconds since playback started (frozen while paused). */
export function elapsedSec(anim: Animation, now: number): number {
  if (anim.startedAt === null) return 0
  return Math.max(0, ((anim.pausedAt ?? now) - anim.startedAt) / 1000)
}

export const isRunning = (anim: Animation): boolean =>
  anim.startedAt !== null && !anim.skipped && anim.pausedAt === null

/** Start (or restart) playback from the beginning. */
export function restarted(anim: Animation, now: number): Animation {
  return { ...anim, startedAt: now, pausedAt: null, skipped: false }
}

/** Pause or resume, keeping the position. */
export function toggled(anim: Animation, now: number): Animation {
  if (anim.startedAt === null || anim.skipped) return anim
  if (anim.pausedAt === null) return { ...anim, pausedAt: now }
  return { ...anim, startedAt: anim.startedAt + (now - anim.pausedAt), pausedAt: null }
}

/** Change a speed setting without moving the current position. `field` is the
 * setting that changes; the position is (elapsed x field), so rescale elapsed. */
export function withSpeed(anim: Animation, field: 'rate' | 'pace', value: number, now: number): Animation {
  if (anim.startedAt === null) return { ...anim, [field]: value }
  const el = elapsedSec(anim, now)
  const rescaled = (el * anim[field]) / value
  return { ...anim, [field]: value, startedAt: now - rescaled * 1000, pausedAt: anim.pausedAt === null ? null : now }
}

/** Back to "not started", keeping the speed settings. Used when the results
 * are cleared or replaced, so no paused/skipped state leaks into a new run. */
export function fresh(anim: Animation): Animation {
  return { ...anim, startedAt: null, pausedAt: null, skipped: false }
}

/** Jump to the end; clears any pause so the controls reflect the new state. */
export function skippedToEnd(anim: Animation): Animation {
  return { ...anim, skipped: true, pausedAt: null }
}
