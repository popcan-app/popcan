import { Button, SettingsRow } from "@popcan/ui"
import { useState } from "react"
import { addressCheck, addressCheckResult, type AddressResult } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { type AddressKind, pagesAddressOk, problemKey, proxyOk, sayHello } from "./address-model"
import { Mono, TextSetting } from "../settings/parts"

const WAIT = 8_000

interface Checked {
  kind: AddressKind
  address: string
  result: AddressResult
}

async function check(kind: AddressKind, address: string): Promise<Checked> {
  const { ticket, url } = await addressCheck({ kind })
  await sayHello(() => new WebSocket(url), WAIT)
  return { kind, address, result: await addressCheckResult({ ticket }) }
}

function Found({ found }: { found: Checked }) {
  const { problems, host = "", proxy = "" } = found.result
  return (
    <SettingsRow
      label={<Mono>{found.address}</Mono>}
      description={
        problems.length === 0 ? (
          t("settings.network.check.ok")
        ) : (
          <span className="grid gap-1 text-danger">
            {problems.map((p) => (
              <span key={p} className="[overflow-wrap:anywhere]">
                {t(problemKey(p, found.kind), { host, proxy })}
              </span>
            ))}
          </span>
        )
      }
    />
  )
}

export function OtherAddresses({ s }: { s: Settings }) {
  const [busy, setBusy] = useState(false)
  const [found, setFound] = useState<Checked[]>([])
  const panel = s.get("server.origin")
  const pages = s.get("server.pagesOrigin")
  const run = () => {
    setBusy(true)
    setFound([])
    void attempt(async () => {
      const saved = [
        ["panel", panel],
        ["pages", pages],
      ] as const
      setFound(await Promise.all(saved.filter(([, a]) => a).map(([kind, a]) => check(kind, a))))
    }).then(() => setBusy(false))
  }
  return (
    <>
      <SettingsRow
        label={t("settings.network.pagesAddress.label")}
        description={t("settings.network.pagesAddress.description")}
      >
        <TextSetting
          s={s}
          k="server.pagesOrigin"
          label={t("settings.network.pagesAddress.label")}
          placeholder="https://pages.example.com"
          problem={(v) =>
            pagesAddressOk(v, panel, window.location.hostname) ? undefined : t("settings.network.pagesAddress.invalid")
          }
        />
      </SettingsRow>
      <SettingsRow label={t("settings.network.proxy.label")} description={t("settings.network.proxy.description")}>
        <TextSetting
          s={s}
          k="server.proxy"
          label={t("settings.network.proxy.label")}
          problem={(v) => (proxyOk(v) ? undefined : t("settings.network.proxy.invalid"))}
        />
      </SettingsRow>
      <SettingsRow label={t("settings.network.check.label")} description={t("settings.network.check.description")}>
        <Button size="sm" disabled={busy || !(panel || pages)} onClick={run}>
          {busy ? t("settings.network.check.running") : t("settings.network.check.run")}
        </Button>
      </SettingsRow>
      <div role="status">
        {found.map((f) => (
          <Found key={f.kind} found={f} />
        ))}
      </div>
    </>
  )
}
