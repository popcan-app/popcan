import { speechPlace, speechPlaceUsed } from "../../api/api.gen"
import { wsUrl } from "../../api/request"
import type { Browser } from "./choose"
import { Device } from "./device"
import { browserFiles, Files } from "./files"
import { makeHearing } from "./hearing"
import { isHearing, lineFree } from "./busy"
import { browserStorage, dayOf, Memory } from "./memory"
import type { Connect } from "./socket-engine"
import { realClock, type Hearing } from "./types"
import { FILES_PATH, LISTEN_PATH } from "./wire"
import type { FromWorker, Spawn } from "./worker-engine"

const LOW_BATTERY = 0.2

interface More {
  userAgentData?: { mobile?: boolean }
  connection?: { saveData?: boolean }
  getBattery?: () => Promise<{ charging: boolean; level: number }>
}

const HANDSET = /Android|iPhone|iPad|iPod|Mobile/
const VERSION = /(?:Edg|OPR|Firefox|Chrome|Version)\/\d+/

export function isHandset(agent: string, touches: number, mobile?: boolean): boolean {
  return mobile === true || HANDSET.test(agent) || (agent.includes("Macintosh") && touches > 1)
}

export const versionOf = (agent: string): string => VERSION.exec(agent)?.[0] ?? agent.slice(0, 100)

async function look(): Promise<Browser> {
  const nav = navigator as Navigator & More
  const battery = await nav.getBattery?.().catch(() => undefined)
  return {
    able:
      window.isSecureContext &&
      typeof caches === "object" &&
      typeof crypto.subtle === "object" &&
      typeof Worker === "function" &&
      typeof WebAssembly === "object" &&
      nav.locks !== undefined,
    handset: isHandset(nav.userAgent, nav.maxTouchPoints, nav.userAgentData?.mobile),
    saving: nav.connection?.saveData === true || (battery?.charging === false && battery.level <= LOW_BATTERY),
    cores: nav.hardwareConcurrency,
    version: versionOf(nav.userAgent),
  }
}

function lock(name: string): Promise<(() => void) | undefined> {
  return new Promise((resolve, reject) => {
    navigator.locks
      .request(`popcan.hearing.${name}`, { ifAvailable: true }, (got) => {
        if (!got) {
          resolve(undefined)
          return undefined
        }
        return new Promise<void>((free) => resolve(free))
      })
      .catch(reject)
  })
}

const spawnFrom =
  (path: string): Spawn =>
  (h) => {
    const w = new Worker(path)
    w.addEventListener("message", (e: MessageEvent<FromWorker>) => h.message(e.data))
    w.addEventListener("error", () => h.error())
    w.addEventListener("messageerror", () => h.error())
    return { post: (m, transfer = []) => w.postMessage(m, transfer), end: () => w.terminate() }
  }

const connect: Connect = (h) => {
  const s = new WebSocket(wsUrl(LISTEN_PATH))
  s.binaryType = "arraybuffer"
  s.addEventListener("open", h.open)
  s.addEventListener("message", (e: MessageEvent<unknown>) => h.message(e.data))
  s.addEventListener("close", h.close)
  return s
}

function runs(probe: string): boolean {
  try {
    return WebAssembly.validate(Uint8Array.from(atob(probe), (c) => c.charCodeAt(0)))
  } catch {
    return false
  }
}

function makeDevice(): Device {
  const device = new Device({
    offer: () => speechPlace(),
    files: new Files(browserFiles(lineFree)),
    memory: new Memory(browserStorage()),
    spawn: (worker) => spawnFrom(FILES_PATH + worker.sha256),
    lock,
    runs: (b) => runs(b.probe),
    browser: look,
    busy: isHearing,
    visible: () => document.visibilityState === "visible",
    today: () => dayOf(new Date()),
    used: () => speechPlaceUsed(),
    clock: realClock,
  })
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") void device.prepare()
  })
  window.addEventListener("storage", (e) => {
    if (e.key === null || e.key === "popcan.hearing") device.reload()
  })
  return device
}

let device: Device | undefined
let hearing: Hearing | undefined

/** What this browser can do of hearing, one for the whole tab. */
export const thisDevice = (): Device => (device ??= makeDevice())

export const thisHearing = (): Hearing => (hearing ??= makeHearing(thisDevice(), connect, realClock))
