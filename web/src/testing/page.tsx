import type { ComponentProps, ComponentType, ReactNode } from "react"
import { mount, until, type Mounted } from "./dom"

const { ROUTES } = await import("../routes")
const { match, useLocation } = await import("../lib/router")
const { StatusProvider } = await import("../shell/status")
const { HelpProvider } = await import("../shell/help")
const { PhoneContext } = await import("../shell/phone")

const phone = {
  dial: () => undefined,
  check: () => undefined,
  snapshot: { connected: false },
} as unknown as ComponentProps<typeof PhoneContext>["value"]

export interface Sent {
  method: string
  path: string
  body: unknown
}

type Answer = object | ((sent: Sent, url: URL) => unknown) | undefined

const real = window.matchMedia
const realFetch = globalThis.fetch

/** Makes the window as narrow as a phone, or wide, for everything that asks for its width. */
export function setNarrow(narrow: boolean): void {
  window.matchMedia = ((query: string) => ({
    matches: narrow && /max-width: (47\.99|63\.99|64\.49)/.test(query),
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as unknown as typeof window.matchMedia
}

/** Answers the panel's requests from a map of "METHOD path" or "path" and keeps what was sent to change something. */
export function serve(answers: Record<string, Answer>): Sent[] {
  const sent: Sent[] = []
  globalThis.fetch = ((input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    const method = init?.method ?? "GET"
    const path = url.pathname.replace("/api/v1", "")
    const one = { method, path, body: typeof init?.body === "string" ? JSON.parse(init.body) : undefined }
    if (method !== "GET") sent.push(one)
    const answer = answers[`${method} ${path}`] ?? (method === "GET" ? answers[path] : undefined)
    const body = typeof answer === "function" ? answer(one, url) : answer
    if (body instanceof Response) return Promise.resolve(body)
    return Promise.resolve(
      new Response(body === undefined ? JSON.stringify({ detail: "not here" }) : JSON.stringify(body), {
        status: body === undefined ? 404 : 200,
        headers: { "Content-Type": "application/json" },
      }),
    )
  }) as typeof fetch
  return sent
}

export function restore(): void {
  window.matchMedia = real
  globalThis.fetch = realFetch
}

/** Draws the page of an address as the panel does, without the shell around it. */
export async function openPage(
  path: string,
  Page: ComponentType<{ match: NonNullable<ReturnType<typeof match>> }>,
): Promise<Mounted> {
  history.replaceState(null, "", path)
  function Here(): ReactNode {
    const location = useLocation()
    const found = ROUTES.map((r) => match(r.path, location)).find((m) => m !== null)
    return (
      <StatusProvider>
        <HelpProvider>
          <PhoneContext value={phone}>{found ? <Page match={found} /> : null}</PhoneContext>
        </HelpProvider>
      </StatusProvider>
    )
  }
  const app = mount(<Here />)
  await until(() => document.querySelector("h1"), "the page")
  return app
}

export const named = (name: string, selector = "button, a, [role=menuitem]", within: ParentNode = document) =>
  [...within.querySelectorAll<HTMLElement>(selector)].find(
    (e) => (e.getAttribute("aria-label") ?? e.textContent ?? "").trim() === name,
  )

export const holding = (text: string, selector = "button", within: ParentNode = document) =>
  [...within.querySelectorAll<HTMLElement>(selector)].find((e) => e.textContent?.includes(text))

export const heading = () => document.querySelector("h1")?.textContent
