export class ApiError extends Error {
  readonly status: number
  readonly body: unknown
  constructor(status: number, message: string, body?: unknown) {
    super(message)
    this.status = status
    this.body = body
  }
}

export interface RequestOptions {
  signal?: AbortSignal
}

type Query = Record<string, string | number | boolean | null | undefined>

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
    for (const [k, v] of Object.entries(query)) if (v !== undefined && v !== null) qs.set(k, String(v))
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
    let problem: { detail?: string } | null | undefined
    try {
      problem = (await res.json()) as { detail?: string } | null
      if (problem?.detail) detail = problem.detail
    } catch {
      // the body was not JSON
    }
    throw new ApiError(res.status, detail, problem)
  }
  if (res.status === 204) return undefined as T
  const text = await res.text()
  return (text ? JSON.parse(text) : undefined) as T
}

export function wsUrl(path: string): string {
  const proto = window.location.protocol === "https:" ? "wss:" : "ws:"
  return `${proto}//${window.location.host}${path}`
}
