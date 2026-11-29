// Typed client for the Go routing API. The types mirror the JSON produced
// by internal/api (api.go) field for field.

export type Algorithm = 'dijkstra' | 'bidir' | 'astar' | 'ch'

export const ALGORITHMS: readonly Algorithm[] = ['dijkstra', 'bidir', 'astar', 'ch']

export const ALGORITHM_LABELS: Record<Algorithm, string> = {
  dijkstra: 'Dijkstra',
  bidir: 'Bidirectional Dijkstra',
  astar: 'A*',
  ch: 'Contraction Hierarchies',
}

/** A [lat, lon] pair in degrees. */
export type LatLon = [number, number]

export interface InfoResponse {
  nodes: number
  edges: number
  shortcuts: number
  /** [minLat, minLon, maxLat, maxLon] */
  bbox: [number, number, number, number]
  algorithms: Algorithm[]
}

export interface SnappedPoint {
  lat: number
  lon: number
  node: number
  offset_meters: number
}

export interface RouteStats {
  nodes_settled: number
  edges_relaxed: number
  query_micros: number
}

export interface Debug {
  forward: LatLon[]
  backward: LatLon[]
  total_settled: number
  truncated: boolean
}

export interface RouteResponse {
  algo: Algorithm
  found: boolean
  snapped: { from: SnappedPoint; to: SnappedPoint }
  duration_seconds: number
  distance_meters: number
  path: LatLon[]
  stats: RouteStats
  debug?: Debug
}

export interface CompareResponse {
  results: RouteResponse[]
}

interface ErrorResponse {
  error: string
}

/** An error returned by the API, with its HTTP status. */
export class ApiError extends Error {
  readonly status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

function isErrorResponse(v: unknown): v is ErrorResponse {
  return typeof v === 'object' && v !== null && typeof (v as { error?: unknown }).error === 'string'
}

async function getJSON<T>(url: string, signal?: AbortSignal): Promise<T> {
  let res: Response
  try {
    res = await fetch(url, { signal })
  } catch (e) {
    if (e instanceof DOMException && e.name === 'AbortError') throw e
    throw new ApiError(0, 'Cannot reach the routing server. Is it running on port 8080?')
  }
  const body: unknown = await res.json().catch(() => null)
  if (!res.ok) {
    throw new ApiError(res.status, isErrorResponse(body) ? body.error : `HTTP ${res.status}`)
  }
  return body as T
}

const fmt = (p: LatLon) => `${p[0].toFixed(6)},${p[1].toFixed(6)}`

export function fetchInfo(signal?: AbortSignal): Promise<InfoResponse> {
  return getJSON<InfoResponse>('/api/info', signal)
}

export function fetchCompare(
  from: LatLon,
  to: LatLon,
  algos: Algorithm[],
  settledMax: number,
  signal?: AbortSignal,
): Promise<CompareResponse> {
  const q = new URLSearchParams({
    from: fmt(from),
    to: fmt(to),
    algos: algos.join(','),
    debug: '1',
    settled_max: String(settledMax),
  })
  return getJSON<CompareResponse>(`/api/compare?${q.toString()}`, signal)
}
