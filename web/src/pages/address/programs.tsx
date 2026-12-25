import { AlertDialog, AlertDialogContent, cn, Field, Input, SegmentedControl, SegmentedControlItem } from "@popcan/ui"
import { useLayoutEffect, useState } from "react"
import { addressGet, tokensCreate, tokensList, tokensRevoke, type AdminToken } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { shortDate, when } from "../../lib/format"
import { holdLeaving, navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import type { BodyProps } from "../settings/body"
import { settingsPath } from "../settings/map"
import { MCP_SCOPE, servesMcp } from "../settings/model"
import { claudeAddress, hostOf, placeOf, type ClaudeProblem, type Place } from "./address-model"
import { Act, Outside, Row, Rows, Section, Step, Steps, Text, Unread, Value } from "./bits"

const CONNECTORS = "https://claude.ai/customize/connectors"
const CLAUDE = "claude.ai"
const NAME_MAX = 64

type Program = "claude" | "other"

export const isClaude = (name: string): boolean => /^claude(\.ai)?$/i.test(name.trim())

export const programsOf = (tokens: readonly AdminToken[], nowMs: number): AdminToken[] =>
  tokens.filter((x) => !x.revoked && !x.widget && servesMcp(x) && (!x.expires || x.expires * 1000 > nowMs))

function endOf(x: AdminToken): string {
  if (!x.expires) return t("settings.address.programs.forever")
  return t(x.whileUsed ? "settings.address.programs.whileUsed" : "settings.address.programs.ends", {
    date: shortDate(x.expires),
  })
}

function whyNot(problem: ClaudeProblem, address: string, place: Place): string {
  switch (problem) {
    case "none":
      return t(`settings.address.claude.none.${place.kind}`)
    case "local":
      return t("settings.address.claude.local.text", { host: hostOf(address) })
    case "http":
      return t("settings.address.claude.http.text")
    default:
      return t("settings.address.claude.port.text", { address })
  }
}

interface Shown {
  id: string
  token: string
}

function AddressStep({ program, address, place }: { program: Program; address: string; place: Place }) {
  const base = address || place.url
  const note =
    program === "claude"
      ? undefined
      : !address
        ? base && t(`settings.address.programs.address.${place.kind}`)
        : place.url && place.kind !== "self"
          ? t("settings.address.programs.address.also", { address: `${place.url}/mcp` })
          : undefined
  return (
    <Step n={1} title={t("settings.address.programs.address.line")}>
      {base ? (
        <Value value={`${base.replace(/\/$/, "")}/mcp`} what={t("settings.address.programs.address.name")} />
      ) : (
        <Text>{t("settings.address.programs.address.port", { port: String(place.port) })}</Text>
      )}
      {note ? <Text className="text-sm">{note}</Text> : null}
    </Step>
  )
}

export function Programs({ s, now }: BodyProps) {
  const at = useQuery("address", () => addressGet())
  const tokens = useQuery("settings-tokens", () => tokensList())
  const [program, setProgram] = useState<Program>("claude")
  const [shown, setShown] = useState<Partial<Record<Program, Shown>>>({})
  const [held, setHeld] = useState<readonly Program[]>([])
  const [name, setName] = useState("")
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState<AdminToken>()
  const [go, setGo] = useState<{ run: () => void }>()
  const holds = held.length > 0
  useLayoutEffect(() => (holds ? holdLeaving((run) => setGo({ run })) : undefined), [holds])

  if (!s.ready || !at.data || !tokens.data) return <Unread of={[at, tokens]} />
  const keys = programsOf(tokens.data, now)
  const adding = open || holds || keys.length === 0
  const address = at.data.panel.address ?? ""
  const place = placeOf(at.data)
  const reach = claudeAddress(address)
  const problem = program === "claude" && "problem" in reach ? reach.problem : undefined
  const key = shown[program]
  const days = Number(s.get("access.tokenMaxDays")) || 30
  const release = (p: Program) => setHeld((was) => was.filter((x) => x !== p))

  const make = () => {
    setBusy(true)
    void attempt(async () => {
      const r = await tokensCreate({
        name: program === "claude" ? CLAUDE : name.trim(),
        mode: "lite",
        scopes: [MCP_SCOPE, "skills.run", "agent.chat"],
        days,
        whileUsed: true,
      })
      setShown((was) => ({ ...was, [program]: { id: r.id, token: r.token } }))
      setHeld((was) => [...was, program])
      setOpen(true)
      tokens.reload()
    }).then(() => setBusy(false))
  }
  const takeBack = (x: AdminToken) =>
    void attempt(async () => {
      await tokensRevoke({ id: x.id })
      for (const p of ["claude", "other"] as const) {
        if (shown[p]?.id !== x.id) continue
        setShown((was) => ({ ...was, [p]: undefined }))
        release(p)
      }
      tokens.reload()
    })

  const list =
    keys.length > 0 ? (
      <Section title={t("settings.address.programs.list")}>
        <Rows>
          {keys.map((x) => (
            <Row
              key={x.id}
              label={x.name}
              note={endOf(x)}
              end={
                <Act
                  size="md"
                  className="-me-2.75"
                  aria-label={t("settings.address.programs.takeOf", { name: x.name })}
                  onClick={() => setAsking(x)}
                >
                  {t("settings.address.programs.take")}
                </Act>
              }
            >
              {x.lastUsed
                ? t("settings.address.programs.used", { time: when(x.lastUsed, now) })
                : t("settings.address.programs.unused")}
            </Row>
          ))}
        </Rows>
      </Section>
    ) : null

  const header = key ? (
    <Value value={`Bearer ${key.token}`} what={t("settings.address.programs.header")} onCopy={() => release(program)} />
  ) : null

  return (
    <div className="grid min-w-0 gap-9">
      <Text className="md:-mt-4">{t("settings.address.programs.text")}</Text>
      {adding ? null : (
        <>
          {list}
          <Act
            variant="neutral"
            className="justify-self-start"
            onClick={() => {
              setProgram(keys.some((k) => isClaude(k.name)) ? "other" : "claude")
              setOpen(true)
            }}
          >
            {t("settings.address.programs.add")}
          </Act>
        </>
      )}
      {adding ? (
        <SegmentedControl
          aria-label={t("settings.address.programs.kind")}
          value={program}
          onValueChange={(next) => {
            if (next === "claude" || next === "other") setProgram(next)
          }}
          className="justify-self-start"
        >
          <SegmentedControlItem value="claude" className="max-md:min-h-11">
            {t("settings.address.programs.claude.line")}
          </SegmentedControlItem>
          <SegmentedControlItem value="other" className="max-md:min-h-11">
            {t("settings.address.programs.other.line")}
          </SegmentedControlItem>
        </SegmentedControl>
      ) : null}
      {!adding ? null : problem ? (
        <div className="grid gap-4">
          <div className="grid gap-1.5">
            <h3 className="text-xl font-medium tracking-tight">{t(`settings.address.claude.${problem}.line`)}</h3>
            <Text>{whyNot(problem, address, place)}</Text>
          </div>
          <Act variant="neutral" className="justify-self-start" onClick={() => navigate(settingsPath("address"))}>
            {t(address ? "settings.address.claude.change" : "settings.address.claude.set")}
          </Act>
        </div>
      ) : (
        <Steps key={program}>
          <AddressStep program={program} address={address} place={place} />
          <Step n={2} title={t("settings.address.programs.key.line")}>
            {key ? (
              <>
                <Value
                  value={key.token}
                  what={t("settings.address.programs.key.name")}
                  onCopy={() => release(program)}
                />
                <Text className="text-sm">{t("settings.address.programs.key.once")}</Text>
              </>
            ) : (
              <>
                {program === "other" ? (
                  <Field label={t("settings.address.programs.name.line")} className="max-w-sm">
                    <Input
                      className="min-h-10 max-md:min-h-11"
                      placeholder={t("settings.address.programs.name.example")}
                      maxLength={NAME_MAX}
                      value={name}
                      onChange={(e) => setName(e.currentTarget.value)}
                    />
                  </Field>
                ) : null}
                <Text>{t("settings.address.programs.key.text", { days })}</Text>
                <Act
                  variant="neutral"
                  className="justify-self-start"
                  loading={busy}
                  disabled={program === "other" && !name.trim()}
                  onClick={make}
                >
                  {t("settings.address.programs.key.make")}
                </Act>
              </>
            )}
          </Step>
          {program === "claude" ? (
            <Step n={3} title={t("settings.address.programs.claude.title")}>
              <ul className="grid max-w-[62ch] list-disc gap-2 ps-4 text-base text-muted-foreground">
                <li className="ps-1">{t("settings.address.programs.claude.add")}</li>
                <li className="ps-1">{t("settings.address.programs.claude.key")}</li>
                <li className="ps-1">{t("settings.address.programs.claude.use")}</li>
              </ul>
              {header ? (
                <div className="grid gap-2">
                  <Text>{t("settings.address.programs.claude.header")}</Text>
                  {header}
                </div>
              ) : null}
              <Outside href={CONNECTORS}>{t("settings.address.programs.claude.open")}</Outside>
            </Step>
          ) : (
            <Step n={3} title={t("settings.address.programs.other.title")}>
              <Text>{t("settings.address.programs.other.text")}</Text>
              {header}
              <Text className="text-sm">{t("settings.address.programs.other.no")}</Text>
            </Step>
          )}
        </Steps>
      )}
      {adding ? list : null}
      <Text className={cn("text-sm", !(adding && list) && "border-t border-border pt-5")}>
        {t(program === "claude" ? "settings.address.programs.claude.reads" : "settings.address.programs.other.reads")}
      </Text>
      <AlertDialog open={asking !== undefined} onOpenChange={(o) => !o && setAsking(undefined)}>
        {asking ? (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            title={t("settings.address.programs.takeTitle", { name: asking.name })}
            description={t(
              isClaude(asking.name) ? "settings.address.programs.takeClaude" : "settings.address.programs.takeText",
            )}
            confirmLabel={t("settings.address.programs.take")}
            onConfirm={() => takeBack(asking)}
          />
        ) : null}
      </AlertDialog>
      <AlertDialog open={go !== undefined} onOpenChange={(o) => !o && setGo(undefined)}>
        <AlertDialogContent
          title={t("settings.address.leave.title")}
          description={t("settings.address.leave.text")}
          cancelLabel={t("settings.address.leave.stay")}
          confirmLabel={t("settings.address.leave.do")}
          onConfirm={() => go?.run()}
        />
      </AlertDialog>
    </div>
  )
}
