import { Field, Input } from "@popcan/ui"
import { useState } from "react"
import {
  addressApps,
  tunnelApps,
  tunnelAppsAgain,
  type AddressAppsNow,
  type AddressOneAppAddress,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt, ErrorLine } from "../../lib/act"
import { when } from "../../lib/format"
import { navigate } from "../../lib/router"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { AddressDialog } from "../server-apps/address-dialog"
import type { BodyProps } from "../settings/body"
import { settingsPath } from "../settings/map"
import { Ask, Dlg, DlgActions } from "../settings/quiet"
import { hostOf } from "./address-model"
import { Act, AddressRow, Row, Rows, Section, StatusLine, Text, Unread } from "./bits"
import { startCheck, useChecking } from "./check"
import { saidByTunnel } from "./tunnel-model"

const POLL = 5_000
const APPS_PORT = 8082
const FORM = "apps-token"

const asked = (run: () => Promise<unknown>) =>
  attempt(() => run().catch((e: unknown) => Promise.reject(saidByTunnel(e))))

function TokenDialog({ onClose }: { onClose: () => void }) {
  const [token, setToken] = useState("")
  const [busy, setBusy] = useState(false)
  const save = () => {
    setBusy(true)
    void asked(() => tunnelAppsAgain({ token: token.trim() })).then((ok) => {
      setBusy(false)
      if (ok) onClose()
    })
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("settings.address.cf.again.title")}
      description={t("settings.address.apps.problem.token")}
      footer={
        <DlgActions
          onCancel={onClose}
          form={FORM}
          label={t("common.action.save")}
          busy={busy}
          disabled={!token.trim()}
        />
      }
    >
      <form
        id={FORM}
        onSubmit={(e) => {
          e.preventDefault()
          save()
        }}
      >
        <Field label={t("settings.address.cf.again.label")} description={t("settings.address.cf.again.hint")}>
          <Input
            type="password"
            autoComplete="off"
            dir="ltr"
            maxLength={512}
            value={token}
            onChange={(e) => setToken(e.currentTarget.value)}
          />
        </Field>
      </form>
    </Dlg>
  )
}

function found(app: AddressOneAppAddress, port: number): string[] {
  const host = hostOf(app.address ?? "")
  return (app.check?.problems ?? []).map((p) =>
    p === "otherPort"
      ? t("settings.address.apps.wrongPort", { host, port: String(port) })
      : t(`settings.address.fail.${p}.brief`, { host }),
  )
}

function OneApp({ app, now, port }: { app: AddressOneAppAddress; now: number; port: number }) {
  if (!app.address)
    return (
      <Row label={app.title}>
        <span className="text-muted-foreground">
          {app.state === "making"
            ? t("settings.address.apps.making")
            : app.taken
              ? t("settings.address.apps.lost", { host: app.taken })
              : t(app.state === "taken" ? "settings.address.apps.reserved" : "settings.address.apps.none")}
        </span>
      </Row>
    )
  const bad = found(app, port)
  const { check } = app
  return (
    <AddressRow
      label={app.title}
      address={app.address}
      note={
        <>
          {bad.map((line) => (
            <span key={line} className="block text-danger">
              {line}
            </span>
          ))}
          {bad.length > 0
            ? null
            : check
              ? `${t("settings.address.check.works")}, ${when(check.at, now)}`
              : t("settings.address.check.never")}
          {app.taken ? <span className="block">{t("settings.address.apps.other", { host: app.taken })}</span> : null}
        </>
      }
    />
  )
}

function Tunnelled({ at, reload }: { at: AddressAppsNow; reload: () => void }) {
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState(false)
  const on = at.way === "cloudflare"
  const { zone = "", below = "" } = at
  const turn = () => {
    setAsking(false)
    setBusy(true)
    void asked(() => tunnelApps({ on: !on })).then(() => {
      setBusy(false)
      reload()
    })
  }
  return (
    <Section title={t("settings.address.apps.cf.title")}>
      <Text>
        {at.leaving
          ? t("settings.address.apps.cf.leaving")
          : on
            ? t("settings.address.apps.cf.on")
            : zone
              ? t("settings.address.apps.cf.offer", { zone })
              : t("settings.address.apps.cf.none")}
      </Text>
      {on || (zone && !at.leaving) ? <Text className="text-sm">{t("settings.address.apps.beside")}</Text> : null}
      {on ? (
        <Act variant="danger-ghost" className="-ms-4 justify-self-start" loading={busy} onClick={() => setAsking(true)}>
          {t("settings.address.apps.cf.take")}
        </Act>
      ) : zone ? (
        <Act variant="neutral" className="justify-self-start" loading={busy} onClick={turn}>
          {t("settings.address.apps.cf.give")}
        </Act>
      ) : (
        <Act className="-ms-4 justify-self-start" onClick={() => navigate(settingsPath("address/cloudflare"))}>
          {t("settings.map.cloudflare.label")}
        </Act>
      )}
      <Ask
        open={asking}
        onClose={() => setAsking(false)}
        title={t("settings.address.apps.cf.takeTitle")}
        description={t("settings.address.apps.cf.takeText", { below })}
        confirm={t("settings.address.apps.cf.take")}
        onConfirm={turn}
      />
    </Section>
  )
}

function Body({ s, now, at, reload }: { s: Settings; now: number; at: AddressAppsNow; reload: () => void }) {
  const [editing, setEditing] = useState(false)
  const [token, setToken] = useState(false)
  const checking = useChecking(reload)
  const port = at.port ?? APPS_PORT
  const { way, below = "", problems } = at
  const needsToken = problems.includes("token") || problems.includes("rights")
  const open = at.apps.filter((a) => a.address)
  const well = way !== "none" && problems.length === 0
  return (
    <>
      <StatusLine status={checking ? "busy" : well ? "ok" : way === "none" ? "off" : "warn"}>
        {checking
          ? t("settings.address.check.running")
          : way === "here"
            ? t("settings.address.apps.here")
            : way === "ports"
              ? t("settings.address.apps.ports", { address: at.example ?? "" })
              : way === "none"
                ? t("settings.address.apps.off")
                : t("settings.address.apps.named", { below })}
      </StatusLine>
      {problems.map((p) => (
        <ErrorLine
          key={p}
          text={
            p === "ports" && at.used
              ? t("settings.address.apps.portsUsed", { used: String(at.used) })
              : t(`settings.address.apps.problem.${p}`)
          }
        />
      ))}
      {problems.includes("public") ? (
        <Act variant="neutral" className="justify-self-start" onClick={() => navigate(settingsPath("address"))}>
          {t("serverapps.action.secure")}
        </Act>
      ) : null}
      {needsToken || way === "cloudflare" ? (
        <div className="flex flex-wrap gap-2">
          {needsToken ? (
            <Act variant="neutral" onClick={() => setToken(true)}>
              {t("settings.address.apps.cf.token")}
            </Act>
          ) : null}
          <Act onClick={() => void asked(() => tunnelAppsAgain({})).then(reload)}>
            {t("settings.address.apps.again")}
          </Act>
        </div>
      ) : null}
      <Section title={t("settings.address.apps.list")}>
        {at.apps.length > 0 ? (
          <Rows>
            {at.apps.map((a) => (
              <OneApp key={a.app} app={a} now={now} port={port} />
            ))}
          </Rows>
        ) : (
          <Text>{t("settings.address.apps.empty")}</Text>
        )}
        {open.length > 0 ? (
          <Act
            className="-ms-4 justify-self-start"
            loading={checking}
            onClick={() => startCheck(open.map(({ app }) => ({ app })))}
          >
            {t("settings.address.check.run")}
          </Act>
        ) : null}
        <Text className="text-sm">{t("settings.address.apps.who")}</Text>
        <Act className="-ms-4 justify-self-start" onClick={() => navigate(settingsPath("people"))}>
          {t("settings.address.apps.people")}
        </Act>
      </Section>
      <Tunnelled at={at} reload={reload} />
      {way === "cloudflare" ? null : (
        <Section title={t("settings.address.apps.own.title")}>
          <Text>{t("settings.address.apps.own.text", { port: String(port) })}</Text>
          <Act variant="neutral" className="justify-self-start" disabled={!s.ready} onClick={() => setEditing(true)}>
            {t(way === "own" ? "settings.address.check.edit" : "settings.address.apps.own.set")}
          </Act>
        </Section>
      )}
      {editing ? (
        <AddressDialog
          s={s}
          onClose={() => {
            setEditing(false)
            reload()
          }}
        />
      ) : null}
      {token ? (
        <TokenDialog
          onClose={() => {
            setToken(false)
            reload()
          }}
        />
      ) : null}
    </>
  )
}

/** How the apps on the server are reached, and what is missing. */
export function AppNames({ s, now }: BodyProps) {
  const q = useQuery("address-apps", () => addressApps(), POLL)
  return (
    <div className="grid min-w-0 gap-9">
      {q.data ? <Body s={s} now={now} at={q.data} reload={q.reload} /> : <Unread of={[q]} />}
    </div>
  )
}
