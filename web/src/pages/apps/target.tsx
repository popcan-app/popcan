import { Panel, RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useState } from "react"
import { deviceGet, devicesProfilesCreate, devicesProfilesList } from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import { MAIN, NEW_PROFILE, targetUser } from "../store-model"
import { Title } from "./parts"

const MAX_USER = 999

/** The places on the phone a new app can go. Phones without profiles have one, so there is nothing to choose. */
export function useTargets(wanted: boolean, has: readonly number[]) {
  const device = useQuery("device", () => deviceGet())
  const able = wanted && device.data?.features.includes("profiles") === true
  const profiles = useQuery(`apps:profiles:${able}`, () => (able ? devicesProfilesList() : Promise.resolve([])))
  const [value, setValue] = useState(MAIN)
  const list = (profiles.data ?? []).filter((p) => p.user > 0 && p.user <= MAX_USER && !has.includes(p.user))
  return {
    value,
    setValue,
    choices: able
      ? [
          { value: MAIN, label: t("apps.store.target.main") },
          ...list.map((p) => ({ value: String(p.user), label: p.name || t("apps.profile.item", { id: p.user }) })),
          {
            value: NEW_PROFILE,
            label: t("apps.store.target.new"),
            description: t("apps.store.target.newText"),
          },
        ]
      : [],
    /** The profiles to name to the server. A new one is made once, also when the install is tried again. */
    users: async (name: string): Promise<number[] | undefined> => {
      if (value !== NEW_PROFILE) return targetUser(value)
      const made = await devicesProfilesCreate({ name: name.slice(0, 64).replace(/[\uD800-\uDBFF]$/, "") })
      setValue(String(made.user))
      profiles.reload()
      return [made.user]
    },
  }
}

export function Target({ targets, disabled }: { targets: ReturnType<typeof useTargets>; disabled: boolean }) {
  if (targets.choices.length === 0) return null
  return (
    <Panel as="section" padding="lg" className="gap-3">
      <Title>{t("apps.store.target.title")}</Title>
      <RadioGroup
        aria-label={t("apps.store.target.title")}
        value={targets.value}
        onValueChange={targets.setValue}
        disabled={disabled}
      >
        {targets.choices.map((c) => (
          <RadioGroupItem key={c.value} {...c} />
        ))}
      </RadioGroup>
    </Panel>
  )
}
