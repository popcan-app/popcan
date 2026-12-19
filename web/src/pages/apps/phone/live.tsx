import { AppAccessRow, Panel, SettingsSelect } from "@popcan/ui"
import { t } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import { AGENT_FPS, fpsChoices, VIEWER_FPS } from "../../../lib/devices-model"
import { useSettings } from "../../../lib/settings"
import { ErrorLine, Title, useAct } from "../parts"

const ROWS = [
  { key: "screen.viewerFps", list: VIEWER_FPS, label: "apps.phone.live.viewer", text: "apps.phone.live.viewerText" },
  { key: "screen.agentFps", list: AGENT_FPS, label: "apps.phone.live.agent", text: "apps.phone.live.agentText" },
] as const

export function LiveScreenPanel() {
  const s = useSettings()
  const { busy, error, act } = useAct(s.reload)
  return (
    <Panel as="section" padding="lg" className="gap-3" aria-busy={!s.ready || undefined}>
      <Title>{t("apps.phone.live.title")}</Title>
      <p className="text-sm text-muted-foreground">{t("apps.phone.live.text")}</p>
      <div>
        {ROWS.map((r) => (
          <AppAccessRow
            {...kitProps.appAccessRow}
            key={r.key}
            label={t(r.label)}
            description={t(r.text)}
            control={
              <SettingsSelect
                label={t(r.label)}
                value={s.get(r.key) || undefined}
                disabled={!s.ready || busy !== undefined}
                onValueChange={(v) => act(r.key, () => s.put(r.key, v))}
                options={fpsChoices(r.list, s.get(r.key)).map((n) => ({
                  value: String(n),
                  label: t("apps.phone.live.fps", { count: n }),
                }))}
              />
            }
          />
        ))}
      </div>
      <ErrorLine text={error} />
    </Panel>
  )
}
