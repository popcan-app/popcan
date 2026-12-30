export interface Asked {
  method: string
  path: string
  body: unknown
  query: string
}

export type Route = (body: unknown, asked: Asked) => unknown

export class Refusal {
  readonly status: number
  readonly body: object
  constructor(status: number, body: object = {}) {
    this.status = status
    this.body = body
  }
}

const fits = (pattern: string, asked: string) => {
  const parts = asked.split("/")
  const want = pattern.split("/")
  return want.length === parts.length && want.every((w, i) => w === "*" || w === parts[i])
}

/** Answers the panel's questions by "METHOD /path", where a star stands for any one part; what no route names is refused with 404. */
export function serve(routes: Record<string, Route>) {
  const real = globalThis.fetch
  const asked: Asked[] = []
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost/")
    const method = init?.method ?? "GET"
    const one: Asked = {
      method,
      path: url.pathname.replace("/api/v1", ""),
      body: typeof init?.body === "string" ? JSON.parse(init.body) : undefined,
      query: url.search,
    }
    asked.push(one)
    const route =
      routes[`${method} ${one.path}`] ?? Object.entries(routes).find(([p]) => fits(p, `${method} ${one.path}`))?.[1]
    const answer = route ? await route(one.body, one) : new Refusal(404)
    const [status, body] = answer instanceof Refusal ? [answer.status, answer.body] : [200, answer]
    return new Response(body === undefined ? null : JSON.stringify(body), {
      status: body === undefined ? 204 : status,
      headers: { "content-type": "application/json" },
    })
  }) as unknown as typeof fetch
  return {
    asked,
    /** Everything sent to one route, in order */
    sent: (method: string, path: string) =>
      asked.filter((a) => a.method === method && a.path === path).map((a) => a.body),
    stop: () => {
      globalThis.fetch = real
    },
  }
}
