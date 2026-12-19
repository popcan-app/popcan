import {
  Button,
  Callout,
  Checkbox,
  Dialog,
  DialogContent,
  Field,
  findNode,
  Input,
  Panel,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SegmentedControl,
  SegmentedControlItem,
} from "@popcan/ui"
import { useEffect, useRef, useState, type FormEvent } from "react"
import { a11yFixAdd, devicesA11yReader, type DeviceReaderForm } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { announce } from "../lib/announcer"
import { MarkdownView } from "../lib/markdown-view"
import type { A11yMirror } from "../lib/use-a11y-mirror"
import { useQuery } from "../lib/use-query"
import { speak } from "../lib/voice-speak"
import { ChatRequest } from "./agent-approval"
import { FIX_ROLES, fixesOf, roleKey } from "./repair-model"
import { readAssist, stopAssist } from "./voice-actions"

/** Fix label: the owner names, hides, recasts or binds a voice command to one element of an app. */
export function FixDialog({ mirror, id, onClose }: { mirror: A11yMirror; id: string; onClose: () => void }) {
  const node = findNode(mirror.windows, id)
  const key = mirror.keys[id]
  const pkg = mirror.package
  const [name, setName] = useState(node?.origin === "guessed" ? "" : (node?.name ?? ""))
  const [role, setRole] = useState<string>(node?.role ?? "button")
  const [hide, setHide] = useState(false)
  const [phrase, setPhrase] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const usable = Boolean(node && key && pkg)
  const save = (e: FormEvent) => {
    e.preventDefault()
    if (!node || !key || !pkg) return
    const fixes = fixesOf(
      pkg,
      key,
      { name: node.origin === "guessed" ? "" : (node.name ?? ""), role: node.role },
      { name, role, hide, phrase },
    )
    if (fixes.length === 0) return onClose()
    setBusy(true)
    setError(undefined)
    fixes
      .reduce<Promise<unknown>>((p, f) => p.then(() => a11yFixAdd({ ...f, id: "", createdAt: 0 })), Promise.resolve())
      .then(() => {
        announce(t("a11y.fix.saved"))
        onClose()
      })
      .catch(() => setError(t("a11y.fix.failed")))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={t("a11y.fix.title")}>
        {usable ? (
          <form className="grid gap-3" onSubmit={save}>
            <p className="text-sm text-muted-foreground">{t("a11y.fix.description", { app: pkg ?? "" })}</p>
            <label className="flex items-center gap-2 text-sm">
              <Checkbox checked={hide} onCheckedChange={(v) => setHide(v === true)} />
              {t("a11y.fix.hide")}
            </label>
            <Field label={t("a11y.fix.name")} error={error}>
              <Input value={name} maxLength={200} disabled={hide} onChange={(e) => setName(e.target.value)} />
            </Field>
            <Field label={t("a11y.fix.role")}>
              <Select value={role} onValueChange={setRole} disabled={hide}>
                <SelectTrigger aria-label={t("a11y.fix.role")} />
                <SelectContent>
                  {FIX_ROLES.map((r) => (
                    <SelectItem key={r} value={r}>
                      {t(roleKey(r))}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field label={t("a11y.fix.command")} description={t("a11y.fix.commandHint")}>
              <Input value={phrase} maxLength={80} disabled={hide} onChange={(e) => setPhrase(e.target.value)} />
            </Field>
            <div className="flex justify-end gap-2">
              <Button type="button" onClick={onClose}>
                {t("a11y.fix.cancel")}
              </Button>
              <Button type="submit" variant="primary" loading={busy}>
                {t("a11y.fix.save")}
              </Button>
            </div>
          </form>
        ) : (
          <p className="text-sm">{t("a11y.fix.noKey")}</p>
        )}
      </DialogContent>
    </Dialog>
  )
}

export type MirrorTab = "screen" | "reader"

export function MirrorTabs({ tab, onTab }: { tab: MirrorTab; onTab: (tab: MirrorTab) => void }) {
  return (
    <SegmentedControl
      aria-label={t("a11y.mirror.tabs")}
      value={tab}
      onValueChange={(v) => onTab(v === "reader" ? "reader" : "screen")}
    >
      <SegmentedControlItem value="screen">{t("a11y.mirror.tab.screen")}</SegmentedControlItem>
      <SegmentedControlItem value="reader">{t("a11y.mirror.tab.reader")}</SegmentedControlItem>
    </SegmentedControl>
  )
}

const formKey = (f: DeviceReaderForm) => `${f.name ?? ""}:${f.fields.map((x) => x.label ?? "").join("|")}`

/** The web page on the screen as text and the shape of its forms; what is typed in a field never leaves the phone. */
export function ReaderView({ display }: { display: number }) {
  const q = useQuery(`a11y-reader:${display}`, () => devicesA11yReader({ display }))
  if (q.loading && !q.data) return <p className="text-sm text-muted-foreground">{t("a11y.reader.loading")}</p>
  if (q.error) return <Callout tone="neutral" title={t("a11y.reader.failed")} />
  const page = q.data
  if (!page?.url) return <p className="text-sm text-muted-foreground">{t("a11y.reader.none")}</p>
  return (
    <article className="grid min-w-0 gap-3" aria-label={page.title || page.url}>
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
        <h2 className="min-w-0 text-base font-semibold [overflow-wrap:anywhere]">{page.title || page.url}</h2>
        <Button size="sm" onClick={q.reload}>
          {t("a11y.reader.again")}
        </Button>
      </div>
      {page.truncated ? <p className="text-xs text-muted-foreground">{t("a11y.reader.truncated")}</p> : null}
      <MarkdownView text={page.markdown} />
      {page.forms.length > 0 ? (
        <section className="grid gap-2" aria-label={t("a11y.reader.forms")}>
          <h3 className="text-sm font-semibold">{t("a11y.reader.forms")}</h3>
          {page.forms.map((f) => (
            <div key={formKey(f)} className="grid gap-1">
              <p className="text-sm">{t("a11y.reader.form", { name: f.name || "none" })}</p>
              <ul className="grid list-disc gap-0.5 ps-5 text-sm">
                {f.fields.map((x) => (
                  <li key={`${x.label ?? ""}:${x.type ?? ""}`}>
                    {t("a11y.reader.field", { label: x.label || "", type: x.type || "" })}
                    {x.required ? ` (${t("a11y.reader.required")})` : ""}
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </section>
      ) : null}
    </article>
  )
}

/** What a screen without elements offers: the vision model may look at it, when the owner allowed that. */
export function RecognizeHint({ mirror, canAct, allowed }: { mirror: A11yMirror; canAct: boolean; allowed: boolean }) {
  if (!allowed || mirror.status !== "live" || mirror.paused) return null
  const empty = mirror.windows.every((w) => w.kind === "keyboard" || w.nodes.length === 0)
  const synthetic = mirror.windows.some((w) => w.nodes.some((n) => n.origin === "synthetic"))
  if (!empty && !synthetic) return null
  return (
    <Callout tone="neutral" title={synthetic ? undefined : t("a11y.mirror.recognizeHint")}>
      <Button size="sm" loading={mirror.recognizing} disabled={!canAct} onClick={mirror.recognize}>
        {mirror.recognizing ? t("a11y.mirror.recognizing") : t("a11y.mirror.recognize")}
      </Button>
    </Callout>
  )
}

const ASSIST_MS = 2000

/** An assist run: what the agent says is read out, what it needs the owner for waits here, and stop ends it. */
export function AssistPanel({ chat, goal, onClose }: { chat: string; goal: string; onClose: () => void }) {
  const q = useQuery(`assist:${chat}`, () => readAssist(chat), ASSIST_MS)
  const said = useRef(new Set<string>())
  const asked = useRef(new Set<string>())
  const status = q.data?.chat.status
  useEffect(() => {
    const view = q.data
    if (!view) return
    for (const it of view.items) {
      if (it.role !== "agent" || !it.text?.trim() || said.current.has(it.id)) continue
      said.current.add(it.id)
      announce(it.text)
      void speak(it.text).catch(() => undefined)
    }
    for (const p of view.pending) {
      if (asked.current.has(p.id)) continue
      asked.current.add(p.id)
      announce(t("a11y.assist.waits"), "assertive")
    }
  }, [q.data])
  const ended = status === "idle" || status === "failed"
  useEffect(() => {
    if (status === "idle") announce(t("a11y.assist.done"))
    if (status === "failed") announce(t("a11y.assist.failed"), "assertive")
  }, [status])
  return (
    <Panel padding="md" aria-label={t("a11y.assist.title")}>
      <div className="grid gap-2">
        <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
          <p className="min-w-0 text-sm [overflow-wrap:anywhere]">{t("a11y.assist.working", { goal })}</p>
          {ended ? (
            <Button size="sm" onClick={onClose}>
              {t("common.action.close")}
            </Button>
          ) : (
            <Button
              size="sm"
              variant="danger"
              onClick={() => {
                stopAssist(chat)
                onClose()
              }}
            >
              {t("a11y.assist.stop")}
            </Button>
          )}
        </div>
        {(q.data?.pending ?? []).map((item) => (
          <ChatRequest key={item.id} item={item} onDone={q.reload} />
        ))}
      </div>
    </Panel>
  )
}
