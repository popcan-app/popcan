import type {
  NumbersAccount,
  NumbersBox,
  NumbersBoxChange,
  NumbersBoxInput,
  NumbersBoxNumber,
  NumbersBoxStep,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"

export type BoxFault = NonNullable<NumbersBoxStep["fault"]>

/** The part of a text's key each fault has. */
export const faultWords = {
  address: "address",
  away: "away",
  certificate: "certificate",
  "apps-off": "appsOff",
  auth: "auth",
  "sign-in-blocked": "signInBlocked",
  rights: "rights",
  old: "old",
  box: "box",
  refused: "refused",
  input: "input",
  "no-sms": "noSms",
  "phones-full": "phonesFull",
  "confirm-off": "confirmOff",
  "confirm-nobody": "confirmNobody",
  "confirm-busy": "confirmBusy",
  "confirm-expired": "confirmExpired",
  "confirm-held": "confirmHeld",
  "confirm-blocked": "confirmBlocked",
  sip: "sip",
  secret: "secret",
  number: "number",
  "phone-gone": "phoneGone",
  "users-full": "usersFull",
  "user-name": "userName",
  clock: "clock",
  codes: "codes",
  owner: "owner",
} as const satisfies Record<BoxFault, string>

const isFault = (code: string): code is BoxFault => Object.hasOwn(faultWords, code)

/** Why the box, and not the server, refused a request. */
export function faultOf(e: unknown): BoxFault | undefined {
  const code = codeOf(e)
  return code !== undefined && isFault(code) ? code : undefined
}

export type Remedy = "certificate" | "sign-in" | "again"

export function remedyOf(fault: BoxFault): Remedy {
  if (fault === "certificate") return "certificate"
  return fault === "auth" ||
    fault === "owner" ||
    fault === "address" ||
    fault === "secret" ||
    fault === "sign-in-blocked"
    ? "sign-in"
    : "again"
}

export const FACTORY_ADDRESS = "192.168.178.1"

export interface BoxForm {
  name: string
  address: string
  user: string
  password: string
  /** The user is one the owner made for Popcan, so its password is kept. */
  keep: boolean
}

/** The setup of Popcan's own user did not come to its end, so nothing works before the password is entered again. */
export const isUnfinished = (box: NumbersBox) => box.own && stepOf(box, "user")?.state === "failed"

export function boxForm(box: Pick<NumbersBox, "name" | "address" | "user"> | undefined, name: string): BoxForm {
  return { name: box?.name ?? name, address: box?.address ?? FACTORY_ADDRESS, user: "", password: "", keep: false }
}

/** named says that the box does not tell who its owner is, so that one has to be typed. */
export function boxProblem(
  f: BoxForm,
  box: NumbersBox | undefined,
  named = false,
): "address" | "user" | "password" | "name" | undefined {
  const needed = !box || isUnfinished(box) || (f.keep && box.own)
  if (!f.address.trim()) return "address"
  if (!f.user.trim() && (f.keep || (named && f.password))) return "user"
  if (needed && !f.password) return "password"
  return f.name.trim() ? undefined : "name"
}

export function boxInput(f: BoxForm): NumbersBoxInput {
  const user = f.user.trim()
  return {
    name: f.name.trim(),
    address: f.address.trim(),
    ...(user && { user }),
    password: f.password,
    ...(f.keep && { keep: true }),
  }
}

/** Only what was changed: a new address makes Popcan look at the certificate again. */
export function boxChange(f: BoxForm, box: NumbersBox): NumbersBoxChange {
  const { name, address, user, password } = boxInput(f)
  const signs = password !== "" || (f.keep && user !== box.user)
  return {
    ...(name !== box.name && { name }),
    ...(address !== box.address && { address }),
    ...(signs && user && { user }),
    ...(password && { password }),
    ...(signs && f.keep && { keep: true }),
  }
}

export const isBox = (a: Pick<NumbersAccount, "provider">) => a.provider === "fritzbox"

export const stepOf = (box: NumbersBox, step: NumbersBoxStep["step"]) => box.steps.find((s) => s.step === step)

/** Something goes on at the box, so its state is worth reading again soon. */
export const isWorking = (box: NumbersBox) => box.steps.some((s) => s.state === "running" || s.state === "waiting")

/** Popcan goes on trying to sign its telephone in, so this may end by itself. */
export const isTrying = (box: NumbersBox) => box.steps.some((s) => s.state === "failed" && s.fault === "sip")

export const numberName = (n: Pick<NumbersBoxNumber, "full" | "number">) => n.full ?? n.number

export const fullNumber = (s: string): string | undefined => {
  const n = s.trim()
  return /^\+[1-9][0-9\s().-]{5,30}$/.test(n) ? n.replaceAll(/[^+0-9]/g, "") : undefined
}

export type BoxState =
  | { is: "failed"; fault: BoxFault; until?: number; step?: NumbersBoxStep["step"] }
  | { is: "waiting"; until?: number }
  | { is: "running" }
  | { is: "ok" }

export function boxState(box: NumbersBox): BoxState {
  if (box.offered) return { is: "failed", fault: "certificate" }
  const waiting = box.steps.find((s) => s.state === "waiting")
  if (waiting) return { is: "waiting", until: box.confirm.pressBy ?? waiting.until }
  if (isWorking(box)) return { is: "running" }
  const failed = box.steps.find((s) => s.state === "failed")
  return failed ? { is: "failed", fault: failed.fault ?? "box", until: failed.until, step: failed.step } : { is: "ok" }
}

export type Stage =
  | { at: "failed"; fault: BoxFault; until?: number; asks: "sign-in" | "user" | "press" | "calls" }
  | { at: "none" | "choose" }
  | { at: "asking" }
  | { at: "press"; again: boolean }
  | { at: "signing" | "go" | "done"; number: NumbersBoxNumber }

/** Where the setup of a box stands. seen says that the owner has read why the telephone was not made and goes on. */
export function stageOf(box: NumbersBox, picked: string | undefined, seen: boolean): Stage {
  if (box.offered) return { at: "failed", fault: "certificate", asks: "sign-in" }
  const early = [stepOf(box, "sign-in"), stepOf(box, "numbers")].find((s) => s?.state === "failed")
  if (early) return { at: "failed", fault: early.fault ?? "box", until: early.until, asks: "sign-in" }
  const user = stepOf(box, "user")
  const phone = stepOf(box, "phone")
  if (user?.state === "waiting") return { at: "press", again: false }
  if (user?.state === "running") return { at: "asking" }
  if (user?.state === "failed" && (box.own || !seen))
    return { at: "failed", fault: user.fault ?? "box", until: user.until, asks: "user" }
  if (box.numbers.some((n) => n.phone === "making"))
    return phone?.state === "waiting" ? { at: "press", again: box.own } : { at: "asking" }
  if (box.numbers.length === 0) return { at: "none" }
  const number =
    box.numbers.find((n) => n.number === picked) ??
    (box.numbers.length === 1 ? box.numbers[0] : undefined) ??
    (picked === undefined ? box.numbers.find((n) => n.phone === "ready") : undefined)
  if (!number && !(phone?.state === "failed" && !seen)) return { at: "choose" }
  if (number?.phone === "ready") {
    const calls = stepOf(box, "calls")
    if (calls?.state === "running") return { at: "signing", number }
    if (calls?.state === "done") return { at: "done", number }
    return { at: "failed", fault: calls?.fault ?? "sip", until: calls?.until, asks: "calls" }
  }
  if (phone?.state === "failed" && !seen)
    return { at: "failed", fault: phone.fault ?? "box", until: phone.until, asks: "press" }
  return number ? { at: "go", number } : { at: "choose" }
}

const PART = 70
const MARK = "1/2 ".length

export const MAX_PARTS = 4

const JOINER = "\u200d"
const joined = (before: string, char: string) =>
  before === JOINER || char === JOINER || /^[\p{M}\u{1f3fb}-\u{1f3ff}]$/u.test(char)

/** How many SMS a text becomes on the box, cut and marked with their place as the server does it. */
export function smsParts(text: string): number {
  if (text.length <= PART) return text ? 1 : 0
  const most = PART - MARK
  let parts = 0
  let rest = text
  while (rest) {
    let units = 0
    let end = rest.length
    let space = 0
    let whole = 0
    let before = ""
    for (const char of rest) {
      const at = units
      if (at > 0 && !joined(before, char)) whole = at
      units += char.length
      if (units > most) {
        end = space || whole || at
        break
      }
      if (/\s/.test(char) && units > most / 2) space = units
      before = char
    }
    parts++
    rest = rest.slice(end)
  }
  return parts
}
