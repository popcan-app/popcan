import { heardFrom } from "../lib/read-at"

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

/** Presses that may follow each other quickly and each count: input on the phone and buttons of widgets and pages. */
const EACH_COUNTS = /^\/api\/v1\/device\/(displays\/|notifications\/|text|ui\/)|\/tap$/

const TWICE_MS = 500

let last: { key: string; answer: Promise<unknown> } | undefined

/** A form sent twice or a button clicked twice makes one request: the same POST again, with no other change between them, gets the answer of the first. */
export function request<T>(
  method: string,
  path: string,
  query: Query | undefined,
  body: unknown,
  options?: RequestOptions,
): Promise<T> {
  const ask = () => send<T>(method, path, query, body, options)
  if (method === "GET") return ask()
  if (method !== "POST" || options?.signal || EACH_COUNTS.test(path)) {
    last = undefined
    return ask()
  }
  const key = JSON.stringify([path, query, body])
  if (last?.key === key) return last.answer as Promise<T>
  const at = Date.now()
  const answer = ask()
  const mine = { key, answer }
  last = mine
  const forget = () => {
    if (last === mine) last = undefined
  }
  answer.then(() => setTimeout(forget, at + TWICE_MS - Date.now()), forget)
  return answer
}

/** What the server says when it refuses. */
export async function refusalOf(res: Response): Promise<ApiError> {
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
  return new ApiError(res.status, detail, errors, problem)
}

async function send<T>(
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
  if (!res.ok) throw await refusalOf(res)
  if (method === "GET") heardFrom(path, res.headers.get("X-Popcan-Read-At"))
  if (res.status === 204) return undefined as T
  const text = await res.text()
  return (text ? JSON.parse(text) : undefined) as T
}

export function wsUrl(path: string): string {
  const proto = window.location.protocol === "https:" ? "wss:" : "ws:"
  return `${proto}//${window.location.host}${path}`
}
