import { useState } from "react"
import {
  serverAppsArrange,
  serverAppsSignin,
  type ServerAppDetail,
  type ServerAppOneSignIn,
  type ServerAppSetting,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import { listed } from "../machines/model"
import { Act, Dlg, Group, Quiet, Row } from "../settings/quiet"
import { Out, tried } from "./bits"
import { Password } from "./card"
import { works } from "./model"
import { OtherPassword } from "./own-account"

export type Arranged = "done" | "login" | "failed" | "waits"

/** How the row reads, nothing while there is no word for it. */
export function arrangedOf(is: ServerAppOneSignIn): Arranged | undefined {
  if (is.state === "waits" && is.code === "account") return "login"
  if (is.state === "fails" || is.settings.some((s) => s.state === "failed")) return "failed"
  if (is.settings.some((s) => s.state !== "done" && s.state !== "yours")) return "waits"
  return is.state === "on" || is.settings.length > 0 ? "done" : undefined
}

export const isBare = (is: ServerAppOneSignIn) => !is.way || (is.state !== "on" && is.state !== "fails")

const SETTING: Readonly<Record<ServerAppSetting["state"], MessageKey>> = {
  wanted: "serverapps.arranged.setting.waits",
  begun: "serverapps.arranged.setting.waits",
  done: "serverapps.arranged.setting.done",
  yours: "serverapps.arranged.setting.yours",
  failed: "serverapps.arranged.setting.failed",
}

function wayText(is: ServerAppOneSignIn): MessageKey | undefined {
  if (!is.way) return undefined
  if (is.state === "on") return "serverapps.arranged.accounts"
  if (is.state === "own") return "serverapps.arranged.own"
  if (is.state === "elsewhere") return "serverapps.arranged.elsewhere"
  return is.state === "waits" && is.code === "address" ? "serverapps.arranged.later" : undefined
}

function failedText(is: ServerAppOneSignIn): string {
  if (is.state === "fails") return t(failedSignIn(is))
  const names = is.settings.filter((s) => s.state === "failed").map((s) => s.says)
  return t("serverapps.arranged.failedSettings", { names: listed(names) })
}

function failedSignIn(is: ServerAppOneSignIn): MessageKey {
  if (is.way === "oidc" && is.members && is.open) return "serverapps.arranged.failedOpen"
  return is.way === "oidc" && is.members ? "serverapps.arranged.failedMembers" : "serverapps.arranged.failed"
}

function IfItFails({ app, form }: { app: string; form: string }) {
  const { login, secret } = useQuery(`server-app-signin:${app}`, () => serverAppsSignin({ app })).data ?? {}
  return (
    <>
      <Row
        label={t("serverapps.arranged.form")}
        hint={login ? t("serverapps.arranged.formAs", { login }) : t("serverapps.arranged.formText")}
      >
        <Out href={form}>{t("serverapps.arranged.page")}</Out>
      </Row>
      {secret && <Password app={app} name={secret} label={t("serverapps.card.password")} />}
    </>
  )
}

/** How the sign-in with Popcan and the first settings of an app are. */
export function SignInRow({ detail, reload }: { detail: ServerAppDetail; reload: () => void }) {
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const is = detail.oneSignIn
  if (!is || works(detail.job)) return null
  const how = arrangedOf(is)
  const way = wayText(is)
  if (!how && !way) return null
  const app = { id: detail.id, title: detail.title || detail.id }
  const again = (anew: boolean) => {
    setBusy(true)
    void tried(() => serverAppsArrange({ app: app.id }, anew ? { anew } : {}).finally(reload)).then(() =>
      setBusy(false),
    )
  }
  const label = t(
    how === "login" || !isBare(is)
      ? is.settings.length > 0 || how === "login"
        ? "serverapps.arranged.both"
        : "serverapps.app.signIn"
      : "serverapps.arranged.settings",
  )
  return (
    <section aria-label={label} className="grid min-w-0 gap-2">
      {how && (
        <Group>
          {how === "login" && (
            <Row label={label} hint={t("serverapps.arranged.needsLogin")}>
              <Act onClick={() => setAsking(true)}>{t("serverapps.arranged.enter")}</Act>
            </Row>
          )}
          {how === "failed" && (
            <Row label={label} hint={failedText(is)}>
              <Act loading={busy} onClick={() => again(false)}>
                {t("serverapps.job.again")}
              </Act>
            </Row>
          )}
          {how === "done" && <Row label={label} value={t("serverapps.arranged.done")} />}
          {how === "waits" && <Row label={label} value={t("serverapps.arranged.setting.waits")} />}
        </Group>
      )}
      <details className="min-w-0">
        <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
          {t("serverapps.app.details")}
        </summary>
        <Group>
          {way && (
            <Row label={t(way)} hint={is.state === "own" ? t("serverapps.arranged.ownHint") : undefined}>
              {is.state === "own" && (
                <Act loading={busy} onClick={() => again(true)}>
                  {t("serverapps.arranged.anew")}
                </Act>
              )}
            </Row>
          )}
          {is.settings.map((s) => (
            <Row key={s.name} label={<bdi>{s.says}</bdi>} value={t(SETTING[s.state])} />
          ))}
          {is.notJoined.length > 0 && (
            <Row
              label={t(is.way === "accounts" ? "serverapps.arranged.nameTaken" : "serverapps.arranged.notJoined")}
              value={<bdi>{is.notJoined.join(", ")}</bdi>}
            />
          )}
          {is.form && <IfItFails app={app.id} form={is.form} />}
        </Group>
        {is.way && <Quiet>{t("serverapps.arranged.learns")}</Quiet>}
      </details>
      {asking && (
        <Dlg title={t("serverapps.account.title", { title: app.title })} onClose={() => setAsking(false)}>
          <OtherPassword
            app={app}
            login=""
            onSaved={() => {
              setAsking(false)
              reload()
            }}
          />
        </Dlg>
      )}
    </section>
  )
}
