import type { SpeechAsset, SpeechBuild, VoicePlace } from "../../api/api.gen"
import { choose, filesOf, kitOf, mayFetch, trialKey, type Browser, type Choice, type Kit } from "./choose"
import { total, type Files } from "./files"
import { afterCrash, afterPhrase, crashed, type Kept, type Memory, type Setting } from "./memory"
import { tryDevice } from "./trial"
import type { Clock, Use } from "./types"
import { uses } from "./wire"
import { Recogniser, type Parts, type Spawn } from "./worker-engine"

/** How long nothing may have been heard before a trial, so that it never runs beside a microphone or captions. */
export const QUIET_MS = 15_000
const OFFER_MS = 60_000
/** How long nothing is fetched after this browser could not get or keep a file, as when its store is full. */
export const STUCK_MS = 600_000

export interface DeviceDeps {
  offer: () => Promise<VoicePlace>
  files: Files
  memory: Memory
  spawn: (worker: SpeechAsset) => Spawn
  /** Takes the lock of this browser if no other tab has it. The answer gives it back. */
  lock: (name: "model" | "files") => Promise<(() => void) | undefined>
  runs: (b: SpeechBuild) => boolean
  browser: () => Promise<Browser>
  /** A call or captions run, on whatever side. */
  busy: () => boolean
  visible: () => boolean
  today: () => string
  used: () => Promise<void>
  clock: Clock
}

export interface Progress {
  bytes: number
  total: number
}

const NOBODY: Browser = { able: false, handset: false, saving: false, cores: 1, version: "" }

/** What this browser can do of hearing: what the server leaves to it, its files, its trial and the one recogniser. */
export class Device {
  private readonly d: DeviceDeps
  private offer: VoicePlace | undefined
  private asked: number | undefined
  private browser = NOBODY
  private have: (Progress & { whole: boolean; key: string }) | undefined
  private fetching: AbortController | undefined
  private trying: AbortController | undefined
  private preparing: Promise<void> | undefined
  private again = false
  private heardAt = -Infinity
  private stuckAt = -Infinity
  private timer: unknown
  private kit: Kit | undefined
  private kitInUse: string | undefined
  private readonly listeners = new Set<() => void>()
  private changes = 0
  readonly recogniser: Recogniser

  constructor(d: DeviceDeps) {
    this.d = d
    this.recogniser = new Recogniser({
      spawn: (h) => this.d.spawn(this.kit!.worker)(h),
      parts: () => this.parts(),
      spent: (ms) => this.change((k) => afterPhrase(k, ms, this.d.today())),
      crashed: () => {
        const key = this.kitInUse
        if (key) this.change((k) => afterCrash(k, key, this.d.today()))
      },
      clock: d.clock,
    })
  }

  subscribe = (f: () => void): (() => void) => {
    this.listeners.add(f)
    return () => this.listeners.delete(f)
  }

  /** Another number after each change, for whoever draws it. */
  version = (): number => this.changes

  get kept(): Kept {
    return this.d.memory.get()
  }

  get progress(): Progress | undefined {
    return this.have
  }

  /** The size of what the button would fetch. */
  get size(): number {
    const kit = this.kitFor()
    return kit && kit !== "several" ? total(filesOf(kit)) : 0
  }

  choice(use: Use, language?: string): Choice {
    const kit = this.kitFor(language)
    const { offer, browser } = this
    const whole = typeof kit === "object" && this.have?.key === kit.key && this.have.whole
    return choose({ offer, kit, whole, stuck: this.stuck, kept: this.kept, browser, use, day: this.d.today() })
  }

  private get stuck(): boolean {
    return this.d.clock.now() - this.stuckAt < STUCK_MS
  }

  /** How long a phrase may take before the server gets it too. */
  patience(samples: number, rate: number): number {
    const kit = this.kitFor()
    const ms = (typeof kit === "object" && this.kept.trials[trialKey(kit, this.browser)]?.ms) || 300
    return Math.max(1500, (2 * ms * samples) / rate)
  }

  /** Makes the kit of a choice the one the recogniser starts with. */
  use(kit: Kit): void {
    if (this.kitInUse !== undefined && this.kitInUse !== kit.key) this.recogniser.stop()
    this.kit = kit
    this.kitInUse = kit.key
  }

  /** Sound came in: a trial waits. */
  hears(): void {
    this.heardAt = this.d.clock.now()
    this.trying?.abort()
  }

  /** The owner uses the microphone or captions in this browser. */
  opened(): void {
    this.hears()
    if (!this.kept.used) this.d.memory.change((k) => ({ ...k, used: true }))
    void this.prepare()
  }

  /** A phrase was written down here. */
  wrote(): void {
    const day = this.d.today()
    if (this.kept.told === day) return
    this.d.memory.change((k) => ({ ...k, told: day }))
    this.d.used().catch(() => this.d.memory.change((k) => ({ ...k, told: undefined })))
  }

  set(setting: Setting): void {
    this.stuckAt = -Infinity
    this.d.memory.change((k) => ({ ...k, setting, pressed: setting === "device" || k.pressed }))
    void this.changed()
  }

  press(): void {
    this.stuckAt = -Infinity
    this.d.memory.change((k) => ({ ...k, pressed: true, setting: k.setting === "server" ? "auto" : k.setting }))
    void this.changed()
  }

  /** Something the server decides by is different now. */
  ask(): Promise<void> {
    this.asked = undefined
    return this.prepare()
  }

  /** Another tab changed what this browser keeps. */
  reload(): void {
    this.d.memory.reload()
    void this.changed()
  }

  private async changed(): Promise<void> {
    if (this.kept.setting === "server") {
      this.fetching?.abort()
      this.trying?.abort()
      this.recogniser.stop()
      this.have = undefined
      this.tell()
      if (this.browser.able) await this.d.files.clear().catch(() => undefined)
    }
    this.tell()
    await this.prepare()
  }

  /** Finds out what is offered and here, fetches what is missing and has the device tried, as far as each may be now. */
  prepare(): Promise<void> {
    if (this.preparing) this.again = true
    this.preparing ??= this.run().finally(() => {
      this.preparing = undefined
      if (!this.again) return
      this.again = false
      void this.prepare()
    })
    return this.preparing
  }

  /** Resolves once it is known what is offered and which files are here. */
  async known(): Promise<void> {
    await this.look().catch(() => undefined)
  }

  private async look(): Promise<void> {
    const now = this.d.clock.now()
    if (this.asked === undefined || now - this.asked > OFFER_MS) {
      this.browser = await this.d.browser()
      this.offer = await this.d.offer()
      this.asked = now
    }
    await this.count()
  }

  private async count(): Promise<void> {
    const kit = this.kitFor()
    if (!this.browser.able || typeof kit !== "object") {
      this.have = undefined
      this.tell()
      return
    }
    const files = filesOf(kit)
    const { bytes, whole } = await this.d.files.have(files).catch((e: unknown) => {
      this.have = undefined
      this.stuckAt = this.d.clock.now()
      throw e
    })
    this.have = { bytes, whole, total: total(files), key: kit.key }
    this.tell()
  }

  private async run(): Promise<void> {
    try {
      await this.look()
      if (this.have && !this.have.whole) await this.fetch()
      await this.trial()
    } catch {
      this.tell()
    }
  }

  private async fetch(): Promise<void> {
    const kit = this.kitFor()
    const { offer } = this
    if (!offer || typeof kit !== "object" || this.stuck || crashed(this.kept, kit.key) || !this.wanted(offer)) return
    const release = await this.d.lock("files")
    if (!release) return
    const stop = (this.fetching = new AbortController())
    try {
      await this.d.files.fetch(filesOf(kit), () => void this.count().catch(() => undefined), stop.signal)
    } catch (e) {
      if (!stop.signal.aborted) this.stuckAt = this.d.clock.now()
      throw e
    } finally {
      this.fetching = undefined
      release()
    }
    if (!stop.signal.aborted) await this.count()
  }

  /** Whether the server leaves this use to a device, perhaps once the owner has chosen it. */
  allows(use: Use): boolean {
    const p = this.offer?.uses[use]
    return p !== undefined && (p.device || (this.kept.setting === "device" && p.reason === "here"))
  }

  private wanted(offer: VoicePlace): boolean {
    return uses.some((u) => this.allows(u)) && mayFetch(this.kept, this.browser, offer)
  }

  private async trial(): Promise<void> {
    const kit = this.kitFor()
    const { offer, browser, kept } = this
    this.d.clock.clearTimeout(this.timer)
    if (!offer || typeof kit !== "object" || !this.have?.whole || !this.wanted(offer)) return
    if (kept.trials[trialKey(kit, browser)] || kept.slow === this.d.today() || crashed(kept, kit.key)) return
    const quiet = this.d.busy() ? 0 : this.d.clock.now() - this.heardAt
    if (quiet < QUIET_MS) {
      this.timer = this.d.clock.setTimeout(() => void this.prepare(), QUIET_MS - quiet)
      return
    }
    if (!this.d.visible()) return
    this.recogniser.stop()
    const release = await this.d.lock("model")
    if (!release) return
    const stop = (this.trying = new AbortController())
    try {
      const parts = await this.read(kit)
      const { sha256, language, text } = kit.model.clip!
      const sound = await this.d.files.read({ ...kit.model.clip!, sha256 })
      if (!parts || !sound) {
        await this.count()
        return
      }
      const clip = { sound: new Int16Array(sound), language, text }
      const spawn = this.d.spawn(kit.worker)
      const result = await tryDevice({ spawn, parts, clip, clock: this.d.clock, signal: stop.signal })
      if (result) this.d.memory.change((k) => ({ ...k, recent: [], trials: { [trialKey(kit, browser)]: result } }))
      else if (this.kept.setting !== "server") this.timer = this.d.clock.setTimeout(() => void this.prepare(), QUIET_MS)
    } finally {
      this.trying = undefined
      release()
    }
    this.tell()
  }

  private async read(kit: Kit): Promise<Parts | undefined> {
    const { files } = this.d
    const [program, speech, model, guess] = await Promise.all([
      files.read(kit.program),
      files.read(kit.speech),
      files.read(kit.model.files[0]!),
      kit.guess ? files.read(kit.guess) : undefined,
    ])
    if (!program || !speech || !model || (kit.guess && !guess)) return undefined
    return { program, speech, model, guess }
  }

  private async parts(): Promise<{ parts: Parts; release: () => void }> {
    this.trying?.abort()
    const release = await this.d.lock("model")
    if (!release) throw new Error("another tab has the model")
    const parts = this.kit && (await this.read(this.kit).catch(() => undefined))
    if (parts) return { parts, release }
    release()
    void this.prepare()
    throw new Error("a file is gone")
  }

  private kitFor(language?: string): Kit | "several" | undefined {
    return this.offer && kitOf(this.offer, this.d.runs, language)
  }

  private change(f: (k: Kept) => Kept): void {
    this.d.memory.change(f)
    this.tell()
  }

  private tell(): void {
    this.changes++
    for (const f of this.listeners) f()
  }
}
