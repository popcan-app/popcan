import {
  Button,
  Callout,
  DeviceStage,
  Empty,
  LinkRow,
  LinkRowList,
  LoadError,
  Skeleton,
  StageOverlay,
} from "@popcan/ui"
import { useState } from "react"
import {
  googleAccountsList,
  googleAccountsRemove,
  googleAccountsSignIn,
  googleAccountsSignInEnd,
  type AppOverview,
  type Device,
  type GoogleAccounts,
  type GoogleSignIn,
} from "../../../api/api.gen"
import { t } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import { useDeviceStream } from "../../../lib/device-stream"
import { useQuery } from "../../../lib/use-query"
import { arrived } from "../../agreements-model"
import { DeviceScreen } from "../../device-screen"
import { ErrorLine, Title, useAct, useReloadOn } from "../parts"
import { Confirm } from "./parts"

const LOOK_MS = 3_000

function SignInScreen({ signIn, device }: { signIn: GoogleSignIn; device: Device }) {
  const stream = useDeviceStream(signIn.display, true, device.features.includes("screen"))
  const label = t("apps.phone.google.screen")
  return (
    <div className="h-[min(44rem,75dvh)] min-w-0 overflow-hidden rounded-xl">
      <DeviceStage
        label={label}
        aspectRatio={signIn.width / signIn.height}
        overlay={
          stream.status === "live" ? undefined : (
            <StageOverlay
              {...kitProps.stageOverlay}
              state={stream.status === "closed" ? "reconnecting" : "connecting"}
            />
          )
        }
      >
        <DeviceScreen stream={stream} label={t("apps.screen.touch", { name: label })} keys />
      </DeviceStage>
    </div>
  )
}

/** Closes the sign-in itself once the account is there. Asking again reads the same screen when the page was left. */
async function look(before: readonly string[] | undefined): Promise<GoogleAccounts & { added?: string }> {
  const now = await googleAccountsList()
  const added = before && now.signIn ? arrived(before, now.accounts) : undefined
  if (!added) return now
  await googleAccountsSignInEnd()
  return { accounts: now.accounts, added }
}

export function GoogleAccountsPart({ on, device, overview }: { on: boolean; device: Device; overview: AppOverview }) {
  const [before, setBefore] = useState<readonly string[]>()
  const [added, setAdded] = useState<string>()
  const [removing, setRemoving] = useState<string>()
  const list = useQuery(
    `google-accounts:${on}`,
    async () => {
      if (!on) return undefined
      const l = await look(before)
      if (l.added) {
        setAdded(l.added)
        setBefore(undefined)
      } else if (l.signIn && !before) setBefore(l.accounts)
      return l
    },
    on && before ? LOOK_MS : 0,
  )
  useReloadOn(overview, list.reload)
  const { busy, error, act } = useAct(list.reload)
  const accounts = list.data?.accounts ?? []
  const signIn = list.data?.signIn
  const closed = before !== undefined && list.data !== undefined && !signIn && busy === undefined
  const start = () => {
    setAdded(undefined)
    act("sign-in", async () => {
      await googleAccountsSignIn()
      setBefore(accounts)
    })
  }
  const end = () =>
    act("end", async () => {
      await googleAccountsSignInEnd()
      setBefore(undefined)
    })
  return (
    <section className="grid min-w-0 gap-3">
      <Title>{t("apps.phone.google.title")}</Title>
      {added ? <Callout tone="neutral" role="status" title={t("apps.phone.google.added", { email: added })} /> : null}
      {!on ? (
        <p className="text-sm text-muted-foreground">{t("apps.phone.google.needsOn")}</p>
      ) : list.error && !list.data ? (
        <LoadError {...kitProps.loadError} onRetry={list.reload} />
      ) : !list.data ? (
        <Skeleton className="h-16 w-full rounded-xl" />
      ) : signIn ? (
        <>
          <p className="text-sm text-muted-foreground">{t("apps.phone.google.signInText")}</p>
          <SignInScreen key={signIn.display} signIn={signIn} device={device} />
          <div>
            <Button loading={busy === "end"} onClick={end}>
              {t("common.action.close")}
            </Button>
          </div>
        </>
      ) : (
        <>
          {closed ? <p className="text-sm text-muted-foreground">{t("apps.phone.google.closed")}</p> : null}
          {accounts.length > 0 ? (
            <LinkRowList>
              {accounts.map((email) => (
                <LinkRow
                  key={email}
                  label={email}
                  action={t("common.action.remove")}
                  disabled={busy !== undefined}
                  onClick={() => setRemoving(email)}
                />
              ))}
            </LinkRowList>
          ) : (
            <Empty title={t("apps.phone.google.empty")} description={t("apps.phone.google.emptyText")} />
          )}
          <div>
            <Button variant="primary" loading={busy === "sign-in"} onClick={start}>
              {t("apps.phone.google.add")}
            </Button>
          </div>
        </>
      )}
      <ErrorLine text={error} />
      {removing ? (
        <Confirm
          danger
          title={t("apps.phone.google.removeTitle", { email: removing })}
          text={t("apps.phone.google.removeText")}
          label={t("common.action.remove")}
          onConfirm={() => {
            setAdded(undefined)
            setRemoving(undefined)
            act("remove", () => googleAccountsRemove({ email: removing }))
          }}
          onClose={() => setRemoving(undefined)}
        />
      ) : null}
    </section>
  )
}
