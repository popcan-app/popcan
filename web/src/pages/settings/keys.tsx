import { Button, Checkbox, cn, CopyButton, Field, Input } from "@popcan/ui"
import { ChevronDown } from "lucide-react"
import { useId, useMemo, useState, type ReactNode } from "react"
import {
  tokensAutonomous,
  tokensCards,
  tokensChatRights,
  tokensCreate,
  tokensList,
  tokensMode,
  tokensRevoke,
  type AdminToken,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copy } from "../../lib/act"
import { shortDate } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import type { BodyProps } from "./body"
import { useHead } from "./head"
import {
  AREA_IDS,
  careful,
  FIRST_RIGHTS,
  RIGHT_AREAS,
  rightKey,
  USUAL,
  withRights,
  type Right,
  type RightArea,
} from "./key-rights"
import { chatsWithAgent, expiryDays, MCP_SCOPE, NEW_TOKEN_MODE, newTokenRequest, servesMcp, splitTokens } from "./model"
import {
  Act,
  Ask,
  ChooseField,
  dayOptions,
  Dlg,
  DlgActions,
  Flip,
  Group,
  NoRows,
  OpenRow,
  Pick,
  Quiet,
  Row,
  SettingPick,
} from "./quiet"
import { saidWhen } from "./said"
import { modeHint, modeOf, NewTokenMode, tokenModes } from "./tokens"

const MAX_NAME = 80

const usedText = (x: AdminToken, now: number) =>
  x.lastUsed ? t("settings.access.used", { when: saidWhen(x.lastUsed, now) }) : t("settings.access.unused")

function endText(x: AdminToken): string {
  if (!x.expires) return t("settings.panel.access.never")
  return t(x.whileUsed ? "settings.access.endsUnused" : "settings.access.ends", { date: shortDate(x.expires) })
}

function RightBox({
  label,
  hint,
  warn,
  checked,
  onChange,
}: {
  label: ReactNode
  hint?: string
  warn?: boolean
  checked: boolean
  onChange: (on: boolean) => void
}) {
  return (
    <label className="flex min-h-11 min-w-0 items-center gap-3 py-1.5 text-sm">
      <Checkbox checked={checked} onCheckedChange={(v) => onChange(v === true)} />
      <span className="grid min-w-0">
        {label}
        {hint && <span className={cn("text-xs", warn ? "text-warn" : "text-muted-foreground")}>{hint}</span>}
      </span>
    </label>
  )
}

interface Picking {
  picked: readonly Right[]
  onPick: (next: Right[]) => void
}

function AllRights({ picked, onPick }: Picking) {
  const [open, setOpen] = useState<RightArea>()
  return (
    <ul className="grid min-w-0 divide-y divide-border border-y border-border">
      {AREA_IDS.map((area) => {
        const list = RIGHT_AREAS[area]
        const count = list.filter((r) => picked.includes(r)).length
        return (
          <li key={area}>
            <button
              type="button"
              aria-expanded={open === area}
              onClick={() => setOpen(open === area ? undefined : area)}
              className="flex min-h-11 w-full min-w-0 items-center gap-3 text-start text-sm focus-visible:outline-2 focus-visible:outline-ring"
            >
              <span className="min-w-0 flex-1 font-medium">{t(`settings.access.area.${area}`)}</span>
              <span className="text-xs text-muted-foreground">
                {count > 0
                  ? t("settings.access.rights.count", { count, total: list.length })
                  : t("settings.access.rights.none")}
              </span>
              <ChevronDown
                aria-hidden
                className={cn(
                  "size-4 text-muted-foreground transition-transform motion-reduce:transition-none",
                  open === area && "rotate-180",
                )}
              />
            </button>
            {open === area && (
              <div className="grid pb-2">
                {list.map((r) => (
                  <RightBox
                    key={r}
                    label={t(`settings.panel.scope.${r}`)}
                    hint={careful(r) ? t("settings.access.rights.careful") : undefined}
                    warn
                    checked={picked.includes(r)}
                    onChange={(on) => onPick(withRights(picked, [r], on))}
                  />
                ))}
              </div>
            )}
          </li>
        )
      })}
    </ul>
  )
}

const UsualRights = ({ picked, onPick }: Picking) => (
  <div className="grid min-w-0 divide-y divide-border border-b border-border">
    {USUAL.map(({ id, rights }) => (
      <RightBox
        key={id}
        label={t(`settings.access.usual.${id}.label`)}
        hint={t(`settings.access.usual.${id}.hint`)}
        checked={rights.every((r) => picked.includes(r))}
        onChange={(on) => onPick(withRights(picked, rights, on))}
      />
    ))}
  </div>
)

function NewKey({ maxDays, onClose, onMade }: { maxDays: number; onClose: () => void; onMade: () => void }) {
  const form = useId()
  const days = expiryDays(maxDays)
  const [name, setName] = useState("")
  const [picked, setPicked] = useState<readonly Right[]>(FIRST_RIGHTS)
  const [more, setMore] = useState(false)
  const [mode, setMode] = useState(NEW_TOKEN_MODE)
  const [ends, setEnds] = useState(String(days[0] ?? maxDays))
  const [busy, setBusy] = useState(false)
  const [secret, setSecret] = useState<string>()
  const [copied, setCopied] = useState(false)
  if (secret)
    return (
      <Dlg
        sticky
        onClose={onClose}
        title={t("settings.access.made.title", { name: name.trim() })}
        description={t("settings.access.made.once")}
        footer={
          <>
            <Button onClick={() => copy(secret, () => setCopied(true))}>
              {t(copied ? "settings.panel.copied" : "common.action.copy")}
            </Button>
            <Button variant="neutral" onClick={onClose}>
              {t("common.action.done")}
            </Button>
          </>
        }
      >
        <p className="rounded-xl bg-hover p-4 font-mono text-sm [overflow-wrap:anywhere] select-all" dir="ltr">
          {secret}
        </p>
      </Dlg>
    )
  const ok = name.trim() !== "" && picked.length > 0
  return (
    <Dlg
      onClose={() => busy || onClose()}
      title={t("settings.access.tokens.new")}
      description={t("settings.access.newHint")}
      footer={
        <DlgActions
          onCancel={() => busy || onClose()}
          form={form}
          label={t("settings.access.make")}
          busy={busy}
          disabled={!ok || busy}
        />
      }
    >
      <form
        id={form}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (!ok || busy) return
          setBusy(true)
          void attempt(async () => {
            const made = await tokensCreate(
              newTokenRequest({ name: name.trim(), capabilities: picked, expiry: ends }, mode, maxDays),
            )
            setSecret(made.token)
            onMade()
          }).then(() => setBusy(false))
        }}
      >
        <Field label={t("settings.access.name")}>
          <Input dir="auto" value={name} maxLength={MAX_NAME} onChange={(e) => setName(e.target.value)} />
        </Field>
        <fieldset className="grid min-w-0">
          <legend className="pb-1 text-sm font-medium">{t("settings.access.may")}</legend>
          {more ? <AllRights picked={picked} onPick={setPicked} /> : <UsualRights picked={picked} onPick={setPicked} />}
          <Act className="mt-3 justify-self-start" onClick={() => setMore(!more)}>
            {t(more ? "settings.access.rights.usual" : "settings.access.rights.more")}
          </Act>
        </fieldset>
        <NewTokenMode mode={mode} mcp={picked.includes(MCP_SCOPE)} disabled={busy} onChange={setMode} />
        <Field label={t("settings.access.endsAfter")} description={t("settings.access.longest", { count: maxDays })}>
          <ChooseField
            label={t("settings.access.endsAfter")}
            value={ends}
            onValueChange={setEnds}
            options={dayOptions(days.length > 0 ? days : [maxDays]).map(([value, label]) => ({ value, label }))}
          />
        </Field>
      </form>
    </Dlg>
  )
}

function OneKey({ x, now, reload, onClose }: { x: AdminToken; now: number; reload: () => void; onClose: () => void }) {
  const [asked, setAsked] = useState(false)
  const run = (go: () => Promise<unknown>) => void attempt(() => go().then(reload))
  const id = x.id
  return (
    <>
      <Dlg
        onClose={onClose}
        title={x.name}
        description={t("settings.access.line", { first: usedText(x, now), second: endText(x) })}
      >
        <div className="grid min-w-0 divide-y divide-border border-b border-border">
          <Row
            label={t("settings.access.may")}
            hint={x.scopes
              .map((r) => {
                const key = rightKey(r)
                return key ? t(key) : r
              })
              .join(" · ")}
          />
          <Pick
            label={t("settings.access.mode.title")}
            hint={modeHint(x.mode, servesMcp(x))}
            value={x.mode}
            options={tokenModes()}
            onValueChange={(v) => run(() => tokensMode({ id }, { mode: modeOf(v) }))}
          />
          {chatsWithAgent(x) && (
            <Pick
              label={t("settings.access.chatRights.title")}
              hint={t("settings.access.chatRights.description")}
              value={x.chatRights}
              options={[
                { value: "token", label: t("settings.access.chatRights.token") },
                { value: "agent", label: t("settings.access.chatRights.agent") },
              ]}
              onValueChange={(v) => run(() => tokensChatRights({ id }, { rights: v === "agent" ? "agent" : "token" }))}
            />
          )}
          {servesMcp(x) && (
            <>
              <Flip
                label={t("settings.access.autonomous.title")}
                hint={t("settings.access.autonomous.description")}
                checked={x.autonomous}
                onChange={(autonomous) => run(() => tokensAutonomous({ id }, { autonomous }))}
              />
              <Flip
                label={t("settings.access.cards.title")}
                hint={t("settings.access.cards.description")}
                checked={x.cards}
                onChange={(cards) => run(() => tokensCards({ id }, { cards }))}
              />
            </>
          )}
        </div>
        <Act variant="danger-ghost" className="justify-self-start text-danger" onClick={() => setAsked(true)}>
          {t("settings.access.revoke.button")}
        </Act>
      </Dlg>
      <Ask
        open={asked}
        onClose={() => setAsked(false)}
        title={t("settings.access.revoke.question", { name: x.name })}
        description={t("settings.access.revoke.hint")}
        confirm={t("settings.access.revoke.confirm")}
        tone="danger"
        onConfirm={() => {
          onClose()
          run(() => tokensRevoke({ id }))
        }}
      />
    </>
  )
}

export function Keys({ s, now }: BodyProps) {
  const q = useQuery("settings-tokens", () => tokensList())
  const [open, setOpen] = useState<string>()
  const [making, setMaking] = useState(false)
  const [copied, setCopied] = useState(false)
  const [withdrawn, setWithdrawn] = useState<AdminToken>()
  const maxDays = Number(s.get("access.tokenMaxDays")) || 30
  const { mcp, api, pictures } = splitTokens(q.data ?? [])
  const keys = [...mcp, ...api]
  const one = keys.find((x) => x.id === open)
  const endpoint = `${window.location.origin}/mcp`
  useHead(
    useMemo(
      () => ({
        description: t("settings.panel.access.intro"),
        aside: (
          <Act variant="neutral" className="justify-self-start" onClick={() => setMaking(true)}>
            {t("settings.access.tokens.new")}
          </Act>
        ),
      }),
      [],
    ),
  )
  return (
    <>
      <Group title={t("settings.access.tokens.title")}>
        <Loaded q={q}>
          {() =>
            keys.length === 0 ? (
              <NoRows>{t("settings.access.empty")}</NoRows>
            ) : (
              keys.map((x) => (
                <OpenRow
                  key={x.id}
                  label={x.name}
                  hint={t("settings.access.line", {
                    first: t(servesMcp(x) ? "settings.access.kind.mcp" : "settings.access.kind.api", {
                      tools: t(`settings.access.kind.${x.mode}`),
                    }),
                    second: endText(x),
                  })}
                  value={usedText(x, now)}
                  onOpen={() => setOpen(x.id)}
                />
              ))
            )
          }
        </Loaded>
      </Group>
      {pictures.length > 0 && (
        <Group title={t("settings.access.pictures.title")} description={t("settings.access.pictures.hint")}>
          {pictures.map((x) => (
            <Row key={x.id} label={<bdi>{x.name}</bdi>} hint={usedText(x, now)}>
              <Act
                variant="danger-ghost"
                aria-label={t("settings.access.pictures.withdrawOf", { name: x.name })}
                onClick={() => setWithdrawn(x)}
              >
                {t("settings.access.pictures.withdraw")}
              </Act>
            </Row>
          ))}
        </Group>
      )}
      <Group title={t("settings.access.limits.title")}>
        <SettingPick
          s={s}
          k="access.tokenMaxDays"
          label={t("settings.access.lifetime.label")}
          options={dayOptions(s.def("access.tokenMaxDays")?.options ?? [])}
        />
        <Row
          label={t("agentp.mcp.endpoint")}
          hint={t("agentp.mcp.endpointHint")}
          value={
            <span dir="ltr" className="select-all">
              {endpoint}
            </span>
          }
        >
          <CopyButton
            {...kitProps.copyButton}
            className="max-md:size-11"
            copied={copied}
            copyLabel={t("common.action.copy")}
            onClick={() => copy(endpoint, () => setCopied(true))}
          />
        </Row>
        <Row
          label={t("settings.access.origins.label")}
          hint={t("settings.access.origins.description")}
          value={<span dir="ltr">{s.get("server.origin") || window.location.origin}</span>}
        />
      </Group>
      <Quiet>{t("settings.access.services")}</Quiet>
      {making && <NewKey maxDays={maxDays} onClose={() => setMaking(false)} onMade={q.reload} />}
      {one && <OneKey key={one.id} x={one} now={now} reload={q.reload} onClose={() => setOpen(undefined)} />}
      <Ask
        open={withdrawn !== undefined}
        onClose={() => setWithdrawn(undefined)}
        title={t("settings.access.pictures.question", { name: withdrawn?.name ?? "" })}
        description={t("settings.access.pictures.questionHint")}
        confirm={t("settings.access.pictures.withdraw")}
        tone="danger"
        onConfirm={() => withdrawn && void attempt(() => tokensRevoke({ id: withdrawn.id }).then(q.reload))}
      />
    </>
  )
}
