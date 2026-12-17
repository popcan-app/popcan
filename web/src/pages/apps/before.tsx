import { AppAccessRow, Panel } from "@popcan/ui"
import { useState } from "react"
import { appsRules, appsRulesSet, devicesPrefsGet } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { GROUPS, listOf, type Group, type Level } from "../../lib/app-settings"
import { useSettings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { askedGroups, asksBackground } from "../apps-model"
import { levelsOf, startLevel, type Grants } from "../store-model"
import { Title } from "./parts"

export interface StartChoices {
  levels: Partial<Record<Group, Level>>
  agents?: "may" | "me"
}

const NO_CHOICES: StartChoices = { levels: {} }

export function useStartChoices(app: string) {
  const [kept, setKept] = useState<{ app: string; choices: StartChoices }>()
  return {
    choices: kept?.app === app ? kept.choices : NO_CHOICES,
    onChange: (choices: StartChoices) => setKept({ app, choices }),
  }
}

/** Says what agents may do before the app is there, so none can open it in between. */
export async function saveAgents(app: string, choices: StartChoices): Promise<void> {
  if (choices.agents) await appsRulesSet({ app }, { act: "open", level: choices.agents === "me" ? "never" : "allow" })
}

export function chosenLevels(choices: StartChoices): Record<string, string> | undefined {
  return Object.keys(choices.levels).length > 0 ? { ...choices.levels } : undefined
}

function useGrants(): Grants {
  const settings = useSettings()
  const prefs = useQuery("device-prefs:apps", () => devicesPrefsGet())
  const own = prefs.data?.grantPermissions ?? "default"
  return {
    all: own === "default" ? !settings.ready || settings.get("apps.grantAll") === "true" : own === "all",
    exclude: listOf(settings.get("apps.grantExclude"), GROUPS).flatMap((g) => GROUPS.filter((x) => x === g)),
  }
}

export function BeforeItStarts({
  app,
  permissions,
  choices,
  onChange,
  disabled,
  profile,
}: {
  app: string
  permissions: readonly string[]
  choices: StartChoices
  onChange: (next: StartChoices) => void
  disabled?: boolean
  /** It goes to an Android profile, where permissions can not be set from here */
  profile?: boolean
}) {
  const grants = useGrants()
  const rules = useQuery(`apps:rules:${app}`, () => appsRules({ app }))
  const background = asksBackground(permissions)
  const groups = profile ? [] : askedGroups(permissions)
  const closed = rules.data?.rules.find((r) => r.act === "open")?.effective === "never"
  return (
    <Panel as="section" padding="lg" className="gap-3" aria-disabled={disabled}>
      <Title>{t("apps.before.title")}</Title>
      {profile ? <p className="text-sm text-muted-foreground">{t("apps.before.profileText")}</p> : null}
      <div>
        {groups.map((group) => (
          <AppAccessRow
            {...kitProps.appAccessRow}
            key={group}
            layout="stacked"
            label={t(`apps.permission.${group}`)}
            description={t(`apps.hint.${group}`)}
            options={levelsOf(group, background).map((l) => ({ value: l, label: t(`apps.level.${l}`) }))}
            value={choices.levels[group] ?? startLevel(group, background, grants)}
            onValueChange={(v) => {
              const level = levelsOf(group, background).find((l) => l === v)
              if (level) onChange({ ...choices, levels: { ...choices.levels, [group]: level } })
            }}
            pending={disabled}
          />
        ))}
        <AppAccessRow
          {...kitProps.appAccessRow}
          layout="stacked"
          label={t("apps.before.agents")}
          description={t("apps.before.agentsText")}
          options={[
            { value: "may", label: t("apps.before.may") },
            { value: "me", label: t("apps.before.me") },
          ]}
          value={choices.agents ?? (closed ? "me" : "may")}
          onValueChange={(v) => onChange({ ...choices, agents: v === "me" ? "me" : "may" })}
          pending={disabled}
        />
      </div>
    </Panel>
  )
}
