import { expect, test } from "bun:test"
import { MAX_PICTURE } from "../api/page-capture"
import { fitWithin, MAX_SIDE, type PictureTools, type Pixels, shrinkPicture } from "./shrink-picture"

test("a picture is scaled down to the server's longest side", () => {
  expect(fitWithin(5712, 4284)).toEqual({ width: 4096, height: 3072 })
  expect(fitWithin(3000, 8000)).toEqual({ width: 1536, height: 4096 })
  expect(fitWithin(800, 600)).toEqual({ width: 800, height: 600 })
  expect(fitWithin(100000, 1)).toEqual({ width: 4096, height: 1 })
})

function tools(width: number, height: number, sizes: number[] = [1000]) {
  const drawn: { width: number; height: number; quality: number }[] = []
  let closed = 0
  const t: PictureTools<Pixels> = {
    decode: async () => ({
      width,
      height,
      close: () => {
        closed++
      },
    }),
    encode: async (_, w, h, quality) => {
      drawn.push({ width: w, height: h, quality })
      return new Blob([new Uint8Array(sizes[drawn.length - 1] ?? 1)], { type: "image/jpeg" })
    },
  }
  return { t, drawn, closed: () => closed }
}

const file = (size: number, type: string) => new Blob([new Uint8Array(size)], { type })

test("a picture the server takes goes as it is", async () => {
  const pic = file(2000, "image/jpeg")
  const { t, drawn, closed } = tools(4000, 3000)
  expect(await shrinkPicture(pic, t)).toBe(pic)
  expect(drawn).toEqual([])
  expect(closed()).toBe(1)
})

test("a large phone photo is drawn again within the server's limits", async () => {
  const { t, drawn } = tools(5712, 4284)
  const out = await shrinkPicture(file(9 << 20, "image/jpeg"), t)
  expect(out.type).toBe("image/jpeg")
  expect(drawn).toEqual([{ width: MAX_SIDE, height: 3072, quality: 0.9 }])
})

test("a picture the server does not read is drawn again as a JPEG", async () => {
  const { t, drawn } = tools(1200, 900)
  expect((await shrinkPicture(file(500, "image/heic"), t)).type).toBe("image/jpeg")
  expect(drawn).toEqual([{ width: 1200, height: 900, quality: 0.9 }])
})

test("the quality goes down until it fits, and a picture that never fits goes as it is", async () => {
  const { t, drawn } = tools(4096, 4096, [MAX_PICTURE + 1, MAX_PICTURE + 1, 10])
  expect((await shrinkPicture(file(MAX_PICTURE + 5, "image/png"), t)).size).toBe(10)
  expect(drawn.map((d) => d.quality)).toEqual([0.9, 0.8, 0.7])
  const big = file(MAX_PICTURE + 5, "image/png")
  expect(await shrinkPicture(big, tools(4096, 4096, Array(4).fill(MAX_PICTURE + 1)).t)).toBe(big)
})

test("a file the browser cannot read goes as it is", async () => {
  const pic = file(10, "text/html")
  expect(await shrinkPicture(pic, { decode: async () => undefined, encode: async () => undefined })).toBe(pic)
})
