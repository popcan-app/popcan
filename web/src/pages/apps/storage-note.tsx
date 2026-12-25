import { Button, Callout } from "@popcan/ui"
import { useState } from "react"
import { devicesProfilesRestart, type DeviceAndroidProfile } from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"

export function lacksStorage(p: DeviceAndroidProfile): boolean {
  return p.user > 0 && p.running && p.storage === false
}

export function StorageNote({
  profile,
  name,
  reload,
}: {
  profile: DeviceAndroidProfile
  name: string
  reload: () => void
}) {
  const { busy, error, act } = useAct(reload)
  const [tried, setTried] = useState(false)
  if (!lacksStorage(profile)) return null
  return (
    <Callout tone="warn" role="status" title={t("apps.phone.profiles.noStorage", { name })}>
      <p>{t(tried ? "apps.phone.profiles.restarted" : "apps.phone.profiles.noStorageText")}</p>
      <div className="mt-2">
        <Button
          size="sm"
          loading={busy !== undefined}
          onClick={() =>
            act("restart", async () => {
              const p = await devicesProfilesRestart({ user: profile.user })
              setTried(lacksStorage(p))
            })
          }
        >
          {t("apps.phone.profiles.restart")}
        </Button>
      </div>
      <ErrorLine text={error} />
    </Callout>
  )
}
