import { expect, test } from "bun:test"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import spec from "../../api/openapi.json"
import { boxNumber, newBox } from "../../testing/boxes"
import {
  boxChange,
  boxForm,
  boxProblem,
  boxState,
  faultOf,
  faultWords,
  fullNumber,
  isWorking,
  smsParts,
  stageOf,
} from "./box-model"
import { accountState } from "./numbers-model"

const steps = (...more: ReturnType<typeof newBox>["steps"]) =>
  newBox().steps.map((s) => more.find((m) => m.step === s.step) ?? s)

test("every fault of the server has a sentence and what to do", () => {
  const faults = spec.components.schemas.NumbersBoxStep.properties.fault.enum
  expect(Object.keys(faultWords).toSorted()).toEqual(faults.toSorted())
  for (const f of Object.values(faultWords)) {
    expect(t(`numbers.box.fault.${f}.short`)).not.toContain("numbers.box")
    expect(t(`numbers.box.fault.${f}.next`)).not.toContain("numbers.box")
  }
})

test("a fault is read from the code of a refusal", () => {
  expect(faultOf(new ApiError(409, "", [], { code: "apps-off" }))).toBe("apps-off")
  expect(faultOf(new ApiError(409, "", [], { code: "exists" }))).toBeUndefined()
  expect(faultOf(new Error("away"))).toBeUndefined()
})

test("the form suggests the factory address and sends only what changed", () => {
  const f = boxForm(undefined, "FRITZ!Box")
  expect(f.address).toBe("192.168.178.1")
  expect(boxProblem(f, undefined)).toBe("password")
  expect(boxProblem({ ...f, password: "x" }, undefined)).toBeUndefined()
  expect(boxProblem({ ...f, password: "x" }, undefined, true)).toBe("user")
  expect(boxProblem({ ...f, password: "x", keep: true }, undefined)).toBe("user")
  expect(boxProblem({ ...f, address: " " }, undefined)).toBe("address")
  const box = newBox()
  const same = boxForm(box, "")
  expect(boxProblem(same, box)).toBeUndefined()
  expect(boxProblem(same, newBox({ steps: steps({ step: "user", state: "failed", fault: "owner" }) }))).toBe("password")
  expect(boxChange(same, box)).toEqual({})
  expect(boxChange({ ...same, address: " fritz.box ", password: "x" }, box)).toEqual({
    address: "fritz.box",
    password: "x",
  })
  expect(boxChange({ ...same, keep: true, user: "guest", password: "x" }, box)).toEqual({
    user: "guest",
    password: "x",
    keep: true,
  })
})

test("a number needs its country", () => {
  expect(fullNumber(" +370 600 00000 ")).toBe("+37060000000")
  for (const bad of ["", "060000000", "+0600000000", "+37", "+370a0000000"]) expect(fullNumber(bad)).toBeUndefined()
})

test("the setup goes from the choice over the press to the end", () => {
  const two = [boxNumber(), boxNumber({ number: "030", full: undefined, sim: false, line: undefined })]
  expect(stageOf(newBox({ numbers: [] }), undefined, false).at).toBe("none")
  expect(stageOf(newBox({ numbers: two }), undefined, false).at).toBe("choose")
  expect(stageOf(newBox({ numbers: two }), "030", false)).toMatchObject({ at: "go", number: { number: "030" } })
  expect(stageOf(newBox(), undefined, false).at).toBe("go")
  const making = [boxNumber({ phone: "making" })]
  const running = steps({ step: "phone", state: "running" })
  expect(stageOf(newBox({ numbers: making, steps: running }), undefined, false).at).toBe("asking")
  const waiting = steps({ step: "phone", state: "waiting" })
  expect(stageOf(newBox({ numbers: making, steps: waiting }), undefined, false).at).toBe("press")
  const ready = [boxNumber({ phone: "ready" })]
  for (const [state, at] of [
    ["running", "signing"],
    ["done", "done"],
    ["failed", "failed"],
    ["open", "failed"],
  ] as const)
    expect(stageOf(newBox({ numbers: ready, steps: steps({ step: "calls", state }) }), undefined, true).at).toBe(at)
})

test("a telephone that was not made stops the setup until the owner goes on", () => {
  const box = newBox({ steps: steps({ step: "phone", state: "failed", fault: "confirm-expired" }) })
  expect(stageOf(box, undefined, false)).toMatchObject({ at: "failed", fault: "confirm-expired", asks: "press" })
  expect(stageOf(box, undefined, true).at).toBe("go")
})

test("another certificate comes before everything else", () => {
  const box = newBox({ offered: "cd".repeat(32), steps: steps({ step: "sign-in", state: "failed", fault: "away" }) })
  expect(boxState(box)).toEqual({ is: "failed", fault: "certificate" })
  expect(stageOf(box, undefined, true)).toMatchObject({ at: "failed", fault: "certificate" })
})

test("only a box that is at work is read again soon", () => {
  expect(isWorking(newBox())).toBe(false)
  expect(isWorking(newBox({ steps: steps({ step: "calls", state: "running" }) }))).toBe(true)
  expect(boxState(newBox({ steps: steps({ step: "phone", state: "waiting", until: 5 }) }))).toEqual({
    is: "waiting",
    until: 5,
  })
})

test("a box is an account with troubles of its own", () => {
  const a = { provider: "fritzbox", checkedAt: 1 } as Parameters<typeof accountState>[0]
  expect(accountState(a, undefined)).toEqual({ link: "on" })
  expect(accountState({ ...a, error: "connect" }, undefined)).toEqual({ link: "failed", trouble: "boxConnect" })
})

test("a text is cut into SMS as the server cuts it", () => {
  expect(smsParts("")).toBe(0)
  expect(smsParts("a".repeat(70))).toBe(1)
  expect(smsParts("a".repeat(71))).toBe(2)
  expect(smsParts("a".repeat(264))).toBe(4)
  expect(smsParts("a".repeat(265))).toBe(5)
  expect(smsParts("👍🏽".repeat(33))).toBe(3)
  expect(smsParts("😀".repeat(35))).toBe(1)
  expect(smsParts("😀".repeat(36))).toBe(2)
  const words = `${"a".repeat(40)} `.repeat(3).trim()
  expect(smsParts(words)).toBe(3)
})
