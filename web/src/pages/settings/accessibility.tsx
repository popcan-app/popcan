import { A11yModeBadge, Button, SettingsGroup, SettingsNote, SettingsRow } from "@popcan/ui"
import { Accessibility as AccessibilityIcon } from "lucide-react"
import { useId } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { PROFILES, profileSettings, type Profile } from "../../lib/a11y-profiles"
import { announce } from "../../lib/announcer"
import type { Settings } from "../../lib/settings"
import { useShellStatus } from "../../shell/status"
import { Choice, Toggle } from "./parts"
import { Reading } from "./reading"
import type { BodyProps } from "./body"
import { PartLinks } from "./links"
import { Ear, Eye, Mic, Type } from "lucide-react"
import type { ReactNode } from "react"

const PROFILE_ICONS: Record<Profile, ReactNode> = {
  screenReader: <Ear aria-hidden />,
  switch: <Eye aria-hidden />,
  voice: <Mic aria-hidden />,
  largeText: <Type aria-hidden />,
}

function Profiles({ s, done }: { s: Settings; done: () => void }) {
  const id = useId()
  const use = (p: Profile) =>
    void attempt(async () => {
      for (const [k, v] of Object.entries(profileSettings(p))) await s.put(k, v)
      done()
      announce(t("settings.accessibility.profile.applied", { profile: t(`settings.accessibility.profile.${p}.label`) }))
    })
  return (
    <SettingsGroup title={t("settings.accessibility.profile.title")}>
      <SettingsNote icon={<AccessibilityIcon />}>{t("settings.accessibility.profile.description")}</SettingsNote>
      <ul className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(14rem,100%),1fr))] gap-3 p-3">
        {PROFILES.map((p) => (
          <li key={p} className="grid min-w-0 content-start gap-1.5">
            <Button variant="flat" disabled={!s.ready} aria-describedby={`${id}-${p}`} onClick={() => use(p)}>
              {PROFILE_ICONS[p]}
              {t(`settings.accessibility.profile.${p}.label`)}
            </Button>
            <p id={`${id}-${p}`} className="text-xs text-muted-foreground">
              {t(`settings.accessibility.profile.${p}.description`)}
            </p>
          </li>
        ))}
      </ul>
    </SettingsGroup>
  )
}

export function Accessibility({ s }: BodyProps) {
  const shell = useShellStatus()
  const panel = (k: string) => (v: string) => void attempt(() => s.put(k, v).then(shell.reload))
  return (
    <>
      <Profiles s={s} done={shell.reload} />
      <SettingsGroup title={t("settings.accessibility.mode.title")}>
        <SettingsRow
          label={t("settings.accessibility.mode.label")}
          description={t("settings.accessibility.mode.description")}
        >
          <span className="flex min-w-0 flex-wrap items-center justify-end gap-2">
            {s.get("a11y.mode") === "on" ? <A11yModeBadge {...kitProps.a11yModeBadge} /> : null}
            <Toggle s={s} k="a11y.mode" label={t("settings.accessibility.mode.label")} onChange={panel("a11y.mode")} />
          </span>
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.view.label")}
          description={t("settings.accessibility.view.description")}
        >
          <Choice
            s={s}
            k="a11y.view"
            label={t("settings.accessibility.view.label")}
            onChange={panel("a11y.view")}
            options={[
              ["video", t("a11y.view.video")],
              ["text", t("a11y.view.text")],
              ["both", t("a11y.view.both")],
            ]}
          />
        </SettingsRow>
      </SettingsGroup>
      <Reading s={s} />
      <SettingsGroup title={t("settings.accessibility.display.title")}>
        <SettingsRow
          label={t("settings.accessibility.density.label")}
          description={t("settings.accessibility.density.description")}
        >
          <Choice
            s={s}
            k="a11y.density"
            label={t("settings.accessibility.density.label")}
            onChange={panel("a11y.density")}
            options={[
              ["compact", t("settings.accessibility.density.compact")],
              ["comfortable", t("settings.accessibility.density.comfortable")],
              ["large", t("settings.accessibility.density.large")],
            ]}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.contrast.label")}
          description={t("settings.accessibility.contrast.description")}
        >
          <Choice
            s={s}
            k="a11y.contrast"
            label={t("settings.accessibility.contrast.label")}
            onChange={panel("a11y.contrast")}
            options={[
              ["system", t("settings.accessibility.contrast.system")],
              ["standard", t("settings.accessibility.contrast.standard")],
              ["more", t("settings.accessibility.contrast.more")],
            ]}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.reduceMotion.label")}
          description={t("settings.accessibility.reduceMotion.description")}
        >
          <Choice
            s={s}
            k="a11y.reduceMotion"
            label={t("settings.accessibility.reduceMotion.label")}
            onChange={panel("a11y.reduceMotion")}
            options={[
              ["system", t("settings.accessibility.reduceMotion.system")],
              ["on", t("settings.accessibility.reduceMotion.on")],
              ["off", t("settings.accessibility.reduceMotion.off")],
            ]}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.fullResolution.label")}
          description={t("settings.accessibility.fullResolution.description")}
        >
          <Toggle
            s={s}
            k="a11y.fullResolution"
            label={t("settings.accessibility.fullResolution.label")}
            onChange={panel("a11y.fullResolution")}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.accessibility.hearing.title")}>
        <SettingsRow
          label={t("settings.accessibility.captions.label")}
          description={t("settings.accessibility.captions.description")}
        >
          <Toggle
            s={s}
            k="a11y.captions"
            label={t("settings.accessibility.captions.label")}
            onChange={panel("a11y.captions")}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.visualAlerts.label")}
          description={t("settings.accessibility.visualAlerts.description")}
        >
          <Toggle
            s={s}
            k="a11y.visualAlerts"
            label={t("settings.accessibility.visualAlerts.label")}
            onChange={panel("a11y.visualAlerts")}
          />
        </SettingsRow>
      </SettingsGroup>
      <PartLinks
        parts={["accessibility/keyboard", "accessibility/voice", "accessibility/fixes", "accessibility/statement"]}
      />
    </>
  )
}
