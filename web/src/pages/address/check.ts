import { useEffect, useEffectEvent, useRef, useSyncExternalStore } from "react"
import { addressCheck, addressCheckResult } from "../../api/api.gen"
import { attempt } from "../../lib/act"
import { sayHello, type AddressKind } from "./address-model"

const WAIT = 8_000
// The server keeps 16 checks at a time.
const AT_ONCE = 8
const listeners = new Set<() => void>()
let running = 0

function change(by: number) {
  running += by
  for (const l of listeners) l()
}

type Checked = AddressKind | { app: string }

async function checkOne(what: Checked) {
  const { ticket, url } = await addressCheck(typeof what === "string" ? { kind: what } : { kind: "app", app: what.app })
  await sayHello(() => new WebSocket(url), WAIT)
  await addressCheckResult({ ticket })
}

async function checkAll(kinds: readonly Checked[]) {
  for (let i = 0; i < kinds.length; i += AT_ONCE) await Promise.all(kinds.slice(i, i + AT_ONCE).map(checkOne))
}

/** Opens every saved address from this browser. The server keeps what arrived. */
export function startCheck(kinds: readonly Checked[]): void {
  change(1)
  void attempt(() => checkAll(kinds)).then(() => change(-1))
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => {
    listeners.delete(l)
  }
}

export function useChecking(onDone: () => void): boolean {
  const busy = useSyncExternalStore(subscribe, () => running > 0)
  const was = useRef(busy)
  const done = useEffectEvent(onDone)
  useEffect(() => {
    if (was.current && !busy) done()
    was.current = busy
  }, [busy])
  return busy
}
