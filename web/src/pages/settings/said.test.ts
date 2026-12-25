import { expect, test } from "bun:test"
import { browserName, saidWhen } from "./said"

test("a browser has the name people know", () => {
  const mac = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko)"
  expect(browserName(`${mac} Chrome/140.0 Safari/537.36`)).toBe("Chrome on macOS")
  expect(browserName(`${mac} Chrome/140.0 Safari/537.36 Edg/140.0`)).toBe("Edge on macOS")
  expect(
    browserName("Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) Version/19.0 Mobile/15E148 Safari/604.1"),
  ).toBe("Safari on iPhone")
  expect(browserName("Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")).toBe("Firefox on Linux")
  expect(browserName("curl/8.9.1")).toBe("curl/8.9.1")
  expect(browserName("")).toBe("Unknown browser")
})

const at = (day: number, hour: number) => new Date(2026, 11, day, hour, 3).getTime() / 1000

test("a moment of today or yesterday carries its time", () => {
  const now = new Date(2026, 11, 5, 15, 0).getTime()
  expect(saidWhen(at(5, 14), now)).toBe("today, 14:03")
  expect(saidWhen(at(4, 9), now)).toBe("yesterday, 09:03")
  expect(saidWhen(at(2, 9), now)).not.toContain(":")
})
