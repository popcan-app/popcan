import { expect, test } from "bun:test"
import { artifactUrl } from "./artifacts"

test("artifact urls never leave the skill", () => {
  expect(artifactUrl("weather", "last-run")).toBe("/api/v1/skills/weather/artifacts/last-run")
  expect(artifactUrl("../x", "a/../b?c#d")).toBe("/api/v1/skills/..%2Fx/artifacts/a%2F..%2Fb%3Fc%23d")
})
