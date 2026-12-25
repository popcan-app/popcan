import { defaultLook, lookAttributes, type LookScheme } from "@popcan/tokens/looks"
import {
  Button,
  SegmentedControl,
  SegmentedControlItem,
  WidgetView,
  facePlatforms,
  type FacePlatform,
  type WidgetSize,
} from "@popcan/ui"
import { Check } from "lucide-react"
import { useMemo, useState } from "react"
import { t } from "../i18n"
import { widgetProps } from "../i18n/kit-widgets.gen"
import { useHideInBackground } from "../lib/use-hiding"
import { concealed, tapped, tapsOf, withValue, type Taps } from "../lib/widget-face"
import { blockLabels, sizeLabels } from "../lib/widget-labels"
import { REVEAL_MS } from "../lib/widget-taps"
import type { CardProps } from "./card-props"
import { draftSecret, readPreview, type PreviewData } from "./preview-model"
import { Unreadable } from "./unreadable"

const SIZES = ["s", "m", "l", "w"] as const satisfies readonly WidgetSize[]
const SCHEMES = ["light", "dark"] as const satisfies readonly LookScheme[]
const PLATFORMS = ["web", "iphone", "android"] as const satisfies readonly FacePlatform[]
const platformNames = {
  web: "cards.widget.platforms.web",
  iphone: "cards.widget.platforms.iphone",
  android: "cards.widget.platforms.android",
} as const satisfies Record<FacePlatform, string>
const MAX_REASON = 300

type Saving = { state: "idle" | "busy" | "done" } | { state: "failed"; reason: string }

interface PreviewProps extends Pick<CardProps, "call" | "note"> {
  data: PreviewData
  scheme: LookScheme
}

function Preview({ data, scheme, call, note }: PreviewProps) {
  const only = SIZES.filter((s) => data.drawn[s])
  const sizes = only.length > 0 ? only : SIZES
  const [size, setSize] = useState<WidgetSize>(() => sizes.find((s) => s === data.widget.size) ?? sizes[0] ?? "s")
  const widget = data.drawn[size] ?? data.widget
  const [picked, setPicked] = useState<LookScheme>()
  const [platform, setPlatform] = useState<FacePlatform>("web")
  const [taps, setTaps] = useState<Taps>({})
  const [saving, setSaving] = useState<Saving>({ state: "idle" })
  const [now] = useState(() => Date.now())
  useHideInBackground(() => setTaps((old) => concealed(old)))
  const hasFace = widget.face !== undefined
  const onPhone = hasFace && platform !== "web"
  const canSave = data.canSave && call !== undefined

  const save = () => {
    if (!call || saving.state === "busy") return
    setSaving({ state: "busy" })
    call("widget_define", { id: data.id, definition: { ...data.draft, size } })
      .then(() => {
        setSaving({ state: "done" })
        note?.(`The owner saved the widget "${data.id}" from its preview card.`)
      })
      .catch((err: unknown) => {
        const reason = err instanceof Error ? err.message : String(err)
        setSaving({ state: "failed", reason: reason.slice(0, MAX_REASON) })
      })
  }

  return (
    <section
      className="grid min-w-0 gap-3 p-3"
      aria-label={t(data.stored ? "cards.widget.stored" : "cards.widget.draft")}
    >
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <SegmentedControl
          fold="never"
          aria-label={t("ui.widgetLookMenu.sizeLabel")}
          value={size}
          onValueChange={(v) => setSize(SIZES.find((s) => s === v) ?? size)}
        >
          {sizes.map((s) => (
            <SegmentedControlItem key={s} value={s}>
              {sizeLabels[s]}
            </SegmentedControlItem>
          ))}
        </SegmentedControl>
        <SegmentedControl
          fold="never"
          aria-label={t("cards.widget.theme")}
          value={picked ?? scheme}
          onValueChange={(v) => setPicked(SCHEMES.find((s) => s === v))}
        >
          <SegmentedControlItem value="light">{t("ui.appearancePanel.schemeLabels.light")}</SegmentedControlItem>
          <SegmentedControlItem value="dark">{t("ui.appearancePanel.schemeLabels.dark")}</SegmentedControlItem>
        </SegmentedControl>
        {hasFace && (
          <SegmentedControl
            fold="never"
            aria-label={t("cards.widget.platform")}
            value={platform}
            onValueChange={(v) => setPlatform(PLATFORMS.find((p) => p === v) ?? platform)}
          >
            {PLATFORMS.map((p) => (
              <SegmentedControlItem key={p} value={p}>
                {t(platformNames[p])}
              </SegmentedControlItem>
            ))}
          </SegmentedControl>
        )}
      </div>
      <div
        {...(picked ? lookAttributes(defaultLook[picked]) : {})}
        data-slot="widget-preview-stage"
        className={
          onPhone
            ? "flex min-w-0 justify-center overflow-x-auto rounded-xl bg-background p-3.5 text-foreground"
            : "grid min-w-0 auto-rows-42 grid-cols-2 gap-3.5 rounded-xl bg-background p-3.5 text-foreground sm:grid-cols-3"
        }
      >
        <WidgetView
          {...widgetProps.widgetCard}
          widget={widget}
          blockLabels={blockLabels}
          size={size}
          now={now}
          className={onPhone ? "shrink-0" : "h-full"}
          platform={platform}
          paged
          frame={onPhone ? facePlatforms[platform][size === "w" ? "m" : size] : undefined}
          values={hasFace ? tapsOf(taps, data.id, 0) : undefined}
          onAction={(_action, path, value) => {
            if (value) setTaps((old) => tapped(old, data.id, 0, widget, path, value))
          }}
          onReveal={(path) => {
            const secret = draftSecret(data.draft, path)
            setTaps((old) => withValue(old, data.id, 0, path, secret ? { secret } : { failed: true }))
            if (secret) setTimeout(() => setTaps((old) => concealed(old, data.id, path)), REVEAL_MS)
          }}
        />
      </div>
      <div className="grid min-w-0 gap-1 text-xs text-muted-foreground">
        {data.replaces && <p>{t("cards.widget.replaces", { id: data.id })}</p>}
        {data.stale && (
          <p className="text-warn [overflow-wrap:anywhere]" dir="auto">
            {t("cards.widget.stale", { reason: data.stale })}
          </p>
        )}
        {data.weather && <p>{t("weather.credit")}</p>}
        {data.hasActions && !data.stored && <p>{t("cards.widget.actionsNote")}</p>}
        {data.imagesLeftOut && <p>{t("cards.widget.imagesNote")}</p>}
        {!canSave && !data.stored && <p>{t("cards.widget.noSave")}</p>}
      </div>
      {canSave && (
        <div className="flex min-w-0 flex-wrap items-center gap-2.5">
          <Button variant="primary" loading={saving.state === "busy"} disabled={saving.state === "done"} onClick={save}>
            {t(data.replaces ? "cards.widget.replace" : "cards.widget.save")}
          </Button>
          <p role="status" className="flex min-w-0 items-center gap-1.5 text-sm [&_svg]:size-4">
            {saving.state === "done" && (
              <>
                <Check aria-hidden className="text-ok" />
                {t("cards.widget.saved")}
              </>
            )}
            {saving.state === "failed" && (
              <span dir="auto" className="min-w-0 text-danger [overflow-wrap:anywhere]">
                {t("cards.widget.saveFailed", { reason: saving.reason })}
              </span>
            )}
          </p>
        </div>
      )}
    </section>
  )
}

function pageScheme(): LookScheme {
  if (typeof document === "undefined") return "light"
  return document.documentElement.getAttribute("data-scheme") === "dark" ? "dark" : "light"
}

export function WidgetPreviewCard({ data, images, call, note }: CardProps) {
  const read = useMemo(() => readPreview(data, images), [data, images])
  if (!read) return <Unreadable />
  return <Preview data={read} scheme={pageScheme()} call={call} note={note} />
}
