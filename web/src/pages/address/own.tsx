import { Field, Input, TextButton } from "@popcan/ui"
import { Collapse } from "@popcan/ui/motion"
import { ChevronDown } from "lucide-react"
import { useRef, useState } from "react"
import { addressGet, tunnelGet, type AddressAddressNow } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { navigate } from "../../lib/router"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import type { BodyProps } from "../settings/body"
import { settingsPath } from "../settings/map"
import { isHere, nameOf, pagesProblem, panelProblem, placeOf, proxyOk } from "./address-model"
import { Act, PageHead, Text, Unread } from "./bits"
import { startCheck } from "./check"
import { MoveDialog, Moved } from "./moving"
import { saveAddresses, type Addresses } from "./save"
import { tunnelView } from "./tunnel-model"

function Line({
  label,
  description,
  value,
  onChange,
  error,
  placeholder,
}: {
  label: string
  description: string
  value: string
  onChange: (v: string) => void
  error?: string
  placeholder: string
}) {
  return (
    <Field
      label={<span className="text-sm font-medium text-foreground">{label}</span>}
      description={description}
      error={error}
      className="gap-y-2"
    >
      <Input
        dir="ltr"
        autoComplete="off"
        autoCapitalize="none"
        spellCheck={false}
        translate="no"
        inputMode="url"
        className="min-h-10 max-md:min-h-11"
        value={value}
        placeholder={placeholder}
        onChange={(e) => onChange(e.currentTarget.value.trim())}
      />
    </Field>
  )
}

function Form({ s, now }: { s: Settings; now: AddressAddressNow }) {
  const place = placeOf(now)
  const saved: Addresses = {
    panel: s.get("server.origin"),
    pages: s.get("server.pagesOrigin"),
    proxy: s.get("server.proxy"),
  }
  const [start] = useState(saved)
  const [a, setA] = useState(start)
  const [asked, setAsked] = useState(false)
  const [more, setMore] = useState(start.proxy !== "")
  const [moving, setMoving] = useState<"ask" | "moved">()
  const [busy, setBusy] = useState(false)
  const form = useRef<HTMLFormElement>(null)
  const port = String(place.port)
  const pagesPort = String(place.port + 1)
  const panelBad = panelProblem(a.panel)
  const pagesBad = pagesProblem(a.pages, a.panel, window.location.hostname)
  const proxyBad = !proxyOk(a.proxy)
  const set = (key: keyof Addresses) => (value: string) => setA((was) => ({ ...was, [key]: value }))
  const moves = isHere(start.panel, window.location.origin) && nameOf(start.panel) !== nameOf(a.panel)

  const save = () => {
    setBusy(true)
    void attempt(() => saveAddresses(saved, a)).then((ok) => {
      setBusy(false)
      s.reload()
      if (!ok) {
        setMoving(undefined)
        return
      }
      startCheck(a.pages ? ["panel", "pages"] : ["panel"])
      if (moves) setMoving("moved")
      else navigate(settingsPath("address"))
    })
  }

  return (
    <form
      ref={form}
      noValidate
      className="grid min-w-0 gap-8"
      onSubmit={(e) => {
        e.preventDefault()
        if (panelBad || pagesBad || proxyBad) {
          setAsked(true)
          if (proxyBad) setMore(true)
          requestAnimationFrame(() => form.current?.querySelector<HTMLElement>("[aria-invalid=true]")?.focus())
        } else if (moves) setMoving("ask")
        else save()
      }}
    >
      <div className="grid max-w-lg gap-6">
        <Line
          label={t("settings.address.form.panel.label")}
          description={t("settings.address.form.panel.hint", { port })}
          placeholder="https://popcan.example.com"
          value={a.panel}
          onChange={set("panel")}
          error={
            asked && (panelBad === "empty" || panelBad === "wrong")
              ? t(`settings.address.form.panel.${panelBad}`)
              : undefined
          }
        />
        <Line
          label={t("settings.address.form.pages.label")}
          description={t("settings.address.form.pages.hint", { port: pagesPort })}
          placeholder="https://pages.example.com"
          value={a.pages}
          onChange={set("pages")}
          error={asked && pagesBad && pagesBad !== "empty" ? t(`settings.address.form.pages.${pagesBad}`) : undefined}
        />
        <div className="grid gap-3">
          <TextButton
            tone="inherit"
            aria-expanded={more}
            onClick={() => setMore(!more)}
            className="min-h-7 justify-self-start text-sm text-muted-foreground max-md:min-h-11"
          >
            {t("common.action.more")}
            <ChevronDown aria-hidden className={more ? "rotate-180" : undefined} />
          </TextButton>
          <Collapse open={more}>
            <Line
              label={t("settings.address.form.proxy.label")}
              description={t("settings.address.form.proxy.hint")}
              placeholder="192.0.2.7"
              value={a.proxy}
              onChange={set("proxy")}
              error={asked && proxyBad ? t("settings.address.form.proxy.wrong") : undefined}
            />
          </Collapse>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Act type="submit" variant="neutral" loading={busy}>
          {t("settings.address.form.save")}
        </Act>
        <Act onClick={() => navigate(settingsPath("address"))}>{t("common.action.cancel")}</Act>
      </div>
      <Text className="border-t border-border pt-5 text-sm">
        {t("settings.address.form.guide")}{" "}
        <TextButton onClick={() => navigate(settingsPath("address/guide"))} className="inline max-md:py-3">
          {t("settings.address.form.guideLink")}
        </TextButton>
      </Text>
      {moving === "ask" ? (
        <MoveDialog
          from={start.panel}
          to={a.panel}
          using
          busy={busy}
          place={place}
          onClose={() => setMoving(undefined)}
          onMove={save}
        />
      ) : null}
      {moving === "moved" ? (
        <Moved moving={{ to: a.panel, open: true }} place={place} onStay={() => navigate(settingsPath("address"))} />
      ) : null}
    </form>
  )
}

export function OwnDomain({ s, now }: BodyProps) {
  const address = useQuery("address", () => addressGet())
  const tunnel = useQuery("tunnel", () => tunnelGet())
  const carried = tunnel.data && tunnelView(tunnel.data, now) !== "off"
  return (
    <div className="grid min-w-0 gap-8">
      <PageHead title={t("settings.map.addressOwn.label")} text={t("settings.address.form.text")} />
      {carried ? (
        <div className="grid gap-4">
          <Text>{t("settings.address.form.tunnel")}</Text>
          <Act variant="neutral" className="justify-self-start" onClick={() => navigate(settingsPath("address"))}>
            {t("settings.address.form.back")}
          </Act>
        </div>
      ) : s.ready && address.data && (tunnel.data || tunnel.error) ? (
        <Form s={s} now={address.data} />
      ) : (
        <Unread of={[address]} />
      )}
    </div>
  )
}
