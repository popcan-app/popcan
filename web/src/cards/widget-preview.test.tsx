import { ChatThread } from "@popcan/ui"
import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { ChatItem } from "../api/api.gen"
import { kitProps } from "../i18n/kit.gen"
import { toMessages } from "../pages/agent-model"
import { chatCard } from "./chat-cards"
import { HostedCard, type HostedState } from "./hosted"
import { WidgetPreviewCard } from "./widget-preview"

const sha = "b".repeat(64)
const png = "data:image/png;base64,iVBORw0KGgo="
const data = {
  id: "orders",
  view: {
    version: 1,
    id: "orders",
    title: "<script>alert(1)</script>",
    size: "m",
    blocks: [
      { type: "text", text: "</script><img src=x onerror=alert(1)>" },
      { type: "image", src: `/media/${sha}`, alt: '" onload="alert(1)' },
      { type: "button", label: "Go", action: "go" },
    ],
  },
  draft: { version: 1, title: "Orders" },
  replaces: true,
  canSave: true,
}
const call = () => Promise.resolve({ text: "" })

function shown(result: Partial<Extract<HostedState, { state: "shown" }>["result"]>): HostedState {
  return { state: "shown", result: { text: "", failed: false, data, meta: {}, ...result }, call, note: undefined }
}

test("hostile widget text is drawn as text", () => {
  const html = renderToStaticMarkup(<WidgetPreviewCard data={data} images={{ [sha]: png }} call={call} />)
  expect(html).toContain("&lt;script&gt;alert(1)&lt;/script&gt;")
  expect(html).not.toContain("<script")
  expect(html).not.toContain("<img src=x")
  expect(html).not.toContain('" onload="')
  expect(html).toContain(png)
  expect(html).not.toContain("/media/")
})

test("the card offers every size, both themes and the owner's save", () => {
  const html = renderToStaticMarkup(<WidgetPreviewCard data={data} call={call} />)
  for (const text of ["Small", "Medium", "Large", "Wide", "Light", "Dark", "Replace on Overview"])
    expect(html).toContain(text)
  expect(html).toContain("Saving replaces your widget orders")
  expect(html).toContain("Buttons start working once the widget is saved.")
  expect(renderToStaticMarkup(<WidgetPreviewCard data={{ ...data, replaces: false }} call={call} />)).toContain(
    "Save to Overview",
  )
})

test("a stored widget with the weather names its source", () => {
  const stored = { ...data, saved: true, weather: true }
  expect(renderToStaticMarkup(<WidgetPreviewCard data={stored} />)).toContain("Weather from MET Norway, CC BY 4.0")
  expect(renderToStaticMarkup(<WidgetPreviewCard data={{ ...stored, weather: false }} />)).not.toContain("MET Norway")
})

test("there is no save without the right or without a host that calls tools", () => {
  for (const html of [
    renderToStaticMarkup(<WidgetPreviewCard data={{ ...data, canSave: false }} call={call} />),
    renderToStaticMarkup(<WidgetPreviewCard data={data} />),
  ]) {
    expect(html).not.toContain("Replace on Overview")
    expect(html).toContain("this card can&#x27;t save it")
  }
})

test("a picture that did not come is left out and said so", () => {
  const html = renderToStaticMarkup(<WidgetPreviewCard data={data} images={{}} call={call} />)
  expect(html).not.toContain("/media/")
  expect(html).toContain("Some pictures are not shown")
})

test("a card of another shape falls back to one line", () => {
  for (const bad of [undefined, "x", { ...data, view: { version: 9 } }])
    expect(renderToStaticMarkup(<WidgetPreviewCard data={bad} call={call} />)).toContain("can&#x27;t be shown here")
})

const hosted = (view: HostedState) => renderToStaticMarkup(<HostedCard card={WidgetPreviewCard} view={view} />)

test("the hosted page has a state for every moment", () => {
  expect(hosted({ state: "waiting" })).toContain("Waiting for the agent")
  expect(hosted({ state: "cancelled" })).toContain("stopped before this card was ready")
  expect(hosted({ state: "alone" })).toContain("can&#x27;t be shown here")
  expect(hosted(shown({ failed: true, text: "<b>$.definition</b>" }))).toContain("&lt;b&gt;$.definition&lt;/b&gt;")
  expect(hosted(shown({ meta: { "app.popcan/images": { [sha]: png } } }))).toContain(png)
  expect(hosted(shown({ meta: { "app.popcan/images": [png] } }))).toContain("Some pictures are not shown")
})

const item = (name: string): ChatItem => ({
  id: "1",
  role: "tool",
  at: 1,
  tool: { name: "widget_preview", status: "ok", output: "the text answer", card: { name, data } },
})

const inChat = (name: string) =>
  renderToStaticMarkup(
    <ChatThread
      {...kitProps.chatThread}
      agentLabel="Agent"
      messages={toMessages([item(name)], String, { cut: "", images: String }, (id, card) => chatCard("c", id, card))}
    />,
  )

test("the chat draws the same card under its call, and the call alone for a card it does not know", () => {
  const drawn = inChat("widget-preview")
  expect(drawn).toContain("Replace on Overview")
  expect(drawn).toContain(`/media/${sha}`)
  expect(drawn).not.toContain("<iframe")
  expect(inChat("someday")).not.toContain("Replace on Overview")
  expect(inChat("someday")).toContain("widget_preview")
})

test("a widget with a face can be seen as on a phone, its secret stays closed", () => {
  const block = { type: "reveal", label: "Pickup code", button: "Show code" }
  const face = {
    ...data,
    view: {
      version: 1,
      id: "orders",
      title: "Parcel",
      face: { title: "Ready" },
      blocks: [{ ...block, shape: "text" }],
    },
    draft: { title: "Parcel", face: { title: "Ready" }, blocks: [{ ...block, secret: { text: "471 902" } }] },
  }
  const html = renderToStaticMarkup(<WidgetPreviewCard data={face} call={call} />)
  for (const text of ["Shown on", "Web", "iPhone", "Android", "Ready"]) expect(html).toContain(text)
  expect(html).toContain('data-slot="widget-face"')
  expect(html).not.toContain("471 902")
  expect(renderToStaticMarkup(<WidgetPreviewCard data={data} call={call} />)).not.toContain("iPhone")
})

test("a long list in a chat card has pages, not a scroll area", () => {
  const items = Array.from({ length: 12 }, (_, i) => ({ id: `n${i}`, title: `Story ${i}` }))
  const long = {
    ...data,
    view: { version: 1, id: "orders", title: "News", size: "l", face: {}, blocks: [{ type: "scroll", items }] },
  }
  const html = renderToStaticMarkup(<WidgetPreviewCard data={long} call={call} />)
  expect(html).toContain("Next page")
  expect(html).not.toContain("widget-face-scroll")
})

const sized = (text: string, size: string) => ({
  version: 1,
  id: "orders",
  title: "Orders",
  size,
  blocks: [{ type: "text", text }],
})

test("a kept widget shows what was drawn and why it is old", () => {
  const kept = {
    id: "orders",
    draft: {},
    view: sized("Two parcels", "m"),
    sizes: { m: sized("Two parcels", "m") },
    saved: true,
  }
  const html = renderToStaticMarkup(<WidgetPreviewCard data={{ ...kept, stale: "no such column" }} call={call} />)
  for (const text of ["Two parcels", "Not up to date: no such column", "Widget as it is now", "Medium"])
    expect(html).toContain(text)
  for (const text of ["Large", "Save to Overview", "Nothing is saved yet"]) expect(html).not.toContain(text)
})
