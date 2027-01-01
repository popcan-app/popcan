# Wallet: loyalty card of a shop, coupons, offers, points, balance, purchases, receipts

A whole skill. `index.ts`, `switch.ts` (turns free coupons on) and more tests: examples_get `loyalty-card`. Look at each tab of the app once, then save this with your paths and fields; skills_check and skills_test say the rest.

## Offers and coupons: take all of them

- Every offer of the shop, not only the personal ones: weekly products, coupons, challenges, things for points, tickets. The Wallet takes 600 for a card and sorts, searches and groups them itself. Compare your count with the shop's.
- Look for the categories: names and pictures, often in another answer. They go in `data.categories` in the shop's order, the id in `category` of each offer.
- Use the fields, not words in `badge` or `note`. `state` only for what the shop wants switched on. `status: "done"` means used.
- Save each picture once with assets.save and keep the reference. A run takes 600.

## Something the owner has to turn on

An empty list is not "none". When a consent or a profile field is missing, do not turn it on yourself: put one sentence that says what and where into `data.note` of the card, return it as `ask`, and tell the owner.

## Purchase history and receipts

Rows that `table` names, `row` for the last ones on the page, `child` for the receipt. Read all pages the first time.

## One loyalty card

Put none in by hand while you write the skill. If you did, the skill's card takes its place: remove nothing.

## Schedule

Once approved: tasks_schedule, `skill: "<slug>#sync"`, `every: "daily"`.

## The code

{{loyalty-card: db.ts sync.ts wallet.ts}}

## Its types and tests

`fixtures/traffic.json` is what skills_fixture with `traffic` saves, `fixtures/ui.json` an answer of devices.tree. Write them once and do not read them back. `switch.ts` taps in the app, since a replay only reads; it leaves alone what costs points or has no price.

{{loyalty-card: types.ts shapes.ts parse.ts sync.test.ts}}

## Types of popcan

Shortened: what such a skill uses. All of a topic: skills_types, for example `["wallet"]`.

```ts
type WalletKind = "card" | "offer" | "promo" | "order" | "ticket" | "subscription" | "receipt" | "giftcard" | "pass"
type CodeFormat = "none" | "qr" | "aztec" | "pdf417" | "datamatrix" | "code128" | "code39" | "code93" | "ean13" | "ean8" | "upca" | "upce" | "itf" | "codabar"
interface WalletInput { // defineWallet adds key, kind, offers, table
  title: string; subtitle?: string; color?: string; number?: string; codeValue?: string; codeFormat?: CodeFormat
  balance?: string; unit?: string; balanceValue?: string; deadline?: number; package?: string
  status?: "active" | "done" | "later" | "expired" | "archived"; actions?: Record<string, string>; data?: WalletData
}
interface WalletData {
  image?: string; logo?: string // from assets.save
  details?: string; note?: string; headline?: string; terms?: string[]; price?: string; total?: string
  fields?: { label: string; value: string; qty?: string }[]
  tier?: string; tierNext?: string; progress?: number; stamps?: [number, number]
  badge?: string // at most 12 characters, for what is no percent: "2 for 1"
  type?: "product" | "coupon" | "challenge" | "points" | "ticket"; category?: string // of an offer, as all below but categories
  oldPrice?: string; discount?: number; points?: number // percent; points a challenge gives or the offer costs
  state?: "on" | "off"; personal?: boolean; from?: number // off with actions.activate: the page shows Turn on
  categories?: { id: string; name: string; image?: string }[] // of a card, at most 40
}
interface TableColumn { name: string; label?: string; kind?: "text" | "number" | "date" | "time" | "bool" }
type TablePart = { table: string; columns: (string | TableColumn)[]; title?: string; order?: string | string[]; search?: string[]; filter?: string[]; row?: TableLine }
type TableLine = { title: string; amount: string; date?: string; note?: string; saved?: string; currency?: string } // columns, but currency
interface ViewTable extends TablePart { // also file, skill
  key?: string; where?: Record<string, string | number | boolean>; child?: TablePart & { parent: string } }

interface FlowFilter { host?: string; path?: string; method?: string; package?: string; status?: number | number[]; body?: string } // path with {id} is a template
const traffic: {
  capture<R>(f: () => R, filter: FlowFilter, opts?: { timeoutMs?: number }): { result: R; flow: Flow }
  mark(): number; since(mark: number, filter?: FlowFilter): Flow[]; wait(filter: FlowFilter, opts?: { since?: number; timeoutMs?: number }): Flow
  json<T = unknown>(flow: Flow | number, schema?: Schema, part?: "resp" | "req"): T
  replay<T = unknown>(flow: Flow | number | FlowFilter, change: { path?: string; query?: string | Record<string, string | number | boolean> }, schema?: Schema): T // at most 200 a run
}

const devices: {
  launch(display: number, pkg: string, opts?: { profile?: number }): void; stop(pkg: string, opts?: { profile?: number }): void
  tree(display?: number): unknown; screenshot(display?: number): Image
  tap(display: number, x: number, y: number): void; swipe(display: number, x1: number, y1: number, x2: number, y2: number, ms?: number): void
  key(display: number, key: string): void; text(display: number, text: string): void
  act(display: number, selector: Selector, action: Action): void
}
interface Selector { text?: string; resource?: string; desc?: string; class?: string; role?: string; name?: string; exact?: boolean; index?: number }
interface Action { kind: "click" | "longClick" | "setText" | "scroll" | "focus"; text?: string; direction?: "up" | "down" | "left" | "right" }
interface CheckOptions { ui?: UICondition; flow?: FlowFilter; shape?: Schema; timeoutMs?: number; hint?: string } // of checkpoint(name, options)

interface Table<R> { // data.tables.<name>
  upsert(rows: Partial<R> | Partial<R>[]): number; get(key: R[keyof R] | Partial<R>): R | null
  find(where?: Where<R>, opts?: { orderBy?: OrderBy<R> | OrderBy<R>[]; limit?: number; offset?: number }): R[]; count(where?: Where<R>): number
  update(where: Where<R>, patch: Partial<R>): number; delete(where: Where<R>): number
}
// Where: a value, a list, null or { gt, gte, lt, lte, ne, like }

const assets: { save(img: Image | string): string } // a picture or an https address of meta.hosts; needs "widgets", "net" for an address
const image: {
  crop(png: string, x: number, y: number, w: number, h: number): string; codes(img: Image | string) // gives { format, text, bounds }[]
}
```
