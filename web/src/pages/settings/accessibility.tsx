import { A11yModeBadge } from "@popcan/ui"
import { Check } from "lucide-react"
import { useState } from "react"
import { a11yFixes } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { PROFILES, profileSettings, type Profile } from "../../lib/a11y-profiles"
import { attempt } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { useShellStatus } from "../../shell/status"
import type { BodyProps } from "./body"
import { Group, PageRow, SettingFlip, SettingPick } from "./quiet"
import { Reading } from "./reading"

function Profiles({ s, done }: { s: Settings; done: () => void }) {
  const [used, setUsed] = useState<Profile>()
  const use = (p: Profile) =>
    void attempt(async () => {
      for (const [k, v] of Object.entries(profileSettings(p))) await s.put(k, v)
      done()
      setUsed(p)
    })
  return (
    <Group
      title={t("settings.accessibility.profile.title")}
      description={t("settings.accessibility.profile.description")}
      className="[&>[data-slot=settings-group-box]]:border-b-0"
    >
      <ul className="grid min-w-0 grid-cols-2 gap-x-8 max-md:grid-cols-1">
        {PROFILES.map((p) => (
          <li key={p} className="min-w-0 border-b border-border">
            <button
              type="button"
              disabled={!s.ready}
              onClick={() => use(p)}
              className="flex min-h-16 w-full min-w-0 items-center gap-3 py-2.5 text-start focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-50"
            >
              <span className="grid min-w-0 flex-1 gap-0.5">
                <span className="text-sm font-medium">{t(`settings.accessibility.profile.${p}.label`)}</span>
                <span className="text-xs text-muted-foreground">
                  {t(`settings.accessibility.profile.${p}.description`)}
                </span>
              </span>
              {used === p && <Check aria-hidden className="size-4 shrink-0 text-ok" />}
            </button>
          </li>
        ))}
      </ul>
      <p role="status" className="text-sm text-muted-foreground not-empty:pt-3">
        {used &&
          t("settings.accessibility.profile.applied", { profile: t(`settings.accessibility.profile.${used}.label`) })}
      </p>
    </Group>
  )
}

export function Accessibility({ s }: BodyProps) {
  const { reload } = useShellStatus()
  const fixes = useQuery("a11y-fixes", () => a11yFixes()).data?.fixes?.length
  return (
    <>
      <Reading s={s} />
      <Profiles s={s} done={reload} />
      <Group title={t("settings.accessibility.display.title")}>
        <SettingPick
          s={s}
          k="a11y.density"
          label={t("settings.accessibility.density.label")}
          saved={reload}
          options={[
            ["compact", t("settings.accessibility.density.compact")],
            ["comfortable", t("settings.accessibility.density.comfortable")],
            ["large", t("settings.accessibility.density.large")],
          ]}
        />
        <SettingPick
          s={s}
          k="a11y.contrast"
          label={t("settings.accessibility.contrast.label")}
          hint={t("settings.accessibility.contrast.description")}
          saved={reload}
          options={[
            ["system", t("settings.accessibility.contrast.system")],
            ["standard", t("settings.accessibility.contrast.standard")],
            ["more", t("settings.accessibility.contrast.more")],
          ]}
        />
        <SettingPick
          s={s}
          k="a11y.reduceMotion"
          label={t("settings.accessibility.reduceMotion.label")}
          saved={reload}
          options={[
            ["system", t("settings.accessibility.reduceMotion.system")],
            ["on", t("settings.accessibility.reduceMotion.on")],
            ["off", t("settings.accessibility.reduceMotion.off")],
          ]}
        />
      </Group>
      <Group
        title={t("settings.accessibility.mode.title")}
        action={s.get("a11y.mode") === "on" ? <A11yModeBadge {...kitProps.a11yModeBadge} /> : undefined}
      >
        <SettingFlip
          s={s}
          k="a11y.mode"
          values={["on", "off"]}
          label={t("settings.accessibility.mode.label")}
          hint={t("settings.accessibility.mode.description")}
          saved={reload}
        />
        <SettingPick
          s={s}
          k="a11y.view"
          label={t("settings.accessibility.view.label")}
          hint={t("settings.accessibility.view.description")}
          saved={reload}
          options={[
            ["video", t("a11y.view.video")],
            ["text", t("a11y.view.text")],
            ["both", t("a11y.view.both")],
          ]}
        />
        <SettingFlip
          s={s}
          k="a11y.fullResolution"
          label={t("settings.accessibility.fullResolution.label")}
          hint={t("settings.accessibility.fullResolution.description")}
          saved={reload}
        />
      </Group>
      <Group title={t("settings.accessibility.hearing.title")}>
        <SettingFlip
          s={s}
          k="a11y.captions"
          label={t("settings.accessibility.captions.label")}
          hint={t("settings.accessibility.captions.description")}
          saved={reload}
        />
        <SettingFlip
          s={s}
          k="a11y.visualAlerts"
          label={t("settings.accessibility.visualAlerts.label")}
          hint={t("settings.accessibility.visualAlerts.description")}
          saved={reload}
        />
      </Group>
      <Group title={t("settings.map.more")}>
        <PageRow page="accessibility/keyboard" />
        <PageRow page="accessibility/voice" />
        <PageRow
          page="accessibility/fixes"
          value={fixes ? t("settings.accessibility.fixes.count", { count: fixes }) : undefined}
        />
        <PageRow page="accessibility/statement" />
      </Group>
    </>
  )
}
