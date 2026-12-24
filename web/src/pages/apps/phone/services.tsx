import {
  Button,
  Callout,
  Dialog,
  DialogContent,
  LinkRow,
  LinkRowList,
  LoadError,
  SettingsGroup,
  SettingsRow,
  Skeleton,
  Switch,
} from "@popcan/ui"
import { useState } from "react"
import { agreementsDecide, agreementsGet, type AgreementView } from "../../../api/api.gen"
import { t } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import { dateTime } from "../../../lib/format"
import { navigate } from "../../../lib/router"
import { useQuery } from "../../../lib/use-query"
import { AgreementWords } from "../../agreement-text"
import { decideError, mustRead, nameOfService, stateLine, textOf } from "../../agreements-model"
import { phonePath } from "../../apps-model"
import { ErrorLine, useAct } from "../../../lib/act"
import { Page, useReloadOn } from "../parts"
import { StoreAccessPart } from "./access"
import { GoogleAccountsPart } from "./google"
import { NeedsPhone, PhoneHead, type PhoneProps } from "./parts"

const SAFETY_MS = 15_000

function acceptedLine(v: AgreementView): string {
  return v.acceptedVersion !== undefined && v.acceptedAt !== undefined
    ? t("apps.phone.services.accepted", { version: v.acceptedVersion, date: dateTime(v.acceptedAt) })
    : t("apps.phone.services.notAccepted")
}

function Read({
  view,
  busy,
  error,
  onAccept,
  onClose,
}: {
  view: AgreementView
  busy: boolean
  error: string | undefined
  onAccept: (() => void) | undefined
  onClose: () => void
}) {
  const text = textOf(view)
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("agreements.dialog.title", { name: nameOfService(view.service), version: view.version })}
        description={acceptedLine(view)}
        footer={
          onAccept && text ? (
            <>
              <Button onClick={onClose}>{t("common.action.cancel")}</Button>
              <Button variant="primary" loading={busy} onClick={onAccept}>
                {t("agreements.dialog.accept")}
              </Button>
            </>
          ) : (
            <Button onClick={onClose}>{t("common.action.close")}</Button>
          )
        }
      >
        {text ? <AgreementWords text={text} /> : null}
        <ErrorLine text={error} />
      </DialogContent>
    </Dialog>
  )
}

export function ServicesPage({ overview, live, device, reload }: PhoneProps) {
  const all = useQuery("agreements", () => agreementsGet(), SAFETY_MS)
  useReloadOn(overview, all.reload)
  const { busy, act } = useAct(all.reload)
  const [error, setError] = useState<string>()
  const [reading, setReading] = useState<{ service: AgreementView["service"]; accept: boolean }>()
  const services = all.data?.services ?? []
  const old = services.some((s) => s.state === "old-image")
  const set = (v: AgreementView, on: boolean) => {
    setError(undefined)
    act(v.service, () =>
      agreementsDecide({ choices: [on ? { service: v.service, on, version: v.version } : { service: v.service, on }] })
        .then(() => setReading(undefined))
        .catch((e: unknown) => setError(decideError(e))),
    )
  }
  const flip = (v: AgreementView) => (on: boolean) => {
    if (on && mustRead(v)) {
      setError(undefined)
      setReading({ service: v.service, accept: true })
    } else set(v, on)
  }
  const shown = services.find((s) => s.service === reading?.service)
  const google = services.find((s) => s.service === "microg")
  const store = services.find((s) => s.service === "store")
  return (
    <>
      <PhoneHead title={t("apps.phone.services.title")} />
      <Page>
        <p className="text-sm text-muted-foreground">{t("apps.phone.services.text")}</p>
        {live ? null : <NeedsPhone overview={overview} reload={reload} text={t("agreements.state.waiting")} />}
        {all.data?.leftover ? (
          <Callout tone="neutral" title={t("apps.phone.services.leftover")}>
            {t("apps.phone.services.leftoverText")}
          </Callout>
        ) : null}
        {old ? (
          <Callout
            tone="neutral"
            role="status"
            title={t("apps.phone.services.oldImage")}
            actions={
              <Button size="sm" onClick={() => navigate(phonePath())}>
                {t("apps.phone.services.toUpdate")}
              </Button>
            }
          >
            {t("apps.phone.services.oldImageText")}
          </Callout>
        ) : null}
        {all.error && !all.data ? (
          <LoadError {...kitProps.loadError} onRetry={all.reload} />
        ) : !all.data ? (
          <Skeleton className="h-40 w-full rounded-xl" />
        ) : (
          <>
            <SettingsGroup>
              {services.map((v) => (
                <SettingsRow key={v.service} label={nameOfService(v.service)} description={stateLine(v)}>
                  <Switch
                    aria-label={nameOfService(v.service)}
                    checked={v.on && !v.pending}
                    disabled={busy !== undefined || !textOf(v)}
                    onCheckedChange={flip(v)}
                  />
                </SettingsRow>
              ))}
            </SettingsGroup>
            <ErrorLine text={reading ? undefined : error} />
            <LinkRowList>
              {services.map((v) => (
                <LinkRow
                  key={v.service}
                  label={nameOfService(v.service)}
                  description={acceptedLine(v)}
                  action={t("apps.phone.services.read")}
                  onClick={() => setReading({ service: v.service, accept: false })}
                />
              ))}
            </LinkRowList>
            {google?.state === "on" ? (
              <p className="text-sm text-muted-foreground">{t("apps.phone.services.restart")}</p>
            ) : null}
            <StoreAccessPart
              on={store?.state === "on" && live}
              google={google?.state === "on"}
              device={device}
              overview={overview}
            />
            <GoogleAccountsPart on={google?.state === "on" && live} device={device} overview={overview} />
          </>
        )}
      </Page>
      {shown && reading ? (
        <Read
          view={shown}
          busy={busy !== undefined}
          error={error}
          onAccept={reading.accept || shown.pending ? () => set(shown, true) : undefined}
          onClose={() => setReading(undefined)}
        />
      ) : null}
    </>
  )
}
