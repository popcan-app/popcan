# Wallet: loyalty card of a shop, coupons, offers, points, balance, purchases, receipts

This is all you need to read: the code, then its tests and the types of `popcan`. A long answer comes in two parts, the second with answer_more. Open no `.popcan/types` besides.

Look for five requests: card, points, coupons, personal offers, purchases. Look at each tab once, then save the code below with your paths and fields; skills_check and skills_test say the rest. `sync` reads the app's own responses into the database, `wallet.ts` draws the Wallet from it.

## Card and balance

- An offer exists only inside `offers` of a card.
- `number` is printed, `codeValue` is what the code holds when that differs.
- `balance: "1240"`, `unit: "points"`, `balanceValue: "€12.40"`.
- `actions: { refresh: "<slug>#sync" }` is a button.

## Coupons and personal offers

- At most 100, each with its own stable `key`; one you leave out ends.
- `deadline` in seconds. Leave `status` out also when it is switched on and say so in `badge` (12 characters): `done` means used, and such an offer stays in the Wallet.
- `traffic.replay` sends only GET, so to switch one on tap in the app and wait for the shop's answer. Never one that costs points or whose price is missing.

## Purchase history and receipts

Rows of the database that `table` of the card names, not an item each.

## Schedule

After the owner approved it: tasks_schedule with `skill: "<slug>#sync"`, `every: "daily"`.

## The code

{{loyalty-card: index.ts db.ts parse.ts sync.ts wallet.ts}}

## Its types and tests

`fixtures/traffic.json` is what skills_fixture with `traffic` saves, `fixtures/ui.json` an answer of devices.tree: `{ text?, resource?, bounds, children? }`. Write them once and do not read them back.

{{loyalty-card: types.ts parse.test.ts sync.test.ts}}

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
  offerKind?: "activate" | "code" | "coupon" | "info"; badge?: string // activate needs actions.activate, coupon and code a number
  tone?: "neutral" | "primary" | "agent" | "ok" | "warn" | "danger"
}
interface TableColumn { name: string; label?: string; kind?: "text" | "number" | "date" | "time" | "bool" }
type TablePart = { table: string; columns: (string | TableColumn)[]; title?: string; order?: string | string[]; search?: string[]; filter?: string[] }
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
