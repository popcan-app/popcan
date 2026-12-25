import { findNode, GridOverlay, NumberOverlay, projectInto } from "@popcan/ui"
import { useEffect, useRef, useState, type ReactNode } from "react"
import {
  a11yStatus,
  devicesAppsLaunch,
  devicesInputDictate,
  voiceIntent,
  type DevicesInputDictateRequest,
  type VoiceChoice,
  type VoiceIntent,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import type { AppCommand, GlobalAction } from "../lib/a11y-mirror"
import { announce } from "../lib/announcer"
import type { Size, StreamInput } from "../lib/device-stream"
import type { Gesture } from "../lib/gestures"
import { GRID_DEPTH, gridPoint, hasCell, resized, voiceTargets, type Grid } from "../lib/phone-voice"
import type { A11yMirror } from "../lib/use-a11y-mirror"
import { useVoice, type Voice } from "../lib/use-voice"
import { match, personal, type Command } from "../lib/voice-grammar"
import { speak } from "../lib/voice-speak"
import { useVoiceReady, voiceGrammar } from "./voice-bar"
import { answerByVoice, fillCode, startAssist, usePersonalPhrases } from "./voice-actions"

const GLOBALS = new Set<Command["kind"]>(["back", "home", "recents", "notifications"])
const FREE = new Set<Command["kind"]>(["stop", "sleep", "wake", "none", "confirm", "assist", "recognize", "reader"])

export interface PhoneVoiceOptions {
  mirror: A11yMirror
  /** Whether the accessibility mirror is on, which numbers and names need. */
  mirrored: boolean
  size: Size | undefined
  canAct: boolean
  send: (input: StreamInput) => void
  onGlobal: (a: GlobalAction) => void
  onGesture: (g: Gesture) => void
  onInput: () => void
  display: number
  /** voice.intent: a phrase no command fits goes to the model of the fast role. */
  intent: boolean
  onReader?: () => void
  /** An assist run started on a goal the owner said. */
  onAssist?: (chat: string, goal: string) => void
  /** Stops the running assist, when there is one. */
  onStopAssist?: () => void
}

export interface PhoneVoice {
  voice: Voice
  ready: boolean
  known: boolean
  overlay: ReactNode
}

function say(text: string) {
  announce(text, "assertive")
  void speak(text).catch(() => undefined)
}

/** Voice commands for the phone's screen: the panel matches each phrase itself, no model is asked what it means. */
export function usePhoneVoice(o: PhoneVoiceOptions): PhoneVoice {
  const { ready, known } = useVoiceReady()
  const [numbers, setNumbers] = useState(false)
  const [grid, setGrid] = useState<Grid>()
  const [asleep, setAsleep] = useState(false)
  const [choices, setChoices] = useState<VoiceChoice[]>()
  const phrases = usePersonalPhrases()
  const [shown, setShown] = useState(o.display)
  if (shown !== o.display) {
    setShown(o.display)
    setNumbers(false)
    setGrid(undefined)
    setChoices(undefined)
  }
  const chosen = useRef(o.display)
  useEffect(() => {
    chosen.current = o.display
  }, [o.display])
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
  const launch = (pkg: string, label: string) => {
    announce(t("a11y.voice.intent.opening", { app: label }))
    devicesAppsLaunch({ package: pkg }, { display: o.display }).then(o.onInput, () =>
      announce(t("a11y.mirror.error.failed")),
    )
  }
  const choose = (c: VoiceChoice) => {
    setChoices(undefined)
    if (c.app) return launch(c.app.package, c.app.label)
    if (c.node) return tapTarget(c.node.id, false)
  }
  const command = (c: AppCommand) => {
    if (c.id) return tapTarget(c.id, false)
    if (c.gesture) {
      o.mirror.gesture(c.gesture)
      o.onInput()
    }
  }
  const assist = (goal: string) => {
    if (!goal.trim()) return announce(t("a11y.voice.nothing"))
    void startAssist(goal).then((chat) => chat && o.onAssist?.(chat, goal))
  }
  const perform = (i: VoiceIntent, phrase: string) => {
    switch (i.kind) {
      case "app":
        return i.app ? launch(i.app.package, i.app.label) : announce(t("a11y.voice.intent.none"))
      case "act":
        if (!i.node) return announce(t("a11y.voice.intent.none"))
        return tapTarget(i.node.id, i.action === "longClick")
      case "type":
        return i.text ? dictate("type", i.text) : undefined
      case "scroll": {
        const dir = i.direction ?? "down"
        const kind =
          dir === "up" ? "scrollUp" : dir === "down" ? "scrollDown" : dir === "left" ? "scrollLeft" : "scrollRight"
        return o.onGesture(kind)
      }
      case "choose": {
        const list = (i.choices ?? []).slice(0, 5)
        if (list.length === 0) return announce(t("a11y.voice.intent.none"))
        setChoices(list)
        const options = list
          .map((c, n) => t("a11y.voice.intent.option", { number: n + 1, name: c.app?.label ?? c.node?.name ?? "" }))
          .join(", ")
        return say(t("a11y.voice.intent.choose", { options }))
      }
      case "goal":
        return assist(phrase)
      default:
        return announce(t("a11y.voice.intent.none"))
    }
  }
  const understand = (phrase: string) => {
    announce(t("a11y.voice.intent.thinking"))
    const nodes = targets.slice(0, 300).map((x) => {
      const n = findNode(o.mirror.windows, x.id)
      return { id: x.id, name: (x.name ?? "").slice(0, 500), role: n?.role ?? "button" }
    })
    voiceIntent({ phrase: phrase.slice(0, 500), nodes }).then(
      (i) => {
        if (chosen.current === o.display) perform(i, phrase)
      },
      async (e: unknown) => {
        if (chosen.current !== o.display) return
        if (e instanceof ApiError && e.status === 409) {
          const s = await a11yStatus().catch(() => undefined)
          return announce(t(s?.fast.problem === "cloud" ? "a11y.voice.intent.cloud" : "a11y.voice.intent.unset"))
        }
        announce(t("a11y.voice.intent.failed"))
      },
    )
  }
  const run = (c: Command, phrase: string) => {
    if (asleep && c.kind !== "wake") return
    if (!o.canAct && !FREE.has(c.kind)) return announce(t("a11y.voice.notYours"))
    if (GLOBALS.has(c.kind)) {
      o.onGlobal(c.kind as GlobalAction)
      return
    }
    switch (c.kind) {
      case "stop":
        voice.stop()
        setNumbers(false)
        setGrid(undefined)
        setChoices(undefined)
        o.onStopAssist?.()
        return announce(t("a11y.voice.stopped"))
      case "sleep":
        setAsleep(true)
        return announce(t("a11y.voice.asleep"))
      case "wake":
        setAsleep(false)
        return announce(t("a11y.voice.awake"))
      case "scrollUp":
      case "scrollDown":
        return o.onGesture(c.kind)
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
      case "fillCode":
        return void fillCode()
      case "recognize":
        return o.mirror.recognize()
      case "reader":
        return o.onReader?.()
      case "confirm":
        return void answerByVoice(c.code, c.allow)
      case "assist":
        return assist(c.goal)
      case "appCommand": {
        const own = o.mirror.commands[c.index]
        return own ? command(own) : announce(t("a11y.voice.gone"))
      }
      case "gridCell":
      case "tapNumber": {
        const n = c.kind === "gridCell" ? c.cell : c.number
        if (choices && !grid) {
          const picked = choices[n - 1]
          return picked ? choose(picked) : announce(t("a11y.voice.noNumber", { number: n }))
        }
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
        if (o.intent && o.canAct && phrase.trim()) return understand(phrase)
        return announce(t("a11y.voice.nothing"))
    }
  }

  const voice = useVoice({
    keys: ready,
    place: String(o.display),
    onStopKey: o.onStopAssist,
    onPhrase: (said) => {
      const text = personal(said, phrases)
      const screen = {
        targets: targets.map((x) => ({ id: x.id, name: x.name ?? "" })),
        grid: grid !== undefined,
        commands: o.mirror.commands.map((x) => x.phrase),
      }
      run(match(text, voiceGrammar(), screen), text)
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
