import { useState, type ComponentType } from "react"
import { useSettings } from "../lib/settings"
import type { BodyProps } from "../pages/settings/body"
import { HeadContext, type Head } from "../pages/settings/head"
import { StatusProvider } from "../shell/status"
import { mount, settle, until, type Mounted } from "./dom"

export interface Asked {
  method: string
  path: string
  body: unknown
}

type Answer = unknown

export class Refusal {
  readonly status: number
  readonly body: Record<string, unknown>

  constructor(status: number, body: Record<string, unknown> = {}) {
    this.status = status
    this.body = body
  }
}

const NOW = new Date(2026, 11, 5, 15, 0).getTime()

const json = (body: unknown, status = 200) =>
  new Response(status === 204 ? null : JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  })

/** One page of Settings with a server of answers: "GET /api/v1/x" gives a value, a function of the request or a Refusal. */
export function openPage(
  Page: ComponentType<BodyProps>,
  answers: Record<string, Answer>,
  {
    narrow = false,
    item,
    settings = {},
  }: { narrow?: boolean; item?: string; settings?: Record<string, string | { value: string; options: string[] }> } = {},
) {
  const asked: Asked[] = []
  const values = new Map(Object.entries(settings))
  const realFetch = globalThis.fetch
  const realMedia = window.matchMedia
  window.matchMedia = ((query: string) => ({
    matches: narrow && query.includes("47.99rem"),
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as unknown as typeof window.matchMedia
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    const method = init?.method ?? "GET"
    const body: unknown = typeof init?.body === "string" ? JSON.parse(init.body) : undefined
    if (method !== "GET") asked.push({ method, path: url.pathname, body })
    if (url.pathname === "/api/v1/settings")
      return json(
        [...values].map(([key, v]) =>
          Object.assign({ key, kind: "string", group: "x", isSet: true }, typeof v === "string" ? { value: v } : v),
        ),
      )
    const key = /^\/api\/v1\/settings\/(.+)$/.exec(url.pathname)?.[1]
    if (key && !(`${method} ${url.pathname}` in answers)) {
      const old = values.get(key)
      const value = method === "PUT" ? String((body as { value: unknown }).value) : ""
      values.set(key, typeof old === "object" ? { ...old, value } : value)
      return json({})
    }
    const found = answers[`${method} ${url.pathname}`]
    const answer: unknown = await (typeof found === "function"
      ? (found as (body: unknown, query: URLSearchParams) => unknown)(body, url.searchParams)
      : found)
    if (answer instanceof Refusal) return json(answer.body, answer.status)
    if (answer === undefined) return method === "GET" ? json({ detail: "not here" }, 404) : json(undefined, 204)
    return json(answer)
  }) as typeof fetch

  function Body() {
    const s = useSettings()
    const [head, setHead] = useState<Head>()
    return (
      <StatusProvider>
        <HeadContext value={setHead}>
          {head?.aside}
          <Page s={s} now={NOW} item={item} />
        </HeadContext>
      </StatusProvider>
    )
  }
  const app: Mounted = mount(<Body />)
  return {
    asked,
    now: NOW,
    close: () => {
      app.unmount()
      document.body.replaceChildren()
      globalThis.fetch = realFetch
      window.matchMedia = realMedia
    },
  }
}

const named = (e: Element) => e.getAttribute("aria-label") ?? e.textContent?.trim()

export const control = (name: string, root: ParentNode = document) =>
  [
    ...root.querySelectorAll<HTMLElement>("button, a[href], [role=switch], [role=radio], [role=menuitem], input"),
  ].findLast((e) => named(e) === name || e.closest("label")?.textContent?.startsWith(name))

export const there = (name: string) => until(() => control(name), name)

export const says = (text: string) => until(() => document.body.textContent?.includes(text), text)

export async function type(field: HTMLInputElement | HTMLTextAreaElement, text: string) {
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field) as object, "value")!.set!.call(field, text)
  field.dispatchEvent(new Event("input", { bubbles: true }))
  await settle()
}

export const field = (label: string) =>
  until(() => {
    const l = [...document.querySelectorAll("label")].find((x) => x.textContent?.trim().startsWith(label))
    return l?.htmlFor ? (document.getElementById(l.htmlFor) as HTMLInputElement | null) : undefined
  }, label)
