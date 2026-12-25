import { AppearancePanel, Slider } from "@popcan/ui"
import type { LookId } from "@popcan/tokens/looks"
import { useState } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { resolveLook, syncLook } from "../../lib/look"
import { APPEARANCE_KEYS, DEFAULT_BLUR, sidebarWidth } from "../../lib/prefs"
import { useShellStatus } from "../../shell/status"
import type { BodyProps } from "./body"
import { Act, Group, Row, SettingFlip } from "./quiet"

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
      <AppearancePanel
        {...kitProps.appearancePanel}
        className="gap-5"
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
      <Group title={t("settings.appearance.details.title")}>
        <SettingFlip
          s={s}
          k="appearance.glass"
          label={t("settings.appearance.frosted.label")}
          hint={t("settings.appearance.frosted.description")}
          saved={shell.reload}
        />
        <Row label={t("settings.appearance.blur")} hint={px(shown)}>
          <Slider
            aria-label={t("settings.appearance.blur")}
            className="w-50 max-md:w-32"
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
        </Row>
        <Row
          label={t("settings.appearance.sidebarWidth.label")}
          hint={t("settings.appearance.sidebarWidth.description")}
          value={
            <span className="tabular-nums">
              {t("settings.appearance.sidebarWidth.value", { width: sidebarWidth(shell.data?.prefs) })}
            </span>
          }
        />
        <Row
          label={t("settings.appearance.reducedMotion.label")}
          hint={t("settings.appearance.reducedMotion.description")}
          value={t(reduced ? "settings.panel.appearance.on" : "settings.appearance.reducedMotion.value")}
        />
      </Group>
      <Act
        variant="quiet"
        className="-ms-2 justify-self-start"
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
      </Act>
    </>
  )
}
