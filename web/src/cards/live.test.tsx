import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { chatCard } from "./chat-cards"
import { page, sha, widget } from "./live-testkit"
import { PageCard } from "./page"
import { WidgetCard } from "./widget"

const png = "data:image/png;base64,iVBORw0KGgo="
const call = () => Promise.resolve({ text: "" })

test("a live widget is drawn with its link, and says who may press", () => {
  const html = renderToStaticMarkup(<WidgetCard data={widget()} images={{ [sha]: png }} call={call} />)
  for (const text of ["Widget Groceries", "Order", 'href="https://phone.example/"', "Open Overview in Popcan", png])
    expect(html).toContain(text)
  expect(html).not.toContain("/media/")
  expect(html).not.toContain("signed in as the owner")
  const looker = renderToStaticMarkup(<WidgetCard data={widget({ canPress: false })} images={{}} call={call} />)
  expect(looker).toContain("Only you, signed in as the owner, can press buttons here.")
  expect(looker).toContain("Some pictures are not shown in this card.")
  expect(renderToStaticMarkup(<WidgetCard data={widget()} images={{}} />)).toContain("signed in as the owner")
  expect(renderToStaticMarkup(<WidgetCard data={widget({ link: "javascript:alert(1)" })} />)).not.toContain("href")
})

test("a live page draws what a card can and points to the panel for the rest", () => {
  const data = page({}, {})
  data.page.page.blocks.push(
    { type: "table", title: "Bills" } as never,
    { type: "capture", label: "Take a photo", tap: "abcdefghijklmnoq" },
    { type: "button", label: "Pick", tap: "abcdefghijklmnor", from: "bills" } as never,
    { type: "ask", text: "Which?" },
    { type: "capture", tap: "abcdefghijklmnos" } as never,
  )
  const html = renderToStaticMarkup(<PageCard data={data} images={{ [sha]: png }} call={call} />)
  for (const text of [
    "Page Documents",
    "<strong>there</strong>",
    png,
    "Scan",
    "Done at",
    "One",
    "Inside",
    "Bills: open the page in Popcan to use this.",
    "Take a photo: open the page in Popcan to use this.",
    "Pick: open the page in Popcan to use this.",
    "A question for your agent: open the page in Popcan to use this.",
    "A picture to take: open the page in Popcan to use this.",
    'href="https://phone.example/pages/docs/scan?mode=qr"',
    "Only you, signed in as the owner",
  ])
    expect(html).toContain(text)
  expect(html).not.toContain("/media/")
  const never = renderToStaticMarkup(<PageCard data={page({}, { page: undefined, waiting: true })} />)
  expect(never).toContain("It is drawn for this link within about a minute.")
  for (const bad of [undefined, {}, { page: { skill: "x" } }])
    expect(renderToStaticMarkup(<PageCard data={bad} />)).toContain("can&#x27;t be shown here")
})

test("the panel's chat draws both cards for the owner, with the panel's pictures and paths", () => {
  const w = renderToStaticMarkup(
    <>{chatCard("c", "1.0", { name: "widget", data: widget({ canPress: false, link: "/" }) })}</>,
  )
  expect(w).toContain("Widget Groceries")
  expect(w).toContain(`/media/${sha}`)
  expect(w).not.toContain("signed in as the owner")
  const p = renderToStaticMarkup(
    <>{chatCard("c", "1.0", { name: "page", data: page({ link: "/pages/docs/scan?mode=qr" }) })}</>,
  )
  expect(p).toContain(`/media/${sha}`)
  expect(p).toContain("Open the page in Popcan")
  expect(p).not.toContain("signed in as the owner")
})
