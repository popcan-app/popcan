import { expect, test } from "bun:test"
import { readdirSync, readFileSync } from "node:fs"
import { join } from "node:path"
import { blockedBy, keyBytes } from "./push"

const IPHONE = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Safari/604.1"
const IPAD = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Version/18.0 Safari/605.1.15"

function place({
  agent = "Chrome/140",
  secure = true,
  push = true,
  home = false,
  touch = 0,
  right = "default",
}: { agent?: string; secure?: boolean; push?: boolean; home?: boolean; touch?: number; right?: string } = {}) {
  return {
    isSecureContext: secure,
    navigator: { userAgent: agent, maxTouchPoints: touch, serviceWorker: {} },
    matchMedia: () => ({ matches: home }),
    ...(push && { PushManager: {}, Notification: { permission: right } }),
  } as unknown as Parameters<typeof blockedBy>[0]
}

test("what stands in the way is named", () => {
  expect(blockedBy(place())).toBeUndefined()
  expect(blockedBy(place({ secure: false, agent: IPHONE, push: false }))).toBe("insecure")
  expect(blockedBy(place({ agent: IPHONE, push: false }))).toBe("homeScreen")
  expect(blockedBy(place({ agent: IPAD, push: false, touch: 5 }))).toBe("homeScreen")
  expect(blockedBy(place({ agent: IPHONE, push: false, home: true }))).toBe("unsupported")
  expect(blockedBy(place({ agent: IPHONE, home: true }))).toBeUndefined()
  expect(blockedBy(place({ push: false }))).toBe("unsupported")
  expect(blockedBy(place({ right: "denied" }))).toBe("denied")
})

test("the key is read from the letters the server writes", () => {
  expect([...keyBytes("-_-_AQ")]).toEqual([251, 255, 191, 1])
})

test("the pictures the manifest and the worker name are there", () => {
  const dir = join(import.meta.dir, "../../public")
  const files = readdirSync(dir)
  const { icons } = JSON.parse(readFileSync(join(dir, "manifest.webmanifest"), "utf8")) as { icons: { src: string }[] }
  const worker = readFileSync(join(import.meta.dir, "../push/worker.ts"), "utf8")
  const page = readFileSync(join(import.meta.dir, "../../index.html"), "utf8")
  const named = [...icons.map((i) => i.src), ...(worker + page).matchAll(/"(\/[a-z0-9-]+\.png)"/g)].map((m) =>
    typeof m === "string" ? m : (m[1] ?? ""),
  )
  expect(named.length).toBeGreaterThan(5)
  expect(named.filter((n) => !files.includes(n.slice(1)))).toEqual([])
})
