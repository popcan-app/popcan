import { CopyField, Field, Input } from "@popcan/ui"
import { useState } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copy } from "../../lib/act"
import { ChooseField, Dlg, DlgActions } from "../settings/quiet"
import { readOverride } from "./model"
import { putBelow, type Insert } from "./outline"

const FORM = "server-file-use"

type Json = Record<string, unknown>
const inside = (v: Json, key: string): Json => {
  const found = v[key]
  return typeof found === "object" && found !== null && !Array.isArray(found) ? (found as Json) : {}
}

export const lineFor = (path: string, to: string) => `./files/${path}:${to}:ro`

const plainText = (line: string) => (/^[\w./:-]+$/.test(line) ? line : JSON.stringify(line))

/** Where the line goes in a file of YAML. */
export const mountIn = (compose: string, service: string, line: string): Insert | undefined =>
  putBelow(compose, ["services", service, "volumes"], [`- ${plainText(line)}`])

/** The changes of the owner with the line in them, however they are written. */
export function mountInOwn(override: string | undefined, service: string, line: string): string | undefined {
  const own = readOverride(override)
  if (!own) {
    const put = mountIn(override ?? "", service, line)
    return put && (override ?? "").slice(0, put.at) + put.text + (override ?? "").slice(put.at)
  }
  const services = inside(own, "services")
  const program = inside(services, service)
  const before = program["volumes"]
  if (before !== undefined && !Array.isArray(before)) return undefined
  const volumes = [...((before as unknown[] | undefined) ?? []), line]
  return `${JSON.stringify({ ...own, services: { ...services, [service]: { ...program, volumes } } }, null, 2)}\n`
}

const targetFits = (to: string) => /^\/[^:\s][^:]*$/.test(to) && !to.endsWith("/")

/** Asks which program gets a file, and where it finds it. */
export function UseDialog({
  path,
  services,
  own,
  onUse,
  onClose,
}: {
  path: string
  services: readonly string[]
  /** The line goes into the changes of the owner */
  own: boolean
  /** Says whether the line could be written */
  onUse: (service: string, line: string) => boolean
  onClose: () => void
}) {
  const [service, setService] = useState(services[0] ?? "")
  const [to, setTo] = useState(`/etc/${path.split("/").at(-1) ?? ""}`)
  const [missed, setMissed] = useState(false)
  const [byHand, setByHand] = useState(services.length === 0)
  const line = lineFor(path, to)
  return (
    <Dlg
      onClose={onClose}
      title={t("serverapps.use.title", { name: path })}
      description={t(own ? "serverapps.use.textOwn" : "serverapps.use.text")}
      footer={<DlgActions onCancel={onClose} form={FORM} label={t("serverapps.use.do")} disabled={byHand} />}
    >
      <form
        id={FORM}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (!targetFits(to)) setMissed(true)
          else if (onUse(service, line)) onClose()
          else setByHand(true)
        }}
      >
        {services.length > 1 && (
          <Field label={t("serverapps.use.service")}>
            <ChooseField
              label={t("serverapps.use.service")}
              value={service}
              onValueChange={setService}
              options={services.map((value) => ({ value, label: value }))}
            />
          </Field>
        )}
        <Field
          label={t("serverapps.use.to")}
          description={t("serverapps.use.toHint")}
          error={missed && !targetFits(to) ? t("serverapps.use.toBad") : undefined}
        >
          <Input
            dir="ltr"
            autoCapitalize="off"
            autoComplete="off"
            spellCheck={false}
            value={to}
            onChange={(e) => setTo(e.target.value)}
          />
        </Field>
        {byHand && (
          <div role="alert" className="grid min-w-0 gap-2 text-sm">
            <p>{t("serverapps.use.byHand")}</p>
            <CopyField
              {...kitProps.copyField}
              label={t("serverapps.use.line")}
              value={`- ${line}`}
              onCopy={(text) => copy(text)}
              wrap
            />
          </div>
        )}
      </form>
    </Dlg>
  )
}
