import { expect, test } from "bun:test"
import { LOST_MS, restartPhase } from "./restart"

test("Popcan is back when another start answers, and lost after ten minutes", () => {
  expect(restartPhase(undefined, 5, 0)).toBe("calm")
  expect(restartPhase({ from: 5, at: 0 }, 5, 1000)).toBe("restarting")
  expect(restartPhase({ from: 5, at: 0 }, undefined, 1000)).toBe("restarting")
  expect(restartPhase({ from: 5, at: 0 }, 5, LOST_MS)).toBe("lost")
  expect(restartPhase({ from: 5, at: 0 }, 6, LOST_MS * 2)).toBe("back")
})
