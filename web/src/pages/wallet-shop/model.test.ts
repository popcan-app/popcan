import { expect, test } from "bun:test"
import type { WalletOffer } from "../../api/api.gen"
import { toCoupon, toTile, type Around } from "./model"

const around: Around = { categories: [], running: new Set(), now: 1_798_700_000 }
const offer = (over: Partial<WalletOffer>): WalletOffer => ({
  id: "wal_1",
  title: "Winter draw",
  type: "product",
  status: "active",
  deadline: 1_801_400_000,
  ...over,
})

test("a prize draw says when it is drawn, other offers until when they last", () => {
  expect(toCoupon(offer({ type: "ticket" }), around).until).toStartWith("drawn on ")
  expect(toTile(offer({}), around).until).toStartWith("until ")
})

test("a picture from another address never gets into a tile", () => {
  const tile = toTile(
    offer({ image: "https://images.greenleaf.example/a.png", color: "url(https://x.example)" }),
    around,
  )
  expect(tile.image).toBeUndefined()
  expect(tile.paint).toBeUndefined()
})
