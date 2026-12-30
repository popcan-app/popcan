import { expect, test } from "bun:test"
import file from "../testdata/speech-cuts.json"
import { Cutter, joined, type Step } from "./cut"
import { FRAME_SAMPLES } from "./wire"

interface Part {
  kind: string
  samples?: number
  peak?: number
  soft?: number
  beat?: number
  period?: number
  seed?: number
}

function made(p: Part): Int16Array {
  const { kind, samples = 0, peak = 0, soft = 0, beat = 1, period = 2 } = p
  const out = new Int16Array(samples)
  let x = p.seed ?? 0
  for (let i = 0; i < samples; i++) {
    const at = i % period
    if (kind === "noise") {
      x ^= x << 13
      x ^= x >>> 17
      x ^= x << 5
      out[i] = ((x >>> 0) % (2 * peak + 1)) - peak
    } else if (kind === "square") out[i] = at < period / 2 ? peak : -peak
    else if (kind === "tone" || kind === "voice") {
      const top = kind === "voice" && Math.floor(i / beat) % 2 === 1 ? soft : peak
      out[i] = Math.floor((2 * top * Math.min(at, period - at)) / (period / 2)) - top
    }
  }
  return out
}

interface Cut {
  told: number
  from: number
  to: number
  kept: boolean
  pcm: Int16Array
}

function cuts(parts: readonly Part[], options: { endMs: number; maxMs?: number }, size: number) {
  const cutter = new Cutter(options)
  const phrases: Cut[] = []
  let open: { told: number; from: number; sound: Int16Array[] } | undefined
  let at = 0
  const take = (steps: readonly Step[]) => {
    for (const s of steps) {
      if (s.type === "start") open = { told: at, from: -1, sound: [] }
      else if (s.type === "sound") {
        if (open!.from < 0) open!.from = at - s.pcm.length
        open!.sound.push(s.pcm)
      } else {
        phrases.push({ told: open!.told, from: open!.from, to: at, kept: s.kept, pcm: joined(open!.sound) })
        open = undefined
      }
    }
  }
  const feed = (pcm: Int16Array) => {
    for (let i = 0; i < pcm.length; i += size) {
      const piece = pcm.subarray(i, i + size)
      at += piece.length
      take(cutter.push(piece))
    }
  }
  let run: Int16Array[] = []
  for (const p of parts) {
    if (p.kind !== "reset") {
      run.push(made(p))
      continue
    }
    feed(joined(run))
    run = []
    cutter.reset()
    open = undefined
  }
  feed(joined(run))
  return { phrases, open }
}

interface Case {
  name: string
  endMs: number
  maxMs?: number
  sound: Part[]
  sha256: string
  phrases: Omit<Cut, "pcm">[]
  open?: { told: number; from: number }
}

for (const c of file.cuts as Case[]) {
  test(`cuts ${c.name}`, () => {
    const whole = joined(c.sound.map(made))
    expect(new Bun.CryptoHasher("sha256").update(whole).digest("hex")).toBe(c.sha256)
    const { phrases, open } = cuts(c.sound, c, FRAME_SAMPLES)
    expect(phrases.map(({ told, from, to, kept }) => ({ told, from, to, kept }))).toEqual(c.phrases)
    expect(open && { told: open.told, from: open.from }).toEqual(c.open)
    for (const p of phrases) expect(p.pcm).toEqual(whole.slice(p.from, p.to))
    for (const size of [77, 1600, 16_000])
      expect(cuts(c.sound, c, size).phrases.map((p) => p.pcm)).toEqual(phrases.map((p) => p.pcm))
  })
}
