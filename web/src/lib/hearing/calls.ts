import type { OpenCallEar } from "../phone"
import { thisDevice, thisHearing } from "./browser"
import { CAPTION_CUT } from "./cut"
import { tap, toRate } from "./sound"
import type { Hearing } from "./types"

const KNOWN_MS = 1000

type Tap = typeof tap

/** Captions of a call that this browser writes. A phrase the device cannot finish goes to the server, so none is lost. */
export const callEar =
  (hearing: Hearing, tapped: Tap = tap): OpenCallEar =>
  (on) => {
    let paused = true
    let untap: (() => void) | undefined
    const ear = hearing.open({
      use: "call",
      live: true,
      cut: CAPTION_CUT,
      on: (e) => {
        if (e.type === "words") on({ type: "words", text: e.text })
        else if (e.type === "phrase") on(e.text ? { type: "caption", text: e.text } : { type: "words", text: "" })
        else if (e.type === "failed")
          on(
            e.code === "busy" || e.code === "timeout"
              ? { type: "words", text: "" }
              : { type: "problem", code: e.code === "consent" || e.code === "unset" ? e.code : "failed" },
          )
      },
    })
    return {
      hear: (stream) => {
        untap?.()
        untap = tapped(
          stream,
          toRate((pcm) => {
            if (!paused) ear.push(pcm)
          }),
        )
      },
      pause: (now) => {
        if (now && !paused) ear.end()
        paused = now
      },
      close: () => {
        untap?.()
        ear.close()
      },
    }
  }

/** Who writes the captions of a call, asked once when its sound begins. */
export async function callEars(): Promise<OpenCallEar | undefined> {
  const device = thisDevice()
  await Promise.race([device.known(), new Promise((resolve) => setTimeout(resolve, KNOWN_MS))])
  if (device.choice("call").place === "device") return callEar(thisHearing())
  if (device.allows("call")) device.opened()
  return undefined
}
