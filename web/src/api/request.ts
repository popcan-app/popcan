export interface FieldProblem {
  location: string
  message: string
}

export class ApiError extends Error {
  readonly status: number
  readonly errors: readonly FieldProblem[]
  readonly body: unknown
  constructor(status: number, message: string, errors: readonly FieldProblem[] = [], body?: unknown) {
    super(message)
    this.status = status
    this.errors = errors
    this.body = body
  }
}

function fieldProblems(raw: unknown): FieldProblem[] {
  if (!Array.isArray(raw)) return []
  return raw.flatMap((e: unknown) => {
    if (typeof e !== "object" || e === null) return []
    const { location, message } = e as { location?: unknown; message?: unknown }
    return [
      { location: typeof location === "string" ? location : "", message: typeof message === "string" ? message : "" },
    ]
  })
}

const refused = new Set<() => void>()

/** Hears of every answer that says the sign-in is over or was refused. */
export function onRefused(listener: () => void): () => void {
  refused.add(listener)
  return () => {
    refused.delete(listener)
  }
}

export interface RequestOptions {
  signal?: AbortSignal
}

type Query = Record<string, string | number | boolean | readonly string[] | null | undefined>

export async function request<T>(
  method: string,
  path: string,
  query: Query | undefined,
  body: unknown,
  options?: RequestOptions,
): Promise<T> {
  let url = path
  if (query) {
    const qs = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (typeof v === "object" && v !== null) for (const item of v) qs.append(k, item)
      else if (v !== undefined && v !== null) qs.set(k, String(v))
    }
    const s = qs.toString()
    if (s) url += `?${s}`
  }
  const headers: Record<string, string> = { "X-Popcan": "1", Accept: "application/json" }
  if (body !== undefined) headers["Content-Type"] = "application/json"
  const res = await fetch(url, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: "same-origin",
    signal: options?.signal,
  })
  if (!res.ok) {
    let detail = res.statusText
    let errors: FieldProblem[] = []
    let problem: { detail?: string; errors?: unknown } | null | undefined
    try {
      problem = (await res.json()) as { detail?: string; errors?: unknown } | null
      if (problem?.detail) detail = problem.detail
      errors = fieldProblems(problem?.errors)
    } catch {
      // the body was not JSON
    }
    if (res.status === 401) for (const l of refused) l()
    throw new ApiError(res.status, detail, errors, problem)
  }
  if (res.status === 204) return undefined as T
  const text = await res.text()
  return (text ? JSON.parse(text) : undefined) as T
}

export function wsUrl(path: string): string {
  const proto = window.location.protocol === "https:" ? "wss:" : "ws:"
  return `${proto}//${window.location.host}${path}`
}
