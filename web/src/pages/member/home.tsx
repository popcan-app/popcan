import { CopyField, SecretValue } from "@popcan/ui"
import { useState } from "react"
import { meLoginShow, type Me, type MyApp, type PersonLogin, type ServerAppPage } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine, useAct } from "../../lib/act"
import { useCopied } from "../../lib/clipboard"
import { Act, Dlg } from "../settings/quiet"
import { Devices } from "./devices"
import { outside } from "./frame"
import { AppMark } from "./mark"
import { openPath } from "./paths"

const nothing = () => undefined

function LoginDialog({
  app,
  host,
  login,
  onClose,
}: {
  app: MyApp
  host: string
  login: PersonLogin
  onClose: () => void
}) {
  const { copied, onCopy } = useCopied()
  return (
    <Dlg
      onClose={onClose}
      title={t("member.app.login", { app: app.title })}
      description={t("member.app.loginHint", { app: app.title, host })}
    >
      <div className="grid gap-1.5">
        <span className="text-sm font-medium">{t("member.app.loginName")}</span>
        <CopyField
          {...kitProps.copyField}
          wrap
          label={t("member.app.loginName")}
          value={login.login}
          copied={copied === login.login}
          onCopy={onCopy}
        />
      </div>
      <div className="grid gap-1.5">
        <span className="text-sm font-medium">{t("member.app.loginPassword")}</span>
        <SecretValue
          {...kitProps.secretValue}
          label={t("member.app.loginPassword")}
          value={login.password}
          copied={copied === login.password}
          onCopy={onCopy}
        />
      </div>
    </Dlg>
  )
}

/** An app of several programs, each with a page of its own. */
type Mine = MyApp & { pages?: readonly ServerAppPage[] }

function PageList({ app }: { app: Mine }) {
  return (
    <ul aria-label={t("member.app.pages", { app: app.title })} className="grid px-4 pb-3">
      {app.pages?.map((p) => {
        const name = (
          <>
            <bdi className="font-medium [overflow-wrap:anywhere]">{p.title}</bdi>
            {p.program && <bdi className="text-sm text-muted-foreground">{p.program}</bdi>}
          </>
        )
        const row = "flex min-h-11 min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 rounded-sm py-2"
        return (
          <li key={p.service}>
            {p.up && app.works ? (
              <a
                href={p.path}
                {...outside}
                className={`${row} outline-hidden hover:underline focus-visible:outline-2 focus-visible:outline-ring`}
              >
                {name}
              </a>
            ) : (
              <div className={row}>
                {name}
                <span className="ms-auto text-sm text-muted-foreground">{t("member.app.pageDown")}</span>
              </div>
            )}
          </li>
        )
      })}
    </ul>
  )
}

function Card({ app, me }: { app: Mine; me: Me }) {
  const { host } = me
  const several = (app.pages?.length ?? 0) > 0
  const [devices, setDevices] = useState(false)
  const [login, setLogin] = useState<PersonLogin>()
  const { busy, error, act } = useAct(nothing)
  const inner = (
    <>
      <AppMark title={app.title} />
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span dir="auto" className="text-base font-medium [overflow-wrap:anywhere]">
          {app.title}
        </span>
        <span className="text-sm text-pretty text-muted-foreground">
          {app.address === ""
            ? t("member.app.noAddress", { host })
            : t(app.works ? "member.app.open" : "member.app.stopped", { host })}
        </span>
      </span>
    </>
  )
  const look = "flex min-h-18 min-w-0 items-center gap-4 rounded-2xl p-4"
  return (
    <li className="grid min-w-0 content-start gap-1 rounded-2xl bg-surface-2">
      {app.address === "" || several ? (
        <div className={look}>{inner}</div>
      ) : (
        <a
          href={openPath(app.id)}
          {...outside}
          className={`${look} outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring`}
        >
          {inner}
        </a>
      )}
      {several && app.address !== "" && <PageList app={app} />}
      {app.login ? (
        <div className="grid justify-items-start gap-1 px-4 pb-3">
          <Act
            variant="quiet"
            loading={busy !== undefined}
            aria-label={t("member.app.login", { app: app.title })}
            onClick={() => act("login", () => meLoginShow({ app: app.id }).then(setLogin))}
          >
            {t("member.app.loginShow")}
          </Act>
          <ErrorLine text={error} />
        </div>
      ) : null}
      {app.address !== "" ? (
        <div className="px-4 pb-3">
          <Act
            variant="quiet"
            aria-label={t("member.app.devicesOf", { app: app.title })}
            onClick={() => setDevices(true)}
          >
            {t("member.app.devices")}
          </Act>
        </div>
      ) : null}
      {devices && <Devices app={app} me={me} onClose={() => setDevices(false)} />}
      {login && <LoginDialog app={app} host={host} login={login} onClose={() => setLogin(undefined)} />}
    </li>
  )
}

export function MemberHome({ me, apps }: { me: Me; apps: readonly MyApp[] }) {
  const { name, host } = me
  return (
    <div className="mx-auto grid w-full max-w-190 content-start gap-7 px-4 pt-6 pb-14 md:px-8 md:pt-10">
      <div className="grid gap-2">
        <h2 dir="auto" className="text-3xl font-medium tracking-tight text-balance [overflow-wrap:anywhere]">
          {apps.length > 0 ? t("member.home.hello", { name }) : t("member.home.none")}
        </h2>
        <p className="text-base text-pretty text-muted-foreground">
          {apps.length > 0 ? t("member.home.text", { count: apps.length, host }) : t("member.home.noneText", { host })}
        </p>
      </div>
      {apps.length > 0 ? (
        <ul aria-label={t("member.home.title")} className="grid gap-4 md:grid-cols-2">
          {apps.map((a) => (
            <Card key={a.id} app={a} me={me} />
          ))}
        </ul>
      ) : null}
    </div>
  )
}
