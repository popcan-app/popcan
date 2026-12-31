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
  user: "popcan",
  certificate: "ab".repeat(32),
  plain: false,
  steps: [
    { step: "sign-in", state: "done" },
    { step: "numbers", state: "done" },
    { step: "sms", state: "done" },
    { step: "phone", state: "open" },
    { step: "calls", state: "open" },
  ],
  numbers: [boxNumber()],
  confirm: { on: true, way: "phone", hasCode: false },
  ...more,
})

type Fault = NonNullable<NumbersBoxStep["fault"]>

/** A FRITZ!Box behind the operations of Numbers, in memory. Somebody presses a button when a test calls `press`. */
export function boxServer(start: NumbersBox = newBox()) {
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
  const answers = (run?: (body: unknown) => void): Route => {
    return (body) => {
      if (refused) return new Refusal(409, { ...refused, detail: "the box did not do this" })
      run?.(body)
      return box
    }
  }
  const routes: Record<string, Route> = {
    "POST /numbers/boxes": answers((body) => {
      const { name, address, user } = body as NumbersBoxInput
      box = { ...box, name: name ?? box.name, address, user }
    }),
    [`GET /numbers/boxes/${box.id}`]: () => box,
    [`PUT /numbers/boxes/${box.id}`]: answers((body) => {
      const { name, address, user, certificate } = body as NumbersBoxChange
      box = { ...box, name: name ?? box.name, address: address ?? box.address, user: user ?? box.user }
      if (certificate) box = { ...box, certificate, offered: undefined }
    }),
    [`POST /numbers/boxes/${box.id}/refresh`]: answers(),
    [`POST /numbers/boxes/${box.id}/phone`]: answers((body) => {
      const { number, full } = body as NumbersBoxPhoneInput
      const until = seconds() + PRESS_SECONDS
      box = {
        ...box,
        numbers: box.numbers.map((n) =>
          n.number === number ? { ...n, full: n.full ?? full, line: n.line ?? "tl_new", phone: "making" } : n,
        ),
        confirm: { ...box.confirm, pressBy: until },
      }
      step("phone", { state: "waiting", until })
    }),
    [`POST /numbers/boxes/${box.id}/phone/stop`]: answers(() => fail("confirm-expired")),
    [`PUT /numbers/boxes/${box.id}/confirm`]: answers((body) => {
      const { way, secret } = body as NumbersBoxConfirmInput
      box = { ...box, confirm: { ...box.confirm, way, hasCode: box.confirm.hasCode || Boolean(secret) } }
    }),
  }
  const fail = (fault: Fault, until?: number) => {
    phone("making", "none")
    ended()
    step("phone", { state: "failed", fault, until })
  }
  return {
    routes,
    step,
    /** The telephone is not made. */
    fail,
    /** Somebody presses a button; the telephone signs in, or it does not. */
    press: (calls: Omit<NumbersBoxStep, "step"> = { state: "done" }) => {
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
