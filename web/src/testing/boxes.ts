import type {
  NumbersBox,
  NumbersBoxChange,
  NumbersBoxConfirmInput,
  NumbersBoxInput,
  NumbersBoxNumber,
  NumbersBoxPhoneInput,
  NumbersBoxStep,
} from "../api/api.gen"
import { Refusal, type Route } from "./server"

export const PRESS_SECONDS = 120
export const seconds = () => Math.floor(Date.now() / 1000)

export const boxNumber = (more: Partial<NumbersBoxNumber> = {}): NumbersBoxNumber => ({
  number: "+37060000000",
  full: "+37060000000",
  sim: true,
  line: "tl_box",
  phone: "none",
  ...more,
})

export const newBox = (more: Partial<NumbersBox> = {}): NumbersBox => ({
  id: "ta_box",
  name: "FRITZ!Box",
  address: "192.168.178.1",
  user: "popcan_abcdefgh",
  own: true,
  certificate: "ab".repeat(32),
  plain: false,
  steps: [
    { step: "sign-in", state: "done" },
    { step: "user", state: "done" },
    { step: "numbers", state: "done" },
    { step: "sms", state: "done" },
    { step: "phone", state: "open" },
    { step: "calls", state: "open" },
  ],
  numbers: [boxNumber()],
  confirm: { on: true, way: "code", hasCode: true },
  ...more,
})

type Fault = NonNullable<NumbersBoxStep["fault"]>

/** A FRITZ!Box behind the operations of Numbers, in memory. Somebody presses a button when a test calls `press`. */
export function boxServer(start: NumbersBox = newBox()) {
  /** The telephony wants a press of its own. */
  let apart = false
  let box = start
  let refused: { code: string } | undefined
  const step = (name: NumbersBoxStep["step"], next: Omit<NumbersBoxStep, "step">) => {
    box = { ...box, steps: box.steps.map((s) => (s.step === name ? { step: name, ...next } : s)) }
  }
  const phone = (from: NumbersBoxNumber["phone"], to: NumbersBoxNumber["phone"]) => {
    box = { ...box, numbers: box.numbers.map((n) => (n.phone === from ? { ...n, phone: to } : n)) }
  }
  const ended = () => {
    box = { ...box, confirm: { ...box.confirm, pressBy: undefined } }
  }
  const wait = (name: "user" | "phone") => {
    const until = seconds() + PRESS_SECONDS
    box = { ...box, confirm: { ...box.confirm, pressBy: until } }
    step(name, { state: "waiting", until })
  }
  const stateOf = (name: NumbersBoxStep["step"]) => box.steps.find((s) => s.step === name)?.state
  const making = (number: string, full?: string) => {
    box = {
      ...box,
      numbers: box.numbers.map((n) =>
        n.number === number ? { ...n, full: n.full ?? full, line: n.line ?? "tl_new", phone: "making" } : n,
      ),
    }
  }
  const answers = (run?: (body: unknown) => void): Route => {
    return (body) => {
      if (refused) return new Refusal(409, { ...refused, detail: "the box did not do this" })
      run?.(body)
      return box
    }
  }
  const routes: Record<string, Route> = {
    "POST /numbers/boxes": answers((body) => {
      const { name, address, user, keep = false } = body as NumbersBoxInput
      box = { ...box, name: name ?? box.name, address, user: keep ? (user ?? "") : box.user, own: !keep }
      if (!keep) wait("user")
    }),
    [`GET /numbers/boxes/${box.id}`]: () => box,
    [`PUT /numbers/boxes/${box.id}`]: answers((body) => {
      const { name, address, user, password, keep, certificate } = body as NumbersBoxChange
      box = { ...box, name: name ?? box.name, address: address ?? box.address }
      if (keep) {
        box = { ...box, user: user ?? box.user, own: false, confirm: { on: true, way: "phone", hasCode: false } }
        step("user", { state: "open" })
      } else if (password) wait("user")
      if (certificate) box = { ...box, certificate, offered: undefined }
    }),
    [`POST /numbers/boxes/${box.id}/refresh`]: answers(),
    [`POST /numbers/boxes/${box.id}/phone`]: answers((body) => {
      const { number, full } = body as NumbersBoxPhoneInput
      making(number, full)
      wait("phone")
    }),
    [`POST /numbers/boxes/${box.id}/phone/stop`]: answers(() => fail("confirm-expired")),
    [`PUT /numbers/boxes/${box.id}/confirm`]: answers((body) => {
      const { way, secret } = body as NumbersBoxConfirmInput
      box = { ...box, confirm: { ...box.confirm, way, hasCode: box.confirm.hasCode || Boolean(secret) } }
    }),
  }
  const fail = (fault: Fault, until?: number) => {
    phone("making", "none")
    const at = stateOf("user") === "waiting" ? "user" : "phone"
    ended()
    step(at, { state: "failed", fault, until })
  }
  return {
    routes,
    step,
    /** What waits for a press is not made. */
    fail,
    /** From now on the telephone needs a second press. */
    twoPresses: () => {
      apart = true
    },
    /** Somebody presses a button: Popcan has its user, and the telephone signs in, or it does not. */
    press: (calls: Omit<NumbersBoxStep, "step"> = { state: "done" }) => {
      if (stateOf("user") === "waiting") {
        box = { ...box, own: true, confirm: { on: true, way: "code", hasCode: true } }
        step("user", { state: "done" })
        const first = box.numbers.find((n) => n.sim)
        if (!first || first.phone === "ready") return
        making(first.number)
        if (apart) {
          wait("phone")
          return
        }
      }
      phone("making", "ready")
      ended()
      step("phone", { state: "done" })
      step("calls", calls)
    },
    change: (more: Partial<NumbersBox>) => {
      box = { ...box, ...more }
    },
    /** Every request that changes something is refused with this code, until it is taken back. */
    refuse: (code: string | undefined) => {
      refused = code === undefined ? undefined : { code }
    },
  }
}
