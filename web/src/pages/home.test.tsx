import { expect, mock, test } from "bun:test"
import type { ReactElement } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import type { AgentStatus, InboxItem, ModelConnection } from "../api/api.gen"
import { StatusProvider } from "../shell/status"
import type { HomeNeed, NeedRows } from "./home-model"
import { NeedsList } from "./requests/home-needs"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: HomePage, ServerCard } = await import("./home")
const { StartProblem, TaskComposer, withPart } = await import("./home-composer")

const noop = () => undefined
const draw = (page: ReactElement) => renderToStaticMarkup(<StatusProvider>{page}</StatusProvider>)

const approval = {
  id: "apr_1",
  kind: "approval",
  status: "pending",
  title: "Turn on Wi-Fi",
  body: "",
  sender: "Assistant",
  asker: { kind: "agent" },
  options: [],
  createdAt: 1_800_000_000,
  needsYou: true,
  nonce: "n",
} as unknown as InboxItem

const list = (needs: readonly HomeNeed[], over: Partial<NeedRows> = {}): NeedRows => ({
  rows: needs.map((need) => ({ need })),
  waiting: needs.length,
  more: 0,
  ...over,
})
const needs = (rows: NeedRows, state: { loading?: boolean; onRetry?: () => void } = {}) =>
  draw(
    <NeedsList
      list={rows}
      loading={state.loading ?? false}
      onRetry={state.onRetry}
      opened={new Set()}
      onOpen={noop}
      onDone={noop}
      onChanged={noop}
    />,
  )

test("nothing is said to wait only once all of it is known", () => {
  const nothing = "Nothing needs you"
  expect(needs(list([]))).toContain(nothing)
  expect(needs(list([]), { loading: true })).not.toContain(nothing)
  const failed = needs(list([]), { onRetry: noop })
  expect(failed).not.toContain(nothing)
  expect(failed).toContain("Try again")
})

const row = (item: InboxItem) => needs(list([{ id: item.id, kind: "ask", item }]))

test("a plain approval is allowed in its row, one with more to read is opened first", () => {
  const plain = row(approval)
  expect(plain).toContain("Turn on Wi-Fi")
  expect(plain).toContain(">Allow<")
  expect(plain).toContain("Don’t allow")
  const wordy = row({ ...approval, body: "It also turns off mobile data" })
  expect(wordy).not.toContain(">Allow<")
  expect(wordy).toContain("Read and answer")
})

test("the phone, the space and the key are rows with their own action", () => {
  const html = needs(
    list([
      { id: "phone", kind: "phone", gaveUp: false, restart: false },
      { id: "space", kind: "space", percent: 91, free: 4.2 },
      { id: "key", kind: "key", key: "0123456789abcdef", broken: false },
    ]),
  )
  expect(html).toContain("91")
  expect(html).toContain("4.2")
  expect(html.match(/<li\b/g)?.length).toBe(3)
  expect(html).not.toContain("0123456789abcdef")
})

test("the task of an address is filled in, not started", () => {
  const html = draw(<TaskComposer prompt="Order milk" />)
  expect(html.match(/<textarea\b/g)?.length).toBe(1)
  expect(html).toContain(">Order milk</textarea>")
})

test("a part added to the task keeps what is typed", () => {
  expect(withPart("", "b")).toBe("b")
  expect(withPart("  \n", "b")).toBe("b")
  expect(withPart("a \n", "b")).toBe("a\nb")
  expect(withPart("a\nb ", "b")).toBe("a\nb ")
  expect(withPart("ab", "b")).toBe("ab\nb")
})

test("a task that cannot start says why and leads to the settings", () => {
  const status = { ready: false, connected: false } as unknown as AgentStatus
  expect(draw(<StartProblem status={status} connections={[] as ModelConnection[]} />)).toContain("<button")
})

test("the card of the server tells a failure from no numbers", () => {
  const q = { data: undefined, error: new Error("down"), loading: false, updated: undefined, reload: noop }
  expect(draw(<ServerCard stats={q} />)).toContain("Try again")
})

test("Home has the task first, then what waits, then the widgets", () => {
  const html = draw(<HomePage match={{ params: {}, query: new URLSearchParams("prompt=Order+milk") }} />)
  const at = ["Good ", ">Order milk</textarea>", "needs-you-strip", ">Arrange<"].map((part) => html.indexOf(part))
  expect(at).not.toContain(-1)
  expect(at).toEqual(at.toSorted((a, b) => a - b))
  expect(html).not.toContain("Nothing needs you")
})
