import { Button, Callout, LoadError, RadioGroup, RadioGroupItem, Skeleton } from "@popcan/ui"
import { useState } from "react"
import {
  storeAccessGet,
  storeAccessSet,
  storeAccessSignInEnd,
  type AppOverview,
  type Device,
} from "../../../api/api.gen"
import { t } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import { useQuery } from "../../../lib/use-query"
import { accessChoices, accessFailed, accessOf, accessValue } from "../../store-access-model"
import { ErrorLine, useAct } from "../../../lib/act"
import { Title, useReloadOn } from "../parts"
import { SignInScreen } from "./sign-in-screen"

const LOOK_MS = 2_000

/** How Popcan Store talks to Google. What Google asks shows on a screen only the owner sees. */
export function StoreAccessPart({
  on,
  google,
  device,
  overview,
}: {
  on: boolean
  google: boolean
  device: Device
  overview: AppOverview
}) {
  const [picked, setPicked] = useState<string>()
  const [open, setOpen] = useState(false)
  const access = useQuery(
    `store-access:${on}`,
    async () => {
      if (!on) return undefined
      const a = await storeAccessGet()
      setOpen(a.signIn !== undefined)
      return a
    },
    on && open ? LOOK_MS : 0,
  )
  useReloadOn(overview, access.reload)
  const { busy, error, act } = useAct(() => {
    setPicked(undefined)
    access.reload()
  })
  const now = access.data
  const choose = (value: string) => {
    setPicked(value)
    act("choose", async () => {
      const a = await storeAccessSet(accessOf(value))
      setOpen(a.signIn !== undefined)
    })
  }
  return (
    <section className="grid min-w-0 gap-3" aria-busy={busy !== undefined || undefined}>
      <Title>{t("apps.phone.access.title")}</Title>
      {!on ? (
        <p className="text-sm text-muted-foreground">{t("apps.phone.access.needsOn")}</p>
      ) : access.error && !now ? (
        <LoadError {...kitProps.loadError} onRetry={access.reload} />
      ) : !now ? (
        <Skeleton className="h-40 w-full rounded-xl" />
      ) : now.signIn ? (
        <>
          <p className="text-sm text-muted-foreground">{t("apps.phone.access.signInText")}</p>
          <SignInScreen
            key={now.signIn.display}
            signIn={now.signIn}
            device={device}
            label={t("apps.phone.access.screen")}
          />
          <div>
            <Button loading={busy === "end"} onClick={() => act("end", () => storeAccessSignInEnd())}>
              {t("apps.phone.access.close")}
            </Button>
          </div>
        </>
      ) : (
        <>
          <p className="text-sm text-muted-foreground">{t("apps.phone.access.text")}</p>
          {now.failed && busy === undefined ? (
            <Callout tone="danger" role="alert" title={accessFailed(now.failed)} />
          ) : null}
          <RadioGroup
            variant="row"
            aria-label={t("apps.phone.access.label")}
            value={picked ?? accessValue(now)}
            onValueChange={choose}
            disabled={busy !== undefined}
          >
            {accessChoices(now, google).map((c) => (
              <RadioGroupItem key={c.value} value={c.value} label={c.label} description={c.description} />
            ))}
          </RadioGroup>
          {busy === "choose" ? (
            <p role="status" className="text-sm text-muted-foreground">
              {t("apps.phone.access.working")}
            </p>
          ) : null}
        </>
      )}
      <ErrorLine text={error} />
    </section>
  )
}
