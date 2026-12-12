import { describe, expect, test } from "bun:test"
import type { WalletItem } from "../api/api.gen"
import {
  actKey,
  actionRefOf,
  activatable,
  canFindOffers,
  canOpen,
  charges,
  chargesInYear,
  colorOf,
  confirmKind,
  daysLeft,
  drawn,
  listAll,
  squareModules,
  faceCode,
  filterOffers,
  hasCode,
  iconSrc,
  isLinear,
  liveOffer,
  logoSrc,
  moduleMatrix,
  offersByCard,
  monthlyTotal,
  needTone,
  needValue,
  offerFilters,
  offerKind,
  offerState,
  orderLocker,
  orderSteps,
  parcelSource,
  paintOf,
  parseMoney,
  printedNumber,
  returnWindow,
  rowBadge,
  rowDescription,
  selectedFromQuery,
  toLoyaltyCard,
  toOffer,
  toPromoCode,
  trialOf,
  warranty,
  withoutReveal,
} from "./wallet-model"

const hex = (digits: string) => `#${digits}`
const NOW_S = 1_800_000_000
const NOW = NOW_S * 1000
const DAY = 86_400

const item = (over: Partial<WalletItem>): WalletItem => ({
  id: "wal_1",
  kind: "card",
  title: "Greenleaf",
  codeFormat: "none",
  status: "active",
  hasAction: false,
  hasSecret: false,
  actions: [],
  actionRefs: {},
  data: {},
  by: { kind: "agent", name: "Built-in agent" },
  createdAt: NOW_S - DAY,
  updatedAt: NOW_S - DAY,
  ...over,
})

describe("time", () => {
  test("days left round up and never go negative", () => {
    expect(daysLeft(undefined, NOW)).toBe(0)
    expect(daysLeft(NOW_S - 10, NOW)).toBe(0)
    expect(daysLeft(NOW_S + 1, NOW)).toBe(1)
    expect(daysLeft(NOW_S + 2 * DAY, NOW)).toBe(2)
  })
  test("needs values by distance", () => {
    expect(needValue(undefined, NOW)).toBe("")
    expect(needValue(NOW_S - 1, NOW)).toBe("Overdue")
    expect(needValue(NOW_S + 42 * 60, NOW)).toBe("42 min")
    expect(needValue(NOW_S + 3 * DAY, NOW)).toBe("3 days")
  })
  test("needs tones by kind, overdue is danger", () => {
    expect(needTone(item({ kind: "pass", deadline: NOW_S + 60 }), NOW)).toBe("warn")
    expect(needTone(item({ kind: "ticket", deadline: NOW_S + 60 }), NOW)).toBe("primary")
    expect(needTone(item({ kind: "subscription", deadline: NOW_S + 60 }), NOW)).toBe("danger")
    expect(needTone(item({ kind: "receipt", deadline: NOW_S + 60 }), NOW)).toBe("ok")
    expect(needTone(item({ kind: "receipt", deadline: NOW_S - 60 }), NOW)).toBe("danger")
  })
})

describe("links and hostile ids", () => {
  test("only wallet ids are taken from the query", () => {
    expect(selectedFromQuery("/wallet?item=wal_01ABC")).toBe("wal_01ABC")
    expect(selectedFromQuery("/wallet")).toBeUndefined()
    expect(selectedFromQuery("/wallet?item=../../x")).toBeUndefined()
    expect(selectedFromQuery("/wallet?item=wal_%3Cscript%3E")).toBeUndefined()
    expect(selectedFromQuery(`/wallet?item=wal_${"a".repeat(80)}`)).toBeUndefined()
  })
  test("parcel sources accept only plain message ids", () => {
    expect(parcelSource("mail_01J9")).toBe("mail:mail_01J9")
    expect(parcelSource("")).toBeUndefined()
    expect(parcelSource("a b")).toBeUndefined()
    expect(parcelSource("x\u202e")).toBeUndefined()
    expect(parcelSource("a".repeat(151))).toBeUndefined()
  })
  test("colors outside the kit's palette are dropped", () => {
    expect(colorOf("green")).toBe("green")
    expect(colorOf("gray")).toBeUndefined()
    expect(colorOf("red; background:url(x)")).toBeUndefined()
  })
  test("open needs both a package and a device", () => {
    expect(canOpen({ package: "com.example.app", device: "dev_1" })).toBe(true)
    expect(canOpen({ package: "com.example.app" })).toBe(false)
  })
})

describe("cards and offers", () => {
  test("loyalty card from an item", () => {
    const c = toLoyaltyCard(
      item({
        app: "Greenleaf Market",
        subtitle: "Points",
        balance: "1 240",
        unit: "pts",
        color: "green",
        data: { stamps: [3, 10], note: "200 pts expire\nmore" },
      }),
    )
    expect(c).toMatchObject({
      name: "Greenleaf Market",
      kind: "Points",
      balance: "1 240",
      stamps: { have: 3, of: 10 },
      note: "200 pts expire",
    })
    expect(toLoyaltyCard(item({ data: { stamps: [1] } })).stamps).toBeUndefined()
  })
  test("offer kind and state", () => {
    expect(offerKind(item({ kind: "offer", actions: ["activate"] }))).toBe("activate")
    expect(offerKind(item({ kind: "offer", number: "BREAD20" }))).toBe("code")
    expect(offerKind(item({ kind: "offer", number: "123", codeFormat: "code128" }))).toBe("coupon")
    expect(offerKind(item({ kind: "offer", number: "4006381333931", codeFormat: "ean13" }))).toBe("coupon")
    expect(offerKind(item({ kind: "offer", number: "X", codeFormat: "aztec" }))).toBe("code")
    expect(offerKind(item({ kind: "offer" }))).toBe("info")
    expect(offerKind(item({ kind: "offer", data: { offerKind: "coupon" } }))).toBe("coupon")
    const o = item({ id: "wal_o", kind: "offer", actions: ["activate"] })
    expect(offerState(o, new Set())).toBe("todo")
    expect(offerState(o, new Set(["wal_o"]))).toBe("activating")
    expect(offerState({ ...o, status: "done" }, new Set(["wal_o"]))).toBe("done")
    expect(offerState({ ...o, status: "later" }, new Set())).toBe("later")
    expect(offerState(item({ kind: "offer" }), new Set())).toBe("info")
  })
  test("filters, activate all and the offer shape", () => {
    const list = [
      item({ id: "wal_a", kind: "offer", actions: ["activate"] }),
      item({ id: "wal_b", kind: "offer", actions: ["activate"], status: "done" }),
      item({ id: "wal_c", kind: "offer", number: "C1" }),
      item({ id: "wal_d", kind: "offer", data: { offerKind: "activate" } }),
    ]
    const offers = list.map((o) => toOffer(o, new Set()))
    expect(offerFilters(offers)).toEqual(["all", "activate", "code"])
    expect(filterOffers(offers, "code").map((o) => o.id)).toEqual(["wal_c"])
    expect(activatable(list, new Set())).toEqual(["wal_a"])
    expect(activatable(list, new Set(["wal_a"]))).toEqual([])
    expect(offers[2]).toMatchObject({ code: "C1", tone: "primary", source: "agent", sourceDetail: "Built-in agent" })
    expect(offerFilters([])).toEqual(["all"])
  })
})

describe("codes and images from the server", () => {
  const id = "c".repeat(64)
  test("modules become a boolean matrix, bars pass through", () => {
    expect(moduleMatrix(["10", "01"])).toEqual([
      [true, false],
      [false, true],
    ])
    expect(moduleMatrix(undefined)).toEqual([])
    expect(drawn({ format: "code128", bars: [2, 1, 1] })).toEqual({ bars: [2, 1, 1] })
    expect(drawn({ format: "qr", modules: ["1"] })).toEqual({ modules: [[true]] })
    expect(drawn(undefined)).toEqual({})
    expect(drawn({ format: "qr" })).toEqual({})
  })
  test("tickets and orders with a linear code draw its QR in square slots", () => {
    expect(squareModules({ format: "ean13", bars: [1, 1], qr: ["01"] })).toEqual([[false, true]])
    expect(squareModules({ format: "qr", modules: ["1"], qr: ["0"] })).toEqual([[true]])
    expect(squareModules(undefined)).toEqual([])
  })
  test("every page of a list", async () => {
    const pages: Record<string, { items: ReturnType<typeof item>[]; next?: string }> = {
      "": { items: [item({ id: "wal_1" })], next: "p2" },
      p2: { items: [item({ id: "wal_2" })], next: "p3" },
      p3: { items: [item({ id: "wal_3" })] },
    }
    const all = await listAll(async (cursor) => pages[cursor ?? ""] ?? { items: [] })
    expect(all.items.map((i) => i.id)).toEqual(["wal_1", "wal_2", "wal_3"])
  })
  test("the card face draws only a chosen format", () => {
    const code = { format: "qr", modules: ["1"] }
    expect(faceCode({ codeFormat: "none", code })).toEqual({})
    expect(faceCode({ codeFormat: "qr", code })).toEqual({ modules: [[true]] })
    expect(isLinear("ean8")).toBe(true)
    expect(isLinear("datamatrix")).toBe(false)
    expect(isLinear("none")).toBe(false)
  })
  test("offer images and card logos come from /media", () => {
    expect(toOffer(item({ kind: "offer", data: { image: `asset:${id}` } }), new Set()).image).toBe(`/media/${id}`)
    expect(
      toOffer(item({ kind: "offer", data: { image: "https://example.com/x.png" } }), new Set()).image,
    ).toBeUndefined()
    expect(logoSrc(item({ data: { logo: `asset:${id}` } }))).toBe(`/media/${id}`)
    expect(logoSrc(item({}))).toBeUndefined()
    expect(
      toOffer(
        item({ kind: "offer", data: { image: `asset:${id}`, logo: `asset:${id}` }, sharpened: ["image"] }),
        new Set(),
      ).image,
    ).toBe(`/media/${id}?v=sharp`)
    expect(logoSrc(item({ data: { logo: `asset:${id}` }, sharpened: ["image"] }))).toBe(`/media/${id}`)
    expect(logoSrc(item({ data: { logo: `asset:${id}` }, sharpened: ["logo"] }))).toBe(`/media/${id}?v=sharp`)
    expect(toOffer(item({ kind: "offer", data: { details: "Long", note: "Short" } }), new Set()).details).toBe("Long")
  })
  test("the app's look: its icon under a logo, its colour under the agent's", () => {
    const icon = "b".repeat(64)
    const look = { icon: `asset:${icon}`, color: hex("0b6e4f"), from: "theme" as const }
    expect(logoSrc(item({ look }))).toBe(`/media/${icon}`)
    expect(iconSrc(item({ look }))).toBe(`/media/${icon}`)
    expect(logoSrc(item({ look, data: { logo: `asset:${id}` } }))).toBe(`/media/${id}`)
    expect(iconSrc(item({ look: { icon: "https://example.com/x.png" } }))).toBeUndefined()
    expect(paintOf(item({ look }))).toBe(hex("0b6e4f"))
    expect(paintOf(item({ look, color: "blue" }))).toBeUndefined()
    expect(paintOf(item({ look, color: hex("e30613") }))).toBe(hex("e30613"))
    expect(paintOf(item({ look, color: "nonsense" }))).toBe(hex("0b6e4f"))
    expect(paintOf(item({ look: { color: "url(x)" } }))).toBeUndefined()
    expect(toLoyaltyCard(item({ look })).paint).toBe(hex("0b6e4f"))
    expect(toLoyaltyCard(item({ look, color: "blue" }))).toMatchObject({ color: "blue", paint: undefined })
    expect(toOffer(item({ kind: "offer", look }), new Set()).paint).toBe(hex("0b6e4f"))
    expect(toOffer(item({ kind: "offer", look, data: { image: `asset:${id}` } }), new Set()).paint).toBeUndefined()
    expect(toOffer(item({ kind: "offer", look, data: { tone: "warn" } }), new Set()).paint).toBeUndefined()
    const offer = item({ kind: "offer", look })
    expect(toOffer(offer, new Set(), item({ look })).paint).toBe(hex("0b6e4f"))
    expect(toOffer(offer, new Set(), item({ look, color: hex("e30613") })).paint).toBe(hex("e30613"))
    expect(toOffer(offer, new Set(), item({ look, color: "blue" })).paint).toBeUndefined()
    expect(toOffer(item({ kind: "offer", look, color: hex("123456") }), new Set(), item({ color: "blue" })).paint).toBe(
      hex("123456"),
    )
  })
  test("offers across cards", () => {
    const cards = [
      item({ id: "wal_1", kind: "card" }),
      item({ id: "wal_2", kind: "card" }),
      item({ id: "wal_3", kind: "card" }),
    ]
    const offers = [
      item({ id: "wal_a", kind: "offer", parentId: "wal_2" }),
      item({ id: "wal_b", kind: "offer", parentId: "wal_1" }),
      item({ id: "wal_c", kind: "offer", parentId: "wal_1", status: "expired" }),
      item({ id: "wal_d", kind: "offer", parentId: "wal_9" }),
      item({ id: "wal_e", kind: "offer", parentId: "wal_2", status: "done" }),
    ]
    expect(offersByCard(cards, offers).map((g) => [g.card.id, g.offers.map((o) => o.id)])).toEqual([
      ["wal_1", ["wal_b"]],
      ["wal_2", ["wal_a"]],
    ])
    expect(liveOffer({ status: "done" })).toBe(true)
    expect(liveOffer({ status: "expired" })).toBe(false)
    expect(liveOffer({ status: "archived" })).toBe(false)
  })
  test("find new offers needs a card with a refresh action", () => {
    expect(canFindOffers(item({ kind: "card", actions: ["refresh"] }))).toBe(true)
    expect(canFindOffers(item({ kind: "card", actions: [] }))).toBe(false)
    expect(canFindOffers(item({ kind: "giftcard", actions: ["refresh"] }))).toBe(false)
    expect(canFindOffers(undefined)).toBe(false)
  })
})

describe("promo codes", () => {
  test("states from status and deadline", () => {
    const p = (over: Partial<WalletItem>) => toPromoCode(item({ kind: "promo", number: "BREAD20", ...over }), NOW)
    expect(p({ deadline: NOW_S + 5 * DAY }).state).toBe("active")
    expect(p({ deadline: NOW_S + 3600 }).state).toBe("expiring")
    expect(p({ deadline: NOW_S - 1 }).state).toBe("used")
    expect(p({ status: "done" }).state).toBe("used")
    expect(p({}).code).toBe("BREAD20")
    expect(toPromoCode(item({ kind: "promo", title: "SPRING" }), NOW).code).toBe("SPRING")
    expect(p({ color: "nope" }).color).toBe("slate")
  })
})

describe("orders, receipts, subscriptions", () => {
  test("locker and steps", () => {
    const o = item({
      kind: "order",
      deadline: NOW_S + 2 * DAY,
      data: { locker: "14", pickupDays: 3, steps: ["Ordered", "In locker"], step: 1 },
    })
    expect(orderLocker(o, NOW)).toEqual({ number: "14", daysLeft: 2, days: 3 })
    expect(orderLocker(item({ kind: "order" }), NOW)).toBeUndefined()
    expect(orderSteps(o)).toEqual([
      { id: "0", label: "Ordered" },
      { id: "1", label: "In locker" },
    ])
    expect(rowBadge(o, NOW)?.label).toBe("Locker")
    expect(rowDescription(o)).toContain("In locker")
  })
  test("return window only while it is open", () => {
    const r = item({ kind: "receipt", deadline: NOW_S + 8 * DAY, data: { returnDays: 30, warranty: "2 years" } })
    expect(returnWindow(r, NOW)).toEqual({ daysLeft: 8, days: 30 })
    expect(returnWindow({ ...r, status: "done" }, NOW)).toBeUndefined()
    expect(returnWindow({ ...r, deadline: NOW_S - 1 }, NOW)).toBeUndefined()
    expect(returnWindow({ ...r, data: {} }, NOW)).toBeUndefined()
    expect(rowBadge(r, NOW)).toEqual({ tone: "warn", label: "8 d to return" })
    expect(warranty(r)).toEqual({ value: "2 years", until: "" })
  })
  test("trial shows until kept", () => {
    const s = item({
      kind: "subscription",
      deadline: NOW_S + DAY,
      data: { trial: true, price: "€4.99", period: "month" },
    })
    expect(trialOf(s)?.priceAfter).toBe("€4.99 a month")
    expect(trialOf({ ...s, data: { ...s.data, trialKept: true } })).toBeUndefined()
    expect(rowBadge(s, NOW)?.label).toBe("Trial")
  })
  test("charges and the year count", () => {
    const tx = [
      { id: 2, at: NOW_S - 10 * DAY, what: "Charged", amount: "€9.99" },
      { id: 1, at: NOW_S - 400 * DAY, what: "Charged", amount: "€9.99" },
    ]
    expect(charges(tx)[0]).toMatchObject({ id: "2", what: "Charged", amount: "€9.99" })
    expect(chargesInYear(tx, NOW)).toBe(1)
  })
})

const sub = (price: string, over: Partial<WalletItem["data"]> = {}, status: WalletItem["status"] = "active") =>
  item({ kind: "subscription", status, data: { price, period: "month", ...over } })

describe("money", () => {
  test("parses common price shapes", () => {
    expect(parseMoney("€9.99")).toEqual({ value: 9.99, prefix: "€", suffix: "" })
    expect(parseMoney("9,99 €")).toEqual({ value: 9.99, prefix: "", suffix: "€" })
    expect(parseMoney("$1,240.50")).toEqual({ value: 1240.5, prefix: "$", suffix: "" })
    expect(parseMoney("1 240 kr")?.value).toBe(1240)
  })
  test("rejects hostile and odd input", () => {
    for (const s of [undefined, "", "free", "€", "1.2.3.4x5", "9" + "9".repeat(60), "€9.99 or €5", "1e9"])
      expect(parseMoney(s)).toBeUndefined()
  })
  test("monthly total sums active paid plans in one currency", () => {
    expect(monthlyTotal([sub("€9.99"), sub("€120.00", { period: "year" }), sub("€4.99", { trial: true })])).toBe(
      "€19.99",
    )
    expect(monthlyTotal([sub("€9.99"), sub("€5.00", {}, "archived")])).toBe("€9.99")
    expect(monthlyTotal([sub("€9.99"), sub("$5.00")])).toBe("")
    expect(monthlyTotal([])).toBe("")
  })
})

describe("actions", () => {
  test("money and final actions ask first, the rest run on click", () => {
    for (const a of ["checkout", "extend", "redeem", "topUp"] as const) expect(confirmKind(a)).toBe("money")
    for (const a of ["cancel", "cancelTrial", "return", "stop"] as const) expect(confirmKind(a)).toBe("final")
    for (const a of ["activate", "refresh", "track", "keepTrial", undefined] as const)
      expect(confirmKind(a)).toBeUndefined()
  })
  test("the ref shown is the one the server runs", () => {
    const it = item({ actionRef: "parkly#open", actionRefs: { topUp: "parkly#topUp" } })
    expect(actionRefOf(it, "topUp")).toBe("parkly#topUp")
    expect(actionRefOf(it, undefined)).toBe("parkly#open")
    expect(actionRefOf(it, "stop")).toBeUndefined()
    expect(actionRefOf(item({}), undefined)).toBeUndefined()
  })
  test("one key per item and action", () => {
    expect(actKey("wal_1", "topUp")).not.toBe(actKey("wal_1", "stop"))
    expect(actKey("wal_1", undefined)).not.toBe(actKey("wal_2", undefined))
  })
  test("a revealed code is dropped without touching the others", () => {
    const shown = { wal_1: "PIN-1", wal_2: "PIN-2" }
    expect(withoutReveal(shown, "wal_1")).toEqual({ wal_2: "PIN-2" })
    expect(shown).toEqual({ wal_1: "PIN-1", wal_2: "PIN-2" })
    expect(withoutReveal(shown, "wal_9")).toBe(shown)
  })
})

describe("printed number and code value", () => {
  const payload = "IKI|9440012345678|20261212T081500Z|5f3a9c1e7b2d4a60"

  test("the number is printed, the code value never", () => {
    const it = item({ kind: "card", number: "9440012345678", codeValue: payload })
    expect(printedNumber(it)).toBe("9440012345678")
    expect(toLoyaltyCard(it).number).toBe("9440012345678")
  })

  test("a long payload kept in the number is not printed", () => {
    const it = item({ kind: "card", number: payload })
    expect(printedNumber(it)).toBeUndefined()
    expect(toLoyaltyCard(it).number).toBeUndefined()
    expect(hasCode(it)).toBe(true)
  })

  test("a code value alone still has a code to show", () => {
    expect(hasCode(item({ codeValue: payload }))).toBe(true)
    expect(hasCode(item({}))).toBe(false)
    expect(offerKind(item({ kind: "offer", codeValue: "X1", codeFormat: "qr" }))).toBe("code")
  })

  test("an offer prints its number only when it is short", () => {
    expect(toOffer(item({ kind: "offer", codeValue: "X1", codeFormat: "qr" }), new Set()).code).toBeUndefined()
    expect(toOffer(item({ kind: "offer", number: "SAVE10" }), new Set()).code).toBe("SAVE10")
    expect(toOffer(item({ kind: "offer", number: payload }), new Set()).code).toBeUndefined()
  })

  test("a card row shows the balance's money value", () => {
    const it = item({ kind: "card", app: "IKI", balance: "335", unit: "points", balanceValue: "€3.35" })
    expect(rowDescription(it)).toBe("IKI · 335 points · €3.35")
    expect(rowDescription(item({ kind: "card", app: "IKI", balanceValue: "€3.35" }))).toBe("IKI")
  })
})
