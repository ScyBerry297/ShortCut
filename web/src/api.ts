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

/** One node settled by a CH search, as a vertex of that search's tree. */
export interface TracePoint {
  lat: number
  lon: number
  /** Index into the same list, or -1 for the search root. */
  parent: number
  /** The edge from the parent is a shortcut (stands for a stretch of road). */
  shortcut: boolean
  /** Importance in [0,1): 0.99 means top 1% of all junctions. */
  rank: number
  dist_seconds: number
  /** Straight-line distance to the parent, in meters. */
  span_meters: number
  up_edges: number
  up_shortcuts: number
}

export interface CHTrace {
  forward: TracePoint[]
  backward: TracePoint[]
  meet: { lat: number; lon: number; rank: number }
  /** stages[0] is the route in the hierarchy (junctions joined by shortcuts);
   * each later stage unpacks one more level; the last is the real route. */
  stages: LatLon[][]
  total_nodes: number
}

export interface Debug {
  forward: LatLon[]
  backward: LatLon[]
  total_settled: number
  truncated: boolean
  /** Present only for Contraction Hierarchies queries. */
  ch?: CHTrace
}

export interface HierarchyResponse {
  /** [lat, lon, rank] triples ordered by increasing rank. */
  nodes: [number, number, number][]
  total_nodes: number
  min_rank: number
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

export function fetchHierarchy(max = 20000, signal?: AbortSignal): Promise<HierarchyResponse> {
  return getJSON<HierarchyResponse>(`/api/hierarchy?max=${max}`, signal)
}
