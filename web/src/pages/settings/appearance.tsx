import { AppearancePanel, Button, SettingsGroup, SettingsRow, Slider } from "@popcan/ui"
import type { LookId } from "@popcan/tokens/looks"
import { useState } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { resolveLook, syncLook } from "../../lib/look"
import { APPEARANCE_KEYS, DEFAULT_BLUR, sidebarWidth } from "../../lib/prefs"
import { useShellStatus } from "../../shell/status"
import { Muted, Toggle } from "./parts"
import type { BodyProps } from "./body"

const px = (value: number) => t("settings.appearance.unit.px", { value })

export function Appearance({ s }: BodyProps) {
  const shell = useShellStatus()
  const setting = s.get("appearance.look") || "system"
  const dark = window.matchMedia("(prefers-color-scheme: dark)").matches
  const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches
  const stored = Number(s.get("appearance.blur"))
  const [blur, setBlur] = useState<number | null>(null)
  const shown = blur ?? (Number.isFinite(stored) && s.get("appearance.blur") !== "" ? stored : DEFAULT_BLUR)
  const save = (k: string, v: string) => attempt(() => s.put(k, v).then(shell.reload))
  const set = async (v: string) => {
    syncLook(v)
    if (!(await save("appearance.look", v))) syncLook(setting)
  }
  const glass = s.get("appearance.glass") !== "false"
  return (
    <>
      <SettingsGroup title={t("settings.appearance.look.title")}>
        <AppearancePanel
          {...kitProps.appearancePanel}
          className="p-3"
          look={resolveLook(setting, dark)}
          onLookChange={(next: LookId) => void set(next)}
          followSystem={setting === "system"}
          onFollowSystemChange={(on) => void set(on ? "system" : resolveLook("system", dark))}
          followSystemLabel={t("settings.appearance.followSystem.label")}
          followSystemDescription={t("settings.appearance.followSystem.description")}
          lookLabel={null}
          looksLabel={t("settings.appearance.look.label")}
          disabled={!s.ready}
        />
      </SettingsGroup>
      <SettingsGroup title={t("settings.appearance.glass.title")}>
        <SettingsRow
          label={t("settings.appearance.frosted.label")}
          description={t("settings.appearance.frosted.description")}
        >
          <Toggle
            s={s}
            k="appearance.glass"
            label={t("settings.appearance.frosted.label")}
            onChange={(v) => void save("appearance.glass", v)}
          />
        </SettingsRow>
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 px-3 py-2">
          <span className="min-w-0 truncate text-sm leading-snug font-medium">{t("settings.appearance.blur")}</span>
          <output aria-hidden className="text-xs text-muted-foreground tabular-nums">
            {px(shown)}
          </output>
          <Slider
            aria-label={t("settings.appearance.blur")}
            className="col-span-full"
            min={0}
            max={40}
            step={1}
            value={[shown]}
            disabled={!s.ready || !glass}
            onValueChange={([next]) => setBlur(next ?? DEFAULT_BLUR)}
            onValueCommit={([next]) =>
              void save("appearance.blur", String(next ?? DEFAULT_BLUR)).then(() => setBlur(null))
            }
            valueText={px}
          />
        </div>
      </SettingsGroup>
      <SettingsGroup title={t("settings.appearance.motion.title")}>
        <SettingsRow
          label={t("settings.appearance.reducedMotion.label")}
          description={t("settings.appearance.reducedMotion.description")}
        >
          <Muted>{reduced ? t("settings.panel.appearance.on") : t("settings.appearance.reducedMotion.value")}</Muted>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.appearance.layout.title")}>
        <SettingsRow
          label={t("settings.appearance.sidebarWidth.label")}
          description={t("settings.appearance.sidebarWidth.description")}
        >
          <span className="text-sm tabular-nums">
            {t("settings.appearance.sidebarWidth.value", { width: sidebarWidth(shell.data?.prefs) })}
          </span>
        </SettingsRow>
      </SettingsGroup>
      <div className="flex min-w-0 flex-wrap gap-2">
        <Button
          size="sm"
          disabled={!s.ready}
          onClick={() =>
            void attempt(async () => {
              await Promise.all(APPEARANCE_KEYS.map((k) => s.reset(k)))
              syncLook("system")
              shell.reload()
            })
          }
        >
          {t("settings.appearance.reset")}
        </Button>
      </div>
    </>
  )
}
