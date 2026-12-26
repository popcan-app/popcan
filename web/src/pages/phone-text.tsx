import {
  A11yModeBadge,
  Button,
  Callout,
  DeviceA11yMirror,
  Empty,
  findNode,
  Input,
  Panel,
  projectInto,
  SegmentedControl,
  SegmentedControlItem,
  type MirrorLayout,
} from "@popcan/ui"
import { Bell, ChevronLeft, Circle, Square } from "lucide-react"
import { useEffect, useEffectEvent, useId, useState, type FormEvent, type ReactNode } from "react"
import {
  devicesNotificationsAction,
  devicesNotificationsDismiss,
  devicesNotificationsList,
  devicesNotificationsOpen,
  settingsPut,
  type DeviceNotification,
  type DeviceNotificationAction,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { shortcutAction, shortcutOf, SHORTCUT_ACTIONS, type ShortcutAction } from "../lib/a11y-keys"
import type { GlobalAction } from "../lib/a11y-mirror"
import { announce } from "../lib/announcer"
import { copyOf } from "../lib/app-settings"
import { when } from "../lib/format"
import type { Size } from "../lib/device-stream"
import { accessibilityOn, screenView, type Prefs, type ScreenView } from "../lib/prefs"
import type { A11yMirror } from "../lib/use-a11y-mirror"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { useShellStatus } from "../shell/status"
import { noteName } from "./apps-model"
import { FixDialog } from "./phone-repair"
import { ReadBefore } from "./phone/read-before"

const VIEWS: readonly ScreenView[] = ["video", "text", "both"]
const NOTES_MS = 10_000
const NOTES_STREAMED_MS = 60_000

/** Video, Text or Both for a phone screen, kept in the panel's settings; Video while Accessibility mode is off. */
export function useScreenView(): { on: boolean; view: ScreenView; setView: (v: ScreenView) => void } {
  const shell = useShellStatus()
  const prefs = shell.data?.prefs
  const on = accessibilityOn(prefs)
  const [local, setLocal] = useState<{ view: ScreenView; over: ScreenView }>()
  const stored = screenView(prefs)
  const view = on ? (local && local.over === stored ? local.view : stored) : "video"
  const setView = (v: ScreenView) => {
    setLocal({ view: v, over: stored })
    void settingsPut({ key: "a11y.view" }, { value: v }).then(shell.reload)
  }
  return { on, view, setView }
}

export function ScreenViewBar({
  view,
  onView,
  paused,
  app,
  readingOff,
}: {
  view: ScreenView
  onView: (v: ScreenView) => void
  paused?: boolean
  app?: string
  readingOff?: boolean
}) {
  const badge = readingOff
    ? { labels: { ...kitProps.a11yModeBadge.labels, paused: () => t("a11y.mirror.readingOffBadge") } }
    : kitProps.a11yModeBadge
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-3">
      <SegmentedControl
        aria-label={t("a11y.view.label")}
        value={view}
        onValueChange={(v) => {
          const next = VIEWS.find((x) => x === v)
          if (next) onView(next)
        }}
      >
        {VIEWS.map((v) => (
          <SegmentedControlItem key={v} value={v}>
            {t(`a11y.view.${v}`)}
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
      <A11yModeBadge {...badge} paused={paused} app={app} />
    </div>
  )
}

/** The phone's screen as elements a screen reader, switch or voice control can use. */
export function PhoneMirror({
  mirror,
  layout,
  size,
  canAct,
}: {
  mirror: A11yMirror
  layout: MirrorLayout
  size?: Size
  canAct: boolean
}) {
  const node = (id: string) => findNode(mirror.windows, id)
  const [fixing, setFixing] = useState<string>()
  return (
    <>
      {fixing ? <FixDialog mirror={mirror} id={fixing} onClose={() => setFixing(undefined)} /> : null}
      <DeviceA11yMirror
        {...kitProps.deviceA11yMirror}
        labels={{
          ...kitProps.deviceA11yMirror.labels,
          paused: (app) =>
            mirror.readingOff ? t("a11y.mirror.readingOff") : t("a11y.mirror.excluded", { app: app || "none" }),
        }}
        windows={mirror.windows}
        layout={layout}
        project={size ? projectInto(size) : undefined}
        focusId={mirror.focusId}
        paused={mirror.paused}
        pausedApp={mirror.pausedApp}
        truncated={mirror.truncated}
        onAct={(id, action, args) => {
          const n = node(id)
          if (n && canAct) mirror.act(n, action, args)
          else if (!canAct) announce(t("a11y.mirror.error.readOnly"), "assertive")
        }}
        onFocus={(id) => {
          const n = node(id)
          if (n && canAct && mirror.source === "bridge") mirror.act(n, "focus")
        }}
        onNeedMore={(direction, scroller) => {
          const n = node(scroller)
          if (n && canAct) mirror.act(n, direction === "forward" ? "scrollForward" : "scrollBackward")
        }}
        onFixLabel={setFixing}
      />
    </>
  )
}

/** Notes above the text view: why it cannot act, what an older image leaves out, and the last failure. */
export function MirrorNotes({
  mirror,
  yours,
  agent,
  onHelp,
}: {
  mirror: A11yMirror
  yours: boolean
  agent?: string
  onHelp?: () => void
}) {
  const notes: ReactNode[] = []
  if (mirror.status === "connecting") notes.push(<p key="c">{t("a11y.mirror.connecting")}</p>)
  if (mirror.status === "closed") notes.push(<p key="f">{t("a11y.mirror.failed")}</p>)
  if (!yours || mirror.readOnly) {
    notes.push(
      <Callout key="r" tone="neutral">
        {t("a11y.mirror.readOnly", { agent: mirror.agent || agent || "none" })}
      </Callout>,
    )
  }
  if (mirror.source === "tree") notes.push(<p key="o">{t("a11y.mirror.olderImage")}</p>)
  if (mirror.failure) {
    notes.push(
      <div key="e" className="flex min-w-0 flex-wrap items-center gap-2">
        <p className="text-destructive">{t(`a11y.mirror.error.${mirror.failure}`)}</p>
        {mirror.failure === "secure" && onHelp ? (
          <Button size="sm" variant="flat" onClick={onHelp}>
            {t("a11y.help.open")}
          </Button>
        ) : null}
      </div>,
    )
  }
  return notes.length ? <div className="grid min-w-0 gap-2 text-sm text-muted-foreground">{notes}</div> : null
}

const BUTTONS: readonly (readonly [GlobalAction, ReactNode])[] = [
  ["back", <ChevronLeft key="b" aria-hidden />],
  ["home", <Circle key="h" aria-hidden />],
  ["recents", <Square key="r" aria-hidden />],
  ["notifications", <Bell key="n" aria-hidden />],
]

export function PhoneButtons({ onPress, disabled }: { onPress: (a: GlobalAction) => void; disabled?: boolean }) {
  const prefs = useShellStatus().data?.prefs
  return (
    <div role="group" aria-label={t("a11y.phone.buttons")} className="flex min-w-0 flex-wrap items-center gap-1">
      {BUTTONS.map(([a, icon]) => {
        const keys = shortcutOf(prefs, a)
        return (
          <Button
            key={a}
            size="sm"
            variant="flat"
            disabled={disabled}
            aria-keyshortcuts={keys ? keys.replaceAll("Ctrl", "Control") : undefined}
            onClick={() => onPress(a)}
          >
            {icon}
            {t(`a11y.shortcut.${a}`)}
          </Button>
        )
      })}
    </div>
  )
}

/** Says that the phone did not take what was pressed. */
export const sayFailed = () => announce(t("a11y.mirror.error.failed"), "assertive")

/** Runs the remappable phone shortcuts while a phone screen is shown. */
export function usePhoneShortcuts(on: boolean, run: (a: ShortcutAction) => void) {
  const prefs = useShellStatus().data?.prefs
  const fire = useEffectEvent(run)
  useEffect(() => {
    if (!on) return () => undefined
    const listen = (e: KeyboardEvent) => {
      if (e.repeat || e.defaultPrevented) return
      const a = shortcutAction(e, prefs)
      if (!a) return
      e.preventDefault()
      fire(a)
    }
    window.addEventListener("keydown", listen)
    return () => window.removeEventListener("keydown", listen)
  }, [on, prefs])
}

export function ShortcutList({ prefs }: { prefs: Prefs | undefined }) {
  const titleId = useId()
  const set = SHORTCUT_ACTIONS.map((a) => [a, shortcutOf(prefs, a)] as const).filter(([, k]) => k)
  if (set.length === 0) return null
  return (
    <section aria-labelledby={titleId} className="grid min-w-0 gap-1 text-sm">
      <h2 id={titleId} className="font-medium">
        {t("a11y.shortcut.title")}
      </h2>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-muted-foreground">
        {set.map(([a, k]) => (
          <div key={a} className="contents">
            <dt>
              <kbd dir="ltr">{k}</kbd>
            </dt>
            <dd>{t(`a11y.shortcut.${a}`)}</dd>
          </div>
        ))}
      </dl>
    </section>
  )
}

function Reply({ n, action, onDone }: { n: DeviceNotification; action: DeviceNotificationAction; onDone: () => void }) {
  const input = action.inputs?.find((i) => i.freeForm) ?? action.inputs?.[0]
  const [text, setText] = useState("")
  const [busy, setBusy] = useState(false)
  if (!input) return null
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const v = text.trim()
    if (!v || busy) return
    setBusy(true)
    devicesNotificationsAction({ key: n.key, ...copyOf(n) }, { index: action.index, inputs: { [input.key]: v } })
      .then(() => {
        setText("")
        announce(t("a11y.notifications.sent"))
        onDone()
      })
      .catch(() => announce(t("a11y.mirror.error.failed"), "assertive"))
      .finally(() => setBusy(false))
  }
  const label = input.label || action.title
  return (
    <form className="flex min-w-0 flex-wrap items-center gap-2" onSubmit={submit}>
      <Input
        aria-label={label}
        placeholder={label}
        value={text}
        dir="auto"
        className="w-60 max-w-full"
        onChange={(e) => setText(e.currentTarget.value)}
      />
      <Button size="sm" type="submit" loading={busy} disabled={!text.trim()}>
        {t("a11y.notifications.send")}
      </Button>
    </form>
  )
}

/**
 * The phone's notifications as a feed, with their actions and replies as ordinary buttons and fields. It reloads when
 * the accessibility socket says they changed, and polls when that socket is closed or the phone does not say.
 */
export function NotificationFeed({ live, streamed, changes }: { live: boolean; streamed: boolean; changes: number }) {
  const titleId = useId()
  const now = useNow(60_000)
  const notes = useQuery(
    `a11y-notes:${live}`,
    () => (live ? devicesNotificationsList() : Promise.resolve([])),
    live ? (streamed ? NOTES_STREAMED_MS : NOTES_MS) : 0,
  )
  const { reload } = notes
  useEffect(() => {
    if (changes > 0) reload()
  }, [changes, reload])
  const [busy, setBusy] = useState<string>()
  const run = (id: string, f: () => Promise<void>) => {
    setBusy(id)
    f()
      .then(notes.reload)
      .catch(() => announce(t("a11y.mirror.error.failed"), "assertive"))
      .finally(() => setBusy(undefined))
  }
  const list = (notes.data ?? []).toSorted((a, b) => b.postTime - a.postTime)
  return (
    <Panel as="section" padding="lg" className="gap-3" aria-labelledby={titleId}>
      <h2 id={titleId} className="text-base font-semibold">
        {t("a11y.notifications.title")}
      </h2>
      {live && <ReadBefore what="notifications" />}
      {notes.data && list.length === 0 ? (
        <Empty title={t("a11y.notifications.empty")} />
      ) : (
        <ul className="grid min-w-0 gap-3">
          {list.map((n) => (
            <li key={n.key} className="grid min-w-0 gap-1.5 border-b border-border pb-3 last:border-b-0 last:pb-0">
              <h3 className="font-medium [overflow-wrap:anywhere]" dir="auto">
                {n.title || n.conversationTitle || noteName(n)}
              </h3>
              {n.bigText || n.text ? (
                <p className="[overflow-wrap:anywhere]" dir="auto">
                  {n.bigText || n.text}
                </p>
              ) : null}
              <p className="text-sm text-muted-foreground">
                {t("a11y.notifications.meta", {
                  app: noteName(n),
                  time: when(Math.floor(n.postTime / 1000), now),
                })}
              </p>
              <div className="flex min-w-0 flex-wrap items-center gap-2">
                {n.hasContentIntent ? (
                  <Button
                    size="sm"
                    loading={busy === `open:${n.key}`}
                    disabled={busy !== undefined}
                    onClick={() => run(`open:${n.key}`, () => devicesNotificationsOpen({ key: n.key, ...copyOf(n) }))}
                  >
                    {t("a11y.notifications.open")}
                  </Button>
                ) : null}
                {(n.actions ?? [])
                  .filter((a) => !a.inputs?.length)
                  .map((a) => (
                    <Button
                      key={a.index}
                      size="sm"
                      variant="flat"
                      loading={busy === `act:${n.key}:${a.index}`}
                      disabled={busy !== undefined}
                      onClick={() =>
                        run(`act:${n.key}:${a.index}`, () =>
                          devicesNotificationsAction({ key: n.key, ...copyOf(n) }, { index: a.index }),
                        )
                      }
                    >
                      <span dir="auto">{a.title}</span>
                    </Button>
                  ))}
                {n.clearable ? (
                  <Button
                    size="sm"
                    variant="ghost"
                    loading={busy === `drop:${n.key}`}
                    disabled={busy !== undefined}
                    onClick={() =>
                      run(`drop:${n.key}`, () => devicesNotificationsDismiss({ key: n.key, ...copyOf(n) }))
                    }
                  >
                    {t("a11y.notifications.dismiss")}
                  </Button>
                ) : null}
              </div>
              {(n.actions ?? [])
                .filter((a) => a.inputs?.length)
                .map((a) => (
                  <Reply key={a.index} n={n} action={a} onDone={notes.reload} />
                ))}
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}
