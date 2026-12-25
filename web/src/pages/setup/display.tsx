import { applyAppearance, findLook } from "@popcan/tokens/looks"
import { Button, Popover, PopoverContent, PopoverTrigger, SegmentedControl, SegmentedControlItem } from "@popcan/ui"
import { Type } from "lucide-react"
import { useEffect } from "react"
import { t } from "../../i18n"
import type { Look } from "./model"

/** Shows these choices at once, before there is an account that could keep them. */
export function useLook(look: Look | undefined): void {
  const { large, contrast, still } = look ?? {}
  useEffect(() => {
    if (large === undefined) return
    const root = document.documentElement
    applyAppearance(root, {
      density: large ? "large" : root.dataset.density === "compact" ? "compact" : "comfortable",
      contrast: contrast ? "more" : root.dataset.contrast === "normal" ? "normal" : "auto",
    })
    root.setAttribute("data-reduce-motion", still ? "on" : "system")
  }, [large, contrast, still])
}

export type Theme = "light" | "dark"

export const shownTheme = (): Theme =>
  findLook(document.documentElement.getAttribute("data-look") ?? "")?.scheme === "dark" ? "dark" : "light"

function Line({
  label,
  value,
  options,
  onChange,
}: {
  label: string
  value: string
  options: readonly (readonly [string, string])[]
  onChange: (value: string) => void
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <span className="text-base">{label}</span>
      <SegmentedControl
        aria-label={label}
        value={value}
        onValueChange={onChange}
        className="[&_[role=radio]]:min-h-8 [&_[role=radio]]:px-3 max-lg:[&_[role=radio]]:min-h-11"
      >
        {options.map(([v, text]) => (
          <SegmentedControlItem key={v} value={v}>
            {text}
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
    </div>
  )
}

export function Display({
  look,
  theme,
  onLook,
  onTheme,
}: {
  look: Look
  theme: Theme
  onLook: (change: Partial<Look>) => void
  onTheme: (theme: Theme) => void
}) {
  const standard = t("setup.display.standard")
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="ghost" className="-me-3 min-h-10 rounded-xl px-3 text-base max-lg:min-h-11 [&_svg]:size-4">
          <Type aria-hidden />
          {t("setup.display.title")}
        </Button>
      </PopoverTrigger>
      <PopoverContent
        align="end"
        aria-label={t("setup.display.title")}
        className="grid w-84 max-w-[calc(100vw-2rem)] gap-3 p-4"
      >
        <Line
          label={t("setup.display.size")}
          value={String(look.large)}
          options={[
            ["false", standard],
            ["true", t("setup.display.large")],
          ]}
          onChange={(v) => onLook({ large: v === "true" })}
        />
        <Line
          label={t("setup.display.contrast")}
          value={String(look.contrast)}
          options={[
            ["false", standard],
            ["true", t("setup.display.more")],
          ]}
          onChange={(v) => onLook({ contrast: v === "true" })}
        />
        <Line
          label={t("setup.display.motion")}
          value={String(look.still)}
          options={[
            ["false", standard],
            ["true", t("setup.display.none")],
          ]}
          onChange={(v) => onLook({ still: v === "true" })}
        />
        <Line
          label={t("setup.display.theme")}
          value={theme}
          options={[
            ["light", t("setup.display.light")],
            ["dark", t("setup.display.dark")],
          ]}
          onChange={(v) => onTheme(v === "dark" ? "dark" : "light")}
        />
      </PopoverContent>
    </Popover>
  )
}
