import { Button, Dialog, DialogContent, Field, Input, SettingsGroup, SettingsRow, SettingsSelect } from "@popcan/ui"
import { Globe, ShieldCheck } from "lucide-react"
import { useState } from "react"
import { linkDdnsName, linkDdnsRefresh, linkDdnsStatus, type DDNSStatus } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { dateTime } from "../lib/format"
import type { Settings } from "../lib/settings"
import { useQuery } from "../lib/use-query"
import { needsReauth } from "../shell/reauth"
import {
  addressKey,
  certErrorKey,
  claimProblem,
  claimReady,
  DDNS_DOMAIN,
  ddnsSummary,
  panelAddress,
  PROBE_PATH,
} from "./ddns-model"
import { Choice, Mono, Muted, TextSetting, Toggle, type Guarded } from "./settings-parts"

function Summary({ status }: { status: DDNSStatus | undefined }) {
  if (!status?.on) return t("ddns.row.description")
  const s = ddnsSummary(status)
  return s.tone === "bad" ? (
    <span role="alert" className="text-danger">
      {t(s.key)}
    </span>
  ) : (
    t(s.key)
  )
}

export function Ddns({ s, guarded, linkOn }: { s: Settings; guarded: Guarded; linkOn: boolean }) {
  const on = linkOn && s.get("link.ddns") === "true"
  const q = useQuery(`link-ddns-${on}`, () => linkDdnsStatus(), on ? 5_000 : 0)
  const st = q.data
  const [choosing, setChoosing] = useState(false)
  const label = t("news.link.relay.label")
  const address = panelAddress(st)
  const certError = certErrorKey(st?.certError)
  return (
    <>
      <SettingsGroup title={t("ddns.group.title")}>
        <SettingsRow icon={<Globe />} iconTone="ok" label={label} description={<Summary status={st} />}>
          <Toggle s={s} k="link.ddns" label={label} disabled={!linkOn} />
        </SettingsRow>
        {on && st?.identity ? (
          <>
            <SettingsRow
              label={t("ddns.name.label")}
              description={
                st.waiting ? (
                  t("ddns.name.waiting", { name: st.waiting })
                ) : address ? (
                  <a href={address} target="_blank" rel="noreferrer" dir="ltr" className="underline">
                    <Mono>{address}</Mono>
                  </a>
                ) : st.host ? (
                  <Mono>{st.host}</Mono>
                ) : (
                  t("ddns.status.name")
                )
              }
            >
              <div className="flex flex-wrap gap-2">
                {st.name && st.names.length > 1 ? (
                  <SettingsSelect
                    label={t("ddns.name.label")}
                    value={st.name}
                    onValueChange={(v) => void s.put("link.ddnsName", v).then(q.reload)}
                    options={st.names.map((n) => ({ value: n, label: n }))}
                  />
                ) : null}
                <Button size="sm" onClick={() => setChoosing(true)}>
                  {t("ddns.choose.open")}
                </Button>
                <Button size="sm" onClick={() => void guarded(() => linkDdnsRefresh().then(q.reload))}>
                  {t("ddns.refresh")}
                </Button>
              </div>
            </SettingsRow>
            <SettingsRow label={t("ddns.mode.label")} description={t("ddns.mode.description")}>
              <Choice
                s={s}
                k="link.ddnsMode"
                label={t("ddns.mode.label")}
                options={[
                  ["ddns", t("ddns.mode.ddns")],
                  ["cert", t("ddns.mode.cert")],
                ]}
              />
            </SettingsRow>
            {s.get("link.ddnsMode") === "ddns" ? (
              <>
                {st.addresses.map((a) => (
                  <SettingsRow
                    key={a.address}
                    label={<Mono>{a.address}</Mono>}
                    description={t(addressKey(a), { path: PROBE_PATH })}
                  />
                ))}
                <SettingsRow label={t("ddns.addresses.label")} description={t("ddns.addresses.description")}>
                  <TextSetting
                    s={s}
                    k="link.ddnsAddresses"
                    label={t("ddns.addresses.label")}
                    placeholder={t("ddns.addresses.placeholder")}
                  />
                </SettingsRow>
              </>
            ) : null}
            <SettingsRow label={t("ddns.listen.label")} description={t("ddns.listen.description")}>
              <TextSetting
                s={s}
                k="link.ddnsListen"
                label={t("ddns.listen.label")}
                placeholder={t("ddns.listen.placeholder")}
              />
            </SettingsRow>
            <SettingsRow
              icon={<ShieldCheck />}
              label={t("ddns.cert.label")}
              description={
                certError ? (
                  <span role="alert" className="text-danger">
                    {t(certError)}
                  </span>
                ) : st.certNotAfter ? (
                  t("ddns.cert.description", { date: dateTime(st.certNotAfter) })
                ) : (
                  t("ddns.cert.none")
                )
              }
            />
            <SettingsRow label={t("ddns.directory.label")} description={t("ddns.directory.description")}>
              <TextSetting s={s} k="link.ddnsAcme" label={t("ddns.directory.label")} />
            </SettingsRow>
          </>
        ) : null}
      </SettingsGroup>
      <Dialog open={choosing} onOpenChange={setChoosing}>
        {choosing ? (
          <ChooseName
            guarded={guarded}
            close={() => {
              setChoosing(false)
              s.reload()
              q.reload()
            }}
          />
        ) : null}
      </Dialog>
    </>
  )
}

function ChooseName({ guarded, close }: { guarded: Guarded; close: () => void }) {
  const [name, setName] = useState("")
  const [voucher, setVoucher] = useState("")
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<ReturnType<typeof claimProblem>>()
  const submit = () =>
    void guarded(async () => {
      setBusy(true)
      setProblem(undefined)
      try {
        await linkDdnsName({ name: name.trim().toLowerCase(), voucher: voucher.trim() })
        close()
      } catch (e) {
        if (needsReauth(e)) throw e
        setProblem(claimProblem(e))
      } finally {
        setBusy(false)
      }
    })
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={t("ddns.choose.title")}
      description={t("ddns.choose.description")}
      footer={
        <>
          <Button onClick={close}>{t("common.action.cancel")}</Button>
          <Button variant="primary" disabled={busy || !claimReady(name, voucher)} onClick={submit}>
            {t("ddns.choose.submit")}
          </Button>
        </>
      }
    >
      <Field label={t("ddns.choose.name")} description={t("ddns.choose.nameHelp", { domain: DDNS_DOMAIN })}>
        <Input
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          translate="no"
          dir="ltr"
          maxLength={63}
          value={name}
          onChange={(e) => setName(e.currentTarget.value)}
        />
      </Field>
      <Field label={t("ddns.choose.voucher")}>
        <Input
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          translate="no"
          dir="ltr"
          maxLength={512}
          value={voucher}
          onChange={(e) => setVoucher(e.currentTarget.value)}
        />
      </Field>
      {problem ? (
        <p role="alert">
          <Muted>{t(`ddns.choose.error.${problem}`)}</Muted>
        </p>
      ) : null}
    </DialogContent>
  )
}
