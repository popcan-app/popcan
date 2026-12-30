import {
  Button,
  Callout,
  CaptionsPanel,
  Dialog,
  DialogContent,
  Field,
  IconButton,
  Input,
  Panel,
  SegmentedControl,
  SegmentedControlItem,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
} from "@popcan/ui"
import { X } from "lucide-react"
import { useEffect, useRef, useState, type FormEvent } from "react"
import { devicesMicrophoneSay, helpCreate, helpList, helpRevoke, voiceStatus, type HelpLink } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t, type MessageKey } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { announce } from "../lib/announcer"
import { ErrorLine, copy, errorText } from "../lib/act"
import { clock, preciseClock } from "../lib/format"
import { sayProblem, usePhoneCaptions, type CaptionsProblem, type SayProblem } from "../lib/phone-captions"
import { useQuery } from "../lib/use-query"
import { useShellStatus } from "../shell/status"

const USAGE_MS = 30_000
const HELP_MS = 3000
const HELP_MINUTES = [5, 15, 30, 60] as const

const CAPTION_PROBLEMS: Record<CaptionsProblem, MessageKey> = {
  off: "a11y.captions.problem.off",
  unsupported: "a11y.captions.problem.unsupported",
  busy: "a11y.captions.problem.busy",
  failed: "a11y.captions.problem.failed",
  unset: "a11y.captions.problem.unset",
  cloud: "a11y.captions.problem.cloud",
  slow: "a11y.captions.problem.slow",
}

/** Captions of the phone's sound under its screen, with their history in a log a screen reader and a braille display read. */
export function PhoneCaptions({ onClose }: { onClose: () => void }) {
  const c = usePhoneCaptions(true)
  const usage = useQuery("voice:captions", () => voiceStatus(), USAGE_MS)
  const told = useRef<CaptionsProblem | undefined>(undefined)
  useEffect(() => {
    if (c.problem && c.problem !== told.current) announce(t(CAPTION_PROBLEMS[c.problem]), "assertive")
    told.current = c.problem
  }, [c.problem])
  const listen = usage.data?.listen
  return (
    <div className="grid min-w-0 gap-2">
      {c.problem ? (
        <Callout tone={c.problem === "slow" ? "neutral" : "danger"} title={t(CAPTION_PROBLEMS[c.problem])} />
      ) : null}
      <CaptionsPanel
        {...kitProps.captionsPanel}
        lines={c.lines.map((l) => ({ id: l.id, text: l.text, time: preciseClock(l.at), source: l.app }))}
        partial={c.words}
        status={c.status === "live" ? "live" : "paused"}
        action={
          <IconButton label={t("a11y.captions.close")} onClick={onClose}>
            <X aria-hidden />
          </IconButton>
        }
        footer={
          listen?.address
            ? t("a11y.captions.used", {
                minutes: Math.ceil((usage.data?.captionSeconds ?? 0) / 60),
                host: listen.address,
              })
            : undefined
        }
        className="max-h-80"
      />
    </div>
  )
}

const SAY_PROBLEMS: Record<SayProblem, MessageKey> = {
  unset: "a11y.say.problem.unset",
  cloud: "a11y.say.problem.cloud",
  busy: "a11y.say.problem.busy",
  failed: "a11y.say.problem.failed",
}

/** Typed text said into the phone's microphone, for apps and calls in them. */
export function SayAloud({ disabled, onClose }: { disabled: boolean; onClose: () => void }) {
  const [text, setText] = useState("")
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<SayProblem>()
  const say = (e: FormEvent) => {
    e.preventDefault()
    const words = text.trim()
    if (!words || busy) return
    setBusy(true)
    setProblem(undefined)
    devicesMicrophoneSay({ text: words })
      .then(() => {
        setText("")
        announce(t("a11y.say.said"))
      })
      .catch((err: unknown) => {
        const p = sayProblem(err)
        setProblem(p)
        announce(t(SAY_PROBLEMS[p]), "assertive")
      })
      .finally(() => setBusy(false))
  }
  return (
    <Panel
      as="section"
      padding="md"
      title={t("a11y.say.title")}
      action={
        <IconButton label={t("a11y.say.close")} onClick={onClose}>
          <X aria-hidden />
        </IconButton>
      }
    >
      <form className="grid min-w-0 gap-2" onSubmit={say}>
        <p className="text-sm text-muted-foreground">{t("a11y.say.description")}</p>
        <Field label={t("a11y.say.label")} error={problem ? t(SAY_PROBLEMS[problem]) : undefined}>
          <Input
            value={text}
            maxLength={1000}
            placeholder={t("a11y.say.placeholder")}
            disabled={disabled}
            onChange={(e) => setText(e.target.value)}
          />
        </Field>
        <div>
          <Button type="submit" size="sm" loading={busy} disabled={disabled || busy || text.trim() === ""}>
            {t("a11y.say.send")}
          </Button>
        </div>
      </form>
    </Panel>
  )
}

function linkState(l: HelpLink): string {
  if (l.watching) return t(l.mode === "control" ? "a11y.help.state.watchingControl" : "a11y.help.state.watching")
  return t(l.state === "open" ? "a11y.help.state.open" : "a11y.help.state.waiting")
}

const ENDED: Record<string, MessageKey> = {
  revoked: "a11y.help.ended.revoked",
  expired: "a11y.help.ended.expired",
  replaced: "a11y.help.ended.replaced",
}

/** Ask for help: a one-time link to the phone's screen for one sighted person, which the owner can end at any time. */
export function HelpDialog({ display, onClose }: { display: number; onClose: () => void }) {
  const [mode, setMode] = useState<"view" | "control">("view")
  const [minutes, setMinutes] = useState(15)
  const [path, setPath] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [copied, setCopied] = useState(false)
  const links = useQuery("help:links", () => helpList(), HELP_MS)
  const cur = links.data?.current
  const said = useRef("")
  useEffect(() => {
    if (!cur) return
    const now = linkState(cur)
    if (said.current && now !== said.current) announce(now)
    said.current = now
  }, [cur])
  const make = (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(undefined)
    setCopied(false)
    helpCreate({ mode, minutes, display })
      .then((c) => {
        setPath(c.path)
        links.reload()
      })
      .catch(() => setError(t("app.error")))
      .finally(() => setBusy(false))
  }
  const url = path && cur ? `${window.location.origin}${path}` : undefined
  const revoke = (id: string) => {
    setBusy(true)
    setError(undefined)
    helpRevoke({ id })
      .then(() => setPath(undefined))
      .catch((e: unknown) => {
        if (!(e instanceof ApiError && e.status === 410)) setError(errorText(e))
      })
      .finally(() => {
        setBusy(false)
        links.reload()
      })
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={t("a11y.help.title")}>
        <div className="grid min-w-0 gap-3">
          <p className="text-sm text-muted-foreground">{t("a11y.help.description")}</p>
          {cur ? (
            <div className="grid min-w-0 gap-2">
              <p role="status" className="text-sm">
                {linkState(cur)}
              </p>
              {url ? (
                <Field label={t("a11y.help.link.label")}>
                  <Input readOnly value={url} onFocus={(e) => e.currentTarget.select()} />
                </Field>
              ) : null}
              <p className="text-sm text-muted-foreground">
                {t("a11y.help.expires", { time: clock(cur.expires) })}
                {cur.inputs > 0 ? ` · ${t("a11y.help.inputs", { count: cur.inputs })}` : ""}
              </p>
              <div className="flex flex-wrap gap-2">
                {url ? (
                  <Button
                    size="sm"
                    onClick={() =>
                      copy(url, () => {
                        setCopied(true)
                        announce(t("a11y.help.copied"))
                      })
                    }
                  >
                    {copied ? t("a11y.help.copied") : t("a11y.help.copy")}
                  </Button>
                ) : null}
                <Button size="sm" variant="danger" disabled={busy} onClick={() => revoke(cur.id)}>
                  {t("a11y.help.revoke")}
                </Button>
              </div>
            </div>
          ) : (
            <form className="grid min-w-0 gap-3" onSubmit={make}>
              <Field label={t("a11y.help.mode.label")}>
                <SegmentedControl
                  aria-label={t("a11y.help.mode.label")}
                  value={mode}
                  onValueChange={(v) => setMode(v === "control" ? "control" : "view")}
                >
                  <SegmentedControlItem value="view">{t("a11y.help.mode.view")}</SegmentedControlItem>
                  <SegmentedControlItem value="control">{t("a11y.help.mode.control")}</SegmentedControlItem>
                </SegmentedControl>
              </Field>
              <Field label={t("a11y.help.minutes.label")}>
                <Select value={String(minutes)} onValueChange={(v) => setMinutes(Number(v))}>
                  <SelectTrigger aria-label={t("a11y.help.minutes.label")} />
                  <SelectContent>
                    {HELP_MINUTES.map((m) => (
                      <SelectItem key={m} value={String(m)}>
                        {t("a11y.help.minutes.value", { count: m })}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Callout tone="neutral" title={t("a11y.help.warning")} />
              <div>
                <Button type="submit" size="sm" loading={busy} disabled={busy}>
                  {t("a11y.help.create")}
                </Button>
              </div>
            </form>
          )}
          <ErrorLine text={error} />
          {links.data && links.data.recent.length > 0 ? (
            <section className="grid gap-1 text-sm text-muted-foreground">
              <h3 className="font-medium text-foreground">{t("a11y.help.recent")}</h3>
              <ul className="grid gap-1">
                {links.data.recent.map((l) => (
                  <li key={l.id}>
                    {clock(l.created)} · {t(l.mode === "control" ? "a11y.help.mode.control" : "a11y.help.mode.view")}
                    {l.ended && Object.hasOwn(ENDED, l.ended) ? ` · ${t(ENDED[l.ended]!)}` : ""}
                    {l.inputs > 0 ? ` · ${t("a11y.help.inputs", { count: l.inputs })}` : ""}
                  </li>
                ))}
              </ul>
            </section>
          ) : null}
          <div>
            <Button size="sm" variant="flat" onClick={onClose}>
              {t("a11y.help.close")}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** Says for as long as it lasts that a helper sees, or controls, the phone. */
export function HelperBanner() {
  const helper = useShellStatus().data?.helper
  const was = useRef<string | undefined>(undefined)
  useEffect(() => {
    if (helper && helper !== was.current) {
      announce(t(helper === "control" ? "a11y.help.banner.control" : "a11y.help.banner.view"), "assertive")
    }
    was.current = helper
  }, [helper])
  if (!helper) return null
  return (
    <Callout
      tone="warn"
      role="status"
      title={t(helper === "control" ? "a11y.help.banner.control" : "a11y.help.banner.view")}
    />
  )
}
