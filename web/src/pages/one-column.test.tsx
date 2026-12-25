import { expect, mock, test } from "bun:test"
import type { ComponentProps, ReactNode } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import { PhoneContext } from "../shell/phone"
import { StatusProvider } from "../shell/status"
import AgentDataPage from "./agentdata"
import CalendarPage from "./calendar"
import { PeopleTab } from "./contacts"
import AppsDataPage from "./data"
import FilesPage from "./files"
import InboxPage from "./inbox"
import { MailTab } from "./mail"
import NewsPage from "./news"
import { MessagesTab } from "./sip"
import SkillsPage from "./skills"
import TasksPage from "./tasks"
import VaultPage from "./vault"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: AgentPage } = await import("./agent")

const noop = () => undefined
const match = (params: Record<string, string> = {}) => ({ params, query: new URLSearchParams() })
const calls = { lines: [], voice: [], outgoing: "", toText: false }
const overview = { lines: [], accounts: [], trunks: [], blocked: [], paused: false, unread: 0 }

const people = (focus?: string) => (
  <PhoneContext value={{ dial: noop } as unknown as ComponentProps<typeof PhoneContext>["value"]}>
    <PeopleTab focus={focus} calls={calls} />
  </PhoneContext>
)
const mail = <MailTab accounts={[]} aliases={[]} codes={[]} unread={0} box="all" onBox={noop} onChanged={noop} />
const messages = <MessagesTab overview={overview as never} voice={[]} onChanged={noop} />

const draw = (node: ReactNode) => renderToStaticMarkup(<StatusProvider>{node}</StatusProvider>)

const views = (node: ReactNode) =>
  [...draw(node).matchAll(/data-slot="phone-layout" data-view="(\w+)" data-mode="(\w+)"/g)].map((m) =>
    m.slice(1).join(" "),
  )

test("a page with a list starts at its list when there is room for one column only", () => {
  const pages: [string, ReactNode][] = [
    ["news", <NewsPage key="n" />],
    ["inbox", <InboxPage key="i" match={match()} />],
    ["contacts", people()],
    ["messages", messages],
    ["stash", <VaultPage key="v" match={match()} />],
    ["tasks", <TasksPage key="t" match={match()} />],
    ["skills", <SkillsPage key="s" match={match()} />],
    ["agent data", <AgentDataPage key="d" />],
    ["apps data", <AppsDataPage key="p" />],
  ]
  for (const [name, page] of pages) expect([name, ...views(page)]).toEqual([name, "list auto"])
})

test("an address or a call that names an item opens the item", () => {
  expect(views(<InboxPage match={match({ id: "n1" })} />)).toEqual(["detail auto"])
  expect(views(people("c1"))).toEqual(["detail auto"])
  expect(views(<TasksPage match={match({ id: "task_1" })} />)).toEqual(["detail auto"])
  expect(views(<SkillsPage match={match({ "*": "shop" })} />)).toEqual(["detail auto"])
})

test("a chat, the calendar and the files of a folder come first, with a named way to the list beside them", () => {
  for (const [page, back] of [
    [<AgentPage key="a" match={match()} />, "Chats"],
    [<CalendarPage key="c" />, "Now and next"],
    [<FilesPage key="f" match={match()} />, "Storage"],
  ] as const) {
    expect(views(page)).toEqual(["detail auto"])
    expect(draw(page)).toContain(`aria-label="${back}"`)
  }
})

test("the calendar's list has a way back to the grid that only one column shows", () => {
  expect(draw(<CalendarPage />)).toMatch(/<button[^>]*class="[^"]*@3xl\/phone-layout:hidden/)
})

test("mail starts at the messages of a folder, one step from the folders and one from a message", () => {
  expect(views(mail)).toEqual(["detail auto", "list auto"])
  const html = renderToStaticMarkup(mail)
  expect(html).toMatch(/<button[^>]*aria-label="Mailboxes"/)
  expect(html).toMatch(/<h2[^>]*>All inboxes</)
})
