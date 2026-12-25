import { Button, Checkbox, Field, Input, SettingsSelect } from "@popcan/ui"
import { Collapse } from "@popcan/ui/motion"
import { TriangleAlert } from "lucide-react"
import { useId, useRef, useState, type FormEvent } from "react"
import { mcpServiceCreate, mcpServiceUpdate, type McpReadyTool, type McpService } from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine, errorText } from "../../lib/act"
import { navigate } from "../../lib/router"
import { Page } from "./bits"
import {
  addressOf,
  chosenTools,
  codeOf,
  fixLabel,
  goodReceivers,
  grouped,
  inputOf,
  MAX_SERVICES,
  newPath,
  readFollows,
  readyWords,
  riskOf,
  servicePath,
  servicesPath,
  slugOf,
  valuesOf,
  type Values,
} from "./model"

export interface Choices {
  calendars: readonly string[]
  boxes: ReadonlyMap<string, string>
}

const KINDS = ["card", "ticket", "order", "subscription", "receipt", "giftcard", "pass", "promo", "offer"] as const

const ANY = "~any"

interface Option {
  value: string
  label: string
}

function optionsOf(fix: string, choices: Choices): { any: string; options: Option[] } | undefined {
  if (fix === "calendar")
    return {
      any: t("services.fix.calendarAny"),
      options: choices.calendars.map((value) => ({ value, label: value })),
    }
  if (fix === "mailbox")
    return {
      any: t("services.fix.mailboxAny"),
      options: [...choices.boxes].map(([value, label]) => ({ value, label })),
    }
  if (fix === "favorites")
    return { any: t("services.fix.favoritesAny"), options: [{ value: "true", label: t("services.fix.favoritesOnly") }] }
  if (fix === "kind")
    return {
      any: t("services.fix.kindAny"),
      options: KINDS.map((value) => ({ value, label: t(`wallet.kind.${value}`) })),
    }
  return undefined
}

const PLACEHOLDERS = {
  query: "services.fix.queryAny",
  to: "services.fix.toAny",
  subject: "services.fix.subjectAny",
} as const

function Fix({
  tool,
  fix,
  title,
  value,
  choices,
  error,
  onValue,
}: {
  tool: string
  fix: string
  title: string
  value: string
  choices: Choices
  error?: string
  onValue: (value: string) => void
}) {
  const label = fixLabel(tool, fix)
  const select = optionsOf(fix, choices)
  if (select) {
    const known = !value || select.options.some((o) => o.value === value)
    return (
      <Field label={label}>
        <SettingsSelect
          label={t("services.fix.for", { fix: label, tool: title })}
          className="min-h-8 w-full max-w-none"
          value={value || ANY}
          onValueChange={(next) => onValue(next === ANY ? "" : next)}
          options={[{ value: ANY, label: select.any }, ...select.options, ...(known ? [] : [{ value, label: value }])]}
        />
      </Field>
    )
  }
  return (
    <Field label={label} error={error}>
      <Input
        type={fix === "to" ? "email" : "text"}
        multiple={fix === "to"}
        dir={fix === "to" ? "ltr" : "auto"}
        maxLength={200}
        placeholder={Object.hasOwn(PLACEHOLDERS, fix) ? t(PLACEHOLDERS[fix as keyof typeof PLACEHOLDERS]) : undefined}
        value={value}
        onChange={(e) => onValue(e.target.value)}
      />
    </Field>
  )
}

function ToolChoice({
  tool,
  on,
  values,
  hidden,
  note,
  choices,
  badReceiver,
  onToggle,
  onValue,
}: {
  tool: McpReadyTool
  on: boolean
  values: Readonly<Record<string, string>>
  hidden: readonly string[]
  note?: string
  choices: Choices
  badReceiver: boolean
  onToggle: (on: boolean) => void
  onValue: (fix: string, value: string) => void
}) {
  const id = useId()
  const { title, about } = readyWords(tool)
  const fixes = tool.fixes.filter((fix) => !hidden.includes(fix))
  return (
    <div className="border-b border-border">
      <div className="flex min-h-13 min-w-0 items-center gap-3.5 py-2.5">
        <Checkbox
          id={id}
          className="before:-inset-3.5"
          checked={on}
          onCheckedChange={(next) => onToggle(next === true)}
        />
        <label htmlFor={id} className="grid min-w-0 flex-1 cursor-pointer gap-px">
          <span className="text-sm font-medium">{title}</span>
          <span className="text-xs text-muted-foreground">{about}</span>
          {on && note && <span className="text-xs text-warn">{note}</span>}
        </label>
      </div>
      <Collapse open={on && fixes.length > 0}>
        <div className="grid grid-cols-2 gap-x-4 gap-y-3 ps-7.5 pe-0.5 pt-1 pb-5 max-md:grid-cols-1">
          {fixes.map((fix) => (
            <Fix
              key={fix}
              tool={tool.name}
              fix={fix}
              title={title}
              value={values[fix] ?? ""}
              choices={choices}
              error={fix === "to" && badReceiver ? t("services.build.error.address") : undefined}
              onValue={(value) => onValue(fix, value)}
            />
          ))}
        </div>
      </Collapse>
    </div>
  )
}

/** Puts a service together from Popcan's own tools, or changes one that was. */
export function Builder({
  service,
  services,
  ready,
  choices,
  origin,
  onSaved,
}: {
  service?: McpService
  services: readonly McpService[]
  ready: readonly McpReadyTool[]
  choices: Choices
  origin: string
  onSaved: () => void
}) {
  const [name, setName] = useState(service?.title ?? "")
  const [chosen, setChosen] = useState<readonly string[]>(
    () => service?.tools.flatMap((tool) => tool.ready ?? []) ?? [],
  )
  const [values, setValues] = useState<Values>(() => (service ? valuesOf(service) : {}))
  const [checked, setChecked] = useState(false)
  const [busy, setBusy] = useState(false)
  const [refused, setRefused] = useState<string>()
  const [error, setError] = useState<string>()
  const nameBox = useRef<HTMLInputElement>(null)
  const slug = service?.name ?? slugOf(name)
  const kept = service?.tools.filter((tool) => !tool.ready).length ?? 0
  const full = !service && services.length >= MAX_SERVICES
  const taken = !service && (services.some((s) => s.name === slug) || refused === slug)
  const nameError = !name.trim()
    ? t("services.build.error.name")
    : !slug
      ? t("services.build.error.letters")
      : taken
        ? t("services.build.error.taken")
        : undefined
  const order = grouped(ready).flatMap((g) => g.tools.map((tool) => tool.name))
  const picked = order.filter((tool) => chosen.includes(tool))
  const receiver = values["mail_send"]?.["to"] ?? ""
  const badReceiver = picked.includes("mail_send") && !goodReceivers(receiver)
  const none = picked.length + kept === 0
  const risk = riskOf(picked, values)
  const searching = picked.includes("mail_search")
  const follows = readFollows(picked, values)
  const noteOf = (tool: string): string | undefined => {
    if (tool !== "mail_read" || !searching) return undefined
    if (values["mail_search"]?.["query"]?.trim()) return t("services.build.loose")
    return follows ? t("services.build.sameBox") : undefined
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setChecked(true)
    setError(undefined)
    if (nameError) return nameBox.current?.focus()
    if (none || full || badReceiver || busy) return undefined
    setBusy(true)
    const title = name.trim()
    const tools = chosenTools(picked, values, service?.tools)
    const saving = service
      ? mcpServiceUpdate({ name: service.name }, inputOf(service, { title, tools }))
      : mcpServiceCreate({ name: slug, title, tools })
    saving
      .then((made) => {
        onSaved()
        navigate(servicePath(made.name))
      })
      .catch((err: unknown) => {
        if (codeOf(err) === "taken") {
          setRefused(slug)
          nameBox.current?.focus()
        } else setError(codeOf(err) === "full" ? t("services.build.error.full") : errorText(err))
      })
      .finally(() => setBusy(false))
    return undefined
  }
  const back = service ? servicePath(service.name) : newPath
  return (
    <Page
      title={service ? t("services.build.edit", { title: service.title }) : t("services.build.title")}
      lead={t("services.build.about")}
      parent={{ label: service ? service.title : t("services.new"), path: back }}
    >
      <form noValidate onSubmit={submit} className="grid min-w-0 gap-9">
        <div className="grid min-w-0 gap-1.5">
          <Field label={t("services.build.name")} error={checked ? nameError : undefined}>
            <Input
              ref={nameBox}
              className="max-w-90 max-md:max-w-none"
              maxLength={80}
              placeholder={t("services.build.namePlaceholder")}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
          <p className="text-xs [overflow-wrap:anywhere] text-muted-foreground">
            {t(
              service
                ? "services.build.addressStays"
                : slug
                  ? "services.build.address"
                  : "services.build.addressFollows",
            )}{" "}
            {slug && (
              <span className="font-mono max-md:block" dir="ltr">
                {addressOf(service?.path ?? `/mcp/${slug}`, origin)}
              </span>
            )}
          </p>
        </div>
        {grouped(ready).map((group) => (
          <fieldset key={group.id} className="min-w-0">
            <legend className="w-full border-b border-border pb-2.5 text-title font-medium">
              {t(`services.group.${group.id}`)}
            </legend>
            {group.tools.map((tool) => (
              <ToolChoice
                key={tool.name}
                tool={tool}
                on={chosen.includes(tool.name)}
                values={values[tool.name] ?? {}}
                hidden={tool.name === "mail_read" && follows ? ["mailbox"] : []}
                note={noteOf(tool.name)}
                choices={choices}
                badReceiver={checked && badReceiver}
                onToggle={(on) => setChosen(on ? [...chosen, tool.name] : chosen.filter((x) => x !== tool.name))}
                onValue={(fix, value) => setValues({ ...values, [tool.name]: { ...values[tool.name], [fix]: value } })}
              />
            ))}
          </fieldset>
        ))}
        <div className="grid min-w-0 gap-4">
          {kept > 0 && <p className="text-sm text-muted-foreground">{t("services.build.kept", { count: kept })}</p>}
          <div role="status" className="grid gap-3 empty:hidden">
            {risk && (
              <p className="flex max-w-[62ch] items-start gap-2.5 text-sm leading-relaxed">
                <TriangleAlert aria-hidden className="mt-0.5 size-4.5 shrink-0 text-warn" />
                <span>{t("services.build.risk", { reads: risk })}</span>
              </p>
            )}
            {checked && none && <p className="text-sm font-medium text-danger">{t("services.build.error.none")}</p>}
            {checked && full && <p className="text-sm font-medium text-danger">{t("services.build.error.full")}</p>}
          </div>
          <ErrorLine text={error} />
          <div className="flex flex-wrap items-center gap-2">
            <Button type="submit" variant="neutral" size="lg" loading={busy}>
              {t(service ? "common.action.save" : "services.build.create")}
            </Button>
            <Button variant="ghost" size="lg" onClick={() => navigate(service ? back : servicesPath)}>
              {t("common.action.cancel")}
            </Button>
            {!service && (
              <p className="ms-2 text-sm text-muted-foreground max-md:ms-0 max-md:w-full">
                {t("services.build.later")}
              </p>
            )}
          </div>
        </div>
      </form>
    </Page>
  )
}
