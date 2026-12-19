import { findNode, GridOverlay, NumberOverlay, projectInto } from "@popcan/ui"
import { useState, type ReactNode } from "react"
import { devicesInputDictate, type DevicesInputDictateRequest } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import type { GlobalAction } from "../lib/a11y-mirror"
import { announce } from "../lib/announcer"
import type { Size, StreamInput } from "../lib/device-stream"
import { gestureInput } from "../lib/gestures"
import { GRID_DEPTH, gridPoint, hasCell, resized, voiceTargets, type Grid } from "../lib/phone-voice"
import type { A11yMirror } from "../lib/use-a11y-mirror"
import { useVoice, type Voice } from "../lib/use-voice"
import { match, type Command } from "../lib/voice-grammar"
import { useVoiceReady, voiceGrammar } from "./voice-bar"

const GLOBALS = new Set<Command["kind"]>(["back", "home", "recents", "notifications"])

export interface PhoneVoiceOptions {
  mirror: A11yMirror
  /** Whether the accessibility mirror is on, which numbers and names need. */
  mirrored: boolean
  size: Size | undefined
  canAct: boolean
  send: (input: StreamInput) => void
  onGlobal: (a: GlobalAction) => void
  onInput: () => void
}

export interface PhoneVoice {
  voice: Voice
  ready: boolean
  known: boolean
  overlay: ReactNode
}

/** Voice commands for the phone's screen: the panel matches each phrase itself, no model is asked what it means. */
export function usePhoneVoice(o: PhoneVoiceOptions): PhoneVoice {
  const { ready, known } = useVoiceReady()
  const [numbers, setNumbers] = useState(false)
  const [grid, setGrid] = useState<Grid>()
  const [asleep, setAsleep] = useState(false)
  const targets = voiceTargets(o.mirror.windows)

  const dictate = (action: DevicesInputDictateRequest["action"], text?: string) => {
    devicesInputDictate({ action, text }).then(o.onInput, () => announce(t("a11y.voice.error.dictate")))
  }
  const tapAt = (path: number[], rows: number) => {
    if (!o.size) return
    const p = gridPoint(path, rows, o.size)
    o.send({ type: "tap", x: p.x, y: p.y })
    o.onInput()
    setGrid(undefined)
  }
  const tapTarget = (id: string, long: boolean) => {
    const node = findNode(o.mirror.windows, id)
    if (!node) return announce(t("a11y.voice.gone"))
    o.mirror.act(node, long ? "longClick" : "click")
    o.onInput()
    setNumbers(false)
  }
  const run = (c: Command) => {
    if (asleep && c.kind !== "wake") return
    if (!o.canAct && c.kind !== "stop" && c.kind !== "sleep" && c.kind !== "wake" && c.kind !== "none")
      return announce(t("a11y.voice.notYours"))
    if (GLOBALS.has(c.kind)) {
      o.onGlobal(c.kind as GlobalAction)
      return
    }
    switch (c.kind) {
      case "stop":
        voice.stop()
        setNumbers(false)
        setGrid(undefined)
        return announce(t("a11y.voice.stopped"))
      case "sleep":
        setAsleep(true)
        return announce(t("a11y.voice.asleep"))
      case "wake":
        setAsleep(false)
        return announce(t("a11y.voice.awake"))
      case "scrollUp":
      case "scrollDown": {
        const input = o.size ? gestureInput(c.kind, o.size) : null
        if (input) {
          o.send(input)
          o.onInput()
        }
        return
      }
      case "showNumbers":
        if (!o.mirrored) return announce(t("a11y.voice.needsMirror"))
        setGrid(undefined)
        setNumbers(true)
        return announce(t("a11y.voice.numbersShown", { count: targets.length }))
      case "hideNumbers":
        return setNumbers(false)
      case "showGrid":
        setNumbers(false)
        return setGrid({ rows: 3, path: [] })
      case "hideGrid":
        return setGrid(undefined)
      case "moreSquares":
      case "fewerSquares":
        return setGrid((g) => ({ rows: resized(g?.rows ?? 3, c.kind === "moreSquares"), path: g?.path ?? [] }))
      case "deleteWord":
        return dictate("deleteWord")
      case "newLine":
        return dictate("newLine")
      case "send":
        return dictate("send")
      case "type":
        return c.text ? dictate("type", c.text) : undefined
      case "gridCell":
      case "tapNumber": {
        const n = c.kind === "gridCell" ? c.cell : c.number
        if (grid) {
          if (!hasCell(grid.rows, n)) return announce(t("a11y.voice.noSquare", { number: n }))
          const path = [...grid.path, n]
          if (c.kind === "tapNumber" || path.length >= GRID_DEPTH) return tapAt(path, grid.rows)
          return setGrid({ rows: grid.rows, path })
        }
        if (!o.mirrored) return announce(t("a11y.voice.needsMirror"))
        const target = targets.find((x) => x.number === n)
        if (!target) return announce(t("a11y.voice.noNumber", { number: n }))
        return tapTarget(target.id, c.kind === "tapNumber" && c.long)
      }
      case "tapName":
        return tapTarget(c.id, c.long)
      case "ambiguous":
        setNumbers(true)
        return announce(t("a11y.voice.ambiguous", { count: c.ids.length }))
      default:
        return announce(t("a11y.voice.nothing"))
    }
  }

  const voice = useVoice({
    keys: ready,
    onPhrase: (text) => {
      const screen = { targets: targets.map((x) => ({ id: x.id, name: x.name ?? "" })), grid: grid !== undefined }
      run(match(text, voiceGrammar(), screen))
    },
  })

  let overlay: ReactNode
  if (grid && o.size) {
    overlay = (
      <GridOverlay
        {...kitProps.gridOverlay}
        rows={grid.rows}
        columns={grid.rows}
        path={grid.path}
        maxDepth={GRID_DEPTH}
        onZoom={(path) => setGrid({ rows: grid.rows, path })}
        onTap={(path) => tapAt(path, grid.rows)}
      />
    )
  } else if (numbers && o.size && o.mirrored) {
    overlay = (
      <NumberOverlay
        {...kitProps.numberOverlay}
        targets={targets}
        project={projectInto(o.size)}
        onPick={(id) => tapTarget(id, false)}
      />
    )
  }
  return { voice, ready, known, overlay }
}
