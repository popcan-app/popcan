import { Switch, Tag } from "@popcan/ui"
import type { ServerAppInclude } from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { Row } from "../settings/quiet"
import { Section } from "./bits"
import { needsText, unmetOf } from "./include-model"

const idOf = (part: string) => `include-${part}`

/** Leads to the first switch that would give a part what it needs. */
export function toNeeds(x: ServerAppInclude) {
  const [first] = x.needs
  if (first) document.getElementById(idOf(first))?.focus()
}

function Part({
  x,
  all,
  onUse,
}: {
  x: ServerAppInclude
  all: readonly ServerAppInclude[]
  onUse?: (id: string, use: boolean) => void
}) {
  const lacks = unmetOf(all).some((u) => u.id === x.id)
  const memory = x.memory > 0 ? t("serverapps.include.memory", { memory: bytes(x.memory) }) : undefined
  return (
    <Row
      label={
        <span className="inline-flex max-w-full flex-wrap items-center gap-x-2">
          <bdi className="[overflow-wrap:anywhere]">{x.name}</bdi>
          {x.program && <bdi className="text-xs font-normal text-muted-foreground">{x.program}</bdi>}
          {x.new && <Tag tone="outline">{t("serverapps.include.new")}</Tag>}
        </span>
      }
      hint={
        <>
          <span dir="auto" className="block text-pretty">
            {x.text}
          </span>
          {lacks && (
            <span className="block font-medium text-foreground">
              {t("serverapps.include.needs", { names: needsText(all, x) })}
            </span>
          )}
        </>
      }
      value={memory}
    >
      {onUse ? (
        <Switch
          id={idOf(x.id)}
          aria-label={x.name}
          checked={x.use}
          onCheckedChange={(use) => onUse(x.id, use)}
          className="max-md:before:-inset-3.5"
        />
      ) : (
        <span className="text-sm">{t(x.use ? "serverapps.include.isOn" : "serverapps.include.isOff")}</span>
      )}
    </Row>
  )
}

/** What of an app can be switched on and off. Without onUse it only says how it is. */
export function Include({
  include,
  title,
  sum,
  onUse,
}: {
  include: readonly ServerAppInclude[]
  title: string
  sum?: string
  onUse?: (id: string, use: boolean) => void
}) {
  if (include.length === 0) return null
  return (
    <Section title={title}>
      <div className="grid min-w-0 gap-3">
        <div className="divide-y divide-border border-y border-border">
          {include.map((x) => (
            <Part key={x.id} x={x} all={include} onUse={onUse} />
          ))}
        </div>
        {sum && (
          <p role="status" className="text-sm text-muted-foreground">
            {sum}
          </p>
        )}
      </div>
    </Section>
  )
}
