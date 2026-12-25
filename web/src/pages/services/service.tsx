import { Button, MoreMenu, Switch, TextButton, type MoreMenuItem } from "@popcan/ui"
import { CircleAlert, Code, Gauge, MessageSquare, Plus, SlidersHorizontal, Trash2, TriangleAlert } from "lucide-react"
import { useCallback, useMemo, useRef, useState } from "react"
import {
  mcpServiceDelete,
  mcpServiceKeyDelete,
  mcpServiceUpdate,
  skillsApplyDiscard,
  skillsApplyTake,
  skillsApprove,
  skillsReject,
  skillsReview,
  type McpService,
  type McpServiceInput,
  type McpServiceKey,
  type McpServiceSchedule,
  type McpServiceTool,
  type SkillApply,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt, ErrorLine } from "../../lib/act"
import { ConfirmDialog } from "../../lib/confirm-dialog"
import { dayTime } from "../../lib/day-time"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { agentPath } from "../addresses"
import { approveRequest, reviewError, skillPath } from "../skills-model"
import { Act, Attention, Copy, OpenRow, Page, Row, Rows, rows, Section, State } from "./bits"
import { BrokenDialog, ConnectDialog, KeyDialog, LimitsDialog, ReceiverDialog, ToolDialog } from "./dialogs"
import { allOf, Lines, rightsIn } from "./draft"
import {
  addedWords,
  addressOf,
  asksEvery,
  canSend,
  checkLine,
  DOTS,
  fixableSend,
  inputOf,
  newWords,
  onlyTo,
  readsOf,
  sendsOf,
  servicePath,
  servicesPath,
  stateOf,
  toolLine,
  toolTitle,
  withReceiver,
  withRights,
  type Names,
} from "./model"

type Open =
  | { kind: "key" | "connect" | "limits" | "delete" | "broken" | "receiver" }
  | { kind: "take"; key: McpServiceKey }
  | { kind: "tool"; tool: string }

function Controls({
  service,
  onOpen,
  onSwitch,
}: {
  service: McpService
  onOpen: (open: Open) => void
  onSwitch: (on: boolean) => void
}) {
  const { name, title, file, enabled } = service
  const items: MoreMenuItem[] = [
    ...(file
      ? [
          {
            id: "ask",
            label: t("services.page.askChange"),
            icon: <MessageSquare aria-hidden />,
            onSelect: () => navigate(servicePath(name, "ask")),
          },
          {
            id: "code",
            label: t("services.page.code"),
            icon: <Code aria-hidden />,
            onSelect: () => navigate(skillPath(name)),
          },
        ]
      : [
          {
            id: "tools",
            label: t("services.page.tools"),
            icon: <SlidersHorizontal aria-hidden />,
            onSelect: () => navigate(servicePath(name, "tools")),
          },
        ]),
    {
      id: "limits",
      label: t("services.page.limits"),
      icon: <Gauge aria-hidden />,
      onSelect: () => onOpen({ kind: "limits" }),
    },
    {
      id: "delete",
      label: t("services.page.delete"),
      icon: <Trash2 aria-hidden />,
      tone: "danger",
      separated: true,
      onSelect: () => onOpen({ kind: "delete" }),
    },
  ]
  return (
    <div className="flex shrink-0 items-center gap-2">
      <MoreMenu label={t("services.page.more")} size="lg" className="max-md:min-h-11 max-md:min-w-11" items={items} />
      <Switch
        aria-label={t("services.page.on", { title })}
        className="max-md:before:-inset-x-2 max-md:before:-inset-y-3.5"
        checked={enabled}
        onCheckedChange={onSwitch}
      />
    </div>
  )
}

function Decide({
  title,
  lead,
  words,
  onAllow,
  onKeep,
  name,
  allow = t("services.wait.allow"),
  disabled = false,
  note,
}: {
  title: string
  lead?: string
  words: readonly string[]
  onAllow: () => Promise<unknown>
  onKeep?: () => Promise<unknown>
  name: string | undefined
  allow?: string
  disabled?: boolean
  note?: string
}) {
  const [busy, setBusy] = useState<"allow" | "keep">()
  const [error, setError] = useState<string>()
  const run = (which: "allow" | "keep", what: () => Promise<unknown>) => {
    if (busy) return
    setBusy(which)
    setError(undefined)
    what()
      .catch((e: unknown) => setError(reviewError(e)))
      .finally(() => setBusy(undefined))
  }
  return (
    <Attention
      icon={<CircleAlert />}
      title={title}
      actions={
        <>
          <Button
            variant="neutral"
            size="lg"
            loading={busy === "allow"}
            disabled={disabled}
            onClick={() => run("allow", onAllow)}
          >
            {allow}
          </Button>
          {onKeep && (
            <Button variant="ghost" size="lg" loading={busy === "keep"} onClick={() => run("keep", onKeep)}>
              {t("services.wait.keep")}
            </Button>
          )}
          <Button variant="ghost" size="lg" onClick={() => navigate(skillPath(name))}>
            {t("services.wait.code")}
          </Button>
        </>
      }
    >
      <p dir="auto">{lead ?? t(words.length > 0 ? "services.wait.wants" : "services.wait.nothing")}</p>
      {words.length > 0 && <Lines items={words} />}
      {note && (
        <p className="text-muted-foreground" dir="auto">
          {note}
        </p>
      )}
      {disabled && <p className="font-medium text-danger">{t("services.draft.hidden")}</p>}
      <p className="text-muted-foreground">{t("services.wait.meanwhile")}</p>
      <ErrorLine text={error} />
    </Attention>
  )
}

function WaitingCode({ service, onDone }: { service: McpService; onDone: (words: string) => void }) {
  const slug = service.name
  const q = useQuery(`skill-review:${slug}`, () => skillsReview({ slug }))
  const review = q.data
  if (!review) return q.error ? <ErrorLine text={reviewError(q.error)} /> : null
  const { reject } = review
  const reload = (e: unknown) => {
    q.reload()
    throw e
  }
  return (
    <Decide
      title={t("services.wait.title")}
      words={rightsIn(review, "added")}
      name={slug}
      disabled={review.problems.length > 0}
      onAllow={() =>
        skillsApprove({ slug }, approveRequest(review, allOf(review)))
          .then(() => onDone(t("services.wait.allowed")))
          .catch(reload)
      }
      onKeep={
        reject &&
        (() =>
          skillsReject({ slug }, { treeHash: reject.treeHash, reviewHash: review.reviewHash })
            .then(() => onDone(t("services.wait.kept")))
            .catch(reload))
      }
    />
  )
}

function Waiting({
  service,
  pending,
  onChange,
  onDone,
}: {
  service: McpService
  pending: SkillApply | undefined
  onChange: (body: McpServiceInput) => Promise<unknown>
  onDone: (words: string) => void
}) {
  if (pending)
    return (
      <Decide
        title={t("services.wait.title")}
        words={addedWords(pending)}
        name={service.name}
        note={pending.note}
        allow={t("services.draft.take")}
        onAllow={() => skillsApplyTake({ id: pending.id }).then(() => onDone(t("services.wait.taken")))}
        onKeep={() => skillsApplyDiscard({ id: pending.id }).then(() => onDone(t("services.wait.kept")))}
      />
    )
  const tool = service.tools.find((x) => x.state === "waiting")
  if (!tool) return null
  if (service.file) return <WaitingCode service={service} onDone={onDone} />
  const skill = tool.function?.split("#")[0]
  if (tool.asks)
    return (
      <Decide
        key={tool.name}
        title={t("services.wait.title")}
        lead={t("services.wait.tool", { name: tool.name })}
        words={newWords(tool)}
        name={skill}
        onAllow={() => onChange(withRights(service, tool)).then(() => onDone(t("services.wait.allowed")))}
      />
    )
  return (
    <Attention
      icon={<CircleAlert />}
      title={t("services.wait.title")}
      actions={
        <Button variant="neutral" size="lg" onClick={() => navigate(skillPath(skill))}>
          {t("services.wait.skillOpen")}
        </Button>
      }
    >
      <p>{t("services.wait.skill")}</p>
      <p className="text-muted-foreground">{t("services.wait.meanwhile")}</p>
    </Attention>
  )
}

function scheduleLine(job: McpServiceSchedule, on: boolean, now: number): string {
  const last = job.running
    ? t("services.upkeep.running")
    : job.reason
      ? t("services.upkeep.broke")
      : job.done
        ? t("services.upkeep.done", { time: dayTime(job.done, now) })
        : t("services.upkeep.never")
  const next = !on
    ? t("services.upkeep.offWait")
    : job.next && !job.running
      ? t("services.upkeep.next", { time: dayTime(job.next, now) })
      : ""
  const what = job.description || job.name
  return [/[.!?…]$/.test(what) ? what : `${what}.`, last, next].filter(Boolean).join(" ")
}

export function ServicePage({
  service,
  pending,
  names,
  origin,
  now,
  onChanged,
}: {
  service: McpService
  pending: SkillApply | undefined
  names: Names
  origin: string
  now: number
  onChanged: () => void
}) {
  const [open, setOpen] = useState<Open>()
  const [note, setNote] = useState("")
  const [busy, setBusy] = useState(false)
  const heading = useRef<HTMLDivElement>(null)
  const { name, title, file, enabled, tools, keys, check, limits, schedules, callsToday } = service
  const state = stateOf(service, pending)
  const url = addressOf(service.path, origin)
  const close = () => setOpen(undefined)
  const settle = (words: string) => {
    setNote(words)
    onChanged()
    heading.current?.focus({ preventScroll: true })
  }
  const change = useCallback(
    (body: McpServiceInput) => mcpServiceUpdate({ name }, body).finally(onChanged),
    [name, onChanged],
  )
  const controls = useMemo(
    () => (
      <Controls
        service={service}
        onOpen={setOpen}
        onSwitch={(on) => {
          setNote("")
          void attempt(() => change(inputOf(service, { enabled: on })))
        }}
      />
    ),
    [service, change],
  )
  const run = (what: () => Promise<unknown>, after: () => void) => {
    setBusy(true)
    void attempt(what).then((ok) => {
      setBusy(false)
      close()
      if (ok) after()
    })
  }
  const risky = enabled && service.readsAndSends
  const only = onlyTo(service)
  const receiver = fixableSend(service)
  const calm = state !== "waiting" && state !== "fails"
  const shown = open?.kind === "tool" ? tools.find((tool) => tool.name === open.tool) : undefined
  const failing = (tool: McpServiceTool) => state === "fails" && check?.tool === tool.name
  const endOf = (tool: McpServiceTool) => {
    if (tool.state === "waiting") return <State status="warn">{t("services.tools.waits")}</State>
    if (failing(tool)) return <State status="error">{t("services.tools.fails")}</State>
    if (state === "fails") return t("services.tools.unchecked")
    return asksEvery(tool) ? t("services.tools.asks") : undefined
  }
  const limitWords = { minute: limits.perMinute, day: limits.perDay, sends: limits.sendsPerDay }
  return (
    <Page title={title} lead={service.description} end={controls}>
      <div ref={heading} tabIndex={-1} className="-mt-5 grid min-w-0 gap-2 outline-hidden max-md:-mt-3">
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
          <State status={DOTS[state]}>{t(`services.state.${state}`)}</State>
          <span className="tabular-nums">
            {!enabled
              ? t("services.page.off")
              : callsToday === 0
                ? t("services.page.noCalls")
                : t("services.list.calls", { count: callsToday })}
          </span>
        </div>
        {only && (
          <p className="text-sm [overflow-wrap:anywhere] text-muted-foreground">
            {t("services.page.only", { reads: readsOf(tools), to: only })}{" "}
            {receiver && (
              <TextButton className="max-md:min-h-0!" onClick={() => setOpen({ kind: "receiver" })}>
                {t("services.page.onlyChange")}
              </TextButton>
            )}
          </p>
        )}
        <p role="status" className="text-sm empty:hidden">
          {note}
        </p>
      </div>

      <Waiting service={service} pending={pending} onChange={change} onDone={settle} />

      {state === "fails" && check && (
        <Attention
          tone="danger"
          icon={<TriangleAlert />}
          title={t(check.class === "broken" ? "services.fail.code" : "services.fail.title", { title })}
          actions={
            <>
              {!check.repairing && (
                <Button
                  variant="neutral"
                  size="lg"
                  onClick={() => navigate(agentPath(t("services.repair.prompt", { name, tool: check.tool })))}
                >
                  {t("services.fail.ask")}
                </Button>
              )}
              <Button variant="ghost" size="lg" onClick={() => setOpen({ kind: "broken" })}>
                {t("services.fail.what")}
              </Button>
            </>
          }
        >
          <p>{t("services.fail.about", { tool: check.tool })}</p>
          <p className="text-muted-foreground empty:hidden">
            {[check.repairing && t("services.fail.repairing"), tools.length > 1 && t("services.fail.rest")]
              .filter(Boolean)
              .join(" ")}
          </p>
        </Attention>
      )}

      {state === "away" && check && (
        <Attention
          tone="quiet"
          icon={<CircleAlert />}
          title={t("services.away.title", { host: check.host ?? t("services.away.site") })}
        >
          <p>{t("services.away.about", { time: dayTime(check.next, now) })}</p>
        </Attention>
      )}

      {risky && (
        <Attention
          icon={<TriangleAlert />}
          title={t("services.risk.title", { reads: readsOf(tools), sends: sendsOf(tools) })}
          actions={
            <>
              {(file ?? receiver) && (
                <Button
                  variant={calm ? "neutral" : "ghost"}
                  size="lg"
                  onClick={() =>
                    file ? navigate(`${servicePath(name, "ask")}?limit=1`) : setOpen({ kind: "receiver" })
                  }
                >
                  {t(file ? "services.risk.ask" : "services.risk.fix")}
                </Button>
              )}
              <Button variant="ghost" size="lg" onClick={() => setOpen({ kind: "limits" })}>
                {t("services.risk.change")}
              </Button>
            </>
          }
        >
          <p>{t("services.risk.about")}</p>
          <p className="text-muted-foreground">{t("services.risk.limit", { count: limits.sendsPerDay })}</p>
        </Attention>
      )}

      <Section
        title={t("services.keys.title")}
        hint={t("services.keys.about")}
        action={
          <Act variant={calm && !risky ? "neutral" : "ghost"} onClick={() => setOpen({ kind: "key" })}>
            <Plus aria-hidden />
            {t("services.keys.new")}
          </Act>
        }
      >
        <Rows>
          {keys.length === 0 && <div className="py-4 text-sm text-muted-foreground">{t("services.keys.none")}</div>}
          {keys.map((key) => (
            <Row
              key={key.id}
              label={<bdi>{key.name}</bdi>}
              hint={
                <>
                  {key.lastUsed
                    ? t("services.keys.used", { time: dayTime(key.lastUsed, now) })
                    : t("services.keys.unused")}
                  {key.lapses && (
                    <span className="max-md:block">
                      <span className="max-md:hidden"> · </span>
                      {t("services.keys.ends", { time: dayTime(key.lapses, now) })}
                    </span>
                  )}
                </>
              }
            >
              <Act
                variant="danger-ghost"
                aria-label={t("services.keys.takeName", { name: key.name })}
                onClick={() => setOpen({ kind: "take", key })}
              >
                {t("services.keys.take")}
              </Act>
            </Row>
          ))}
        </Rows>
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1.5 pt-1 max-md:grid-cols-1">
          <span aria-hidden className="col-span-full text-sm text-muted-foreground">
            {t("services.keys.address")}
          </span>
          <Copy what="address" label={t("services.keys.address")} value={url} />
          <Act
            className="self-start justify-self-start max-md:mt-1 md:mt-0.5"
            onClick={() => setOpen({ kind: "connect" })}
          >
            {t("services.keys.connect")}
          </Act>
        </div>
      </Section>

      <Section
        title={t("services.tools.title")}
        action={!file && <Act onClick={() => navigate(servicePath(name, "tools"))}>{t("services.page.tools")}</Act>}
      >
        <ul className={rows}>
          {tools.map((tool) => (
            <OpenRow
              key={tool.name}
              label={toolTitle(tool)}
              line={toolLine(tool, names)}
              end={endOf(tool)}
              onClick={() => setOpen({ kind: "tool", tool: tool.name })}
            />
          ))}
        </ul>
      </Section>

      <Section title={t("services.upkeep.title")}>
        <Rows>
          {file && (
            <Row label={t("services.upkeep.check")} hint={checkLine(service, now)}>
              {state === "owner" && (
                <Act
                  onClick={() => navigate(check?.request ? `/inbox/${encodeURIComponent(check.request)}` : "/inbox")}
                >
                  {t("services.upkeep.request")}
                </Act>
              )}
              {state === "fails" && (
                <Act onClick={() => setOpen({ kind: "broken" })}>{t("services.upkeep.details")}</Act>
              )}
            </Row>
          )}
          {schedules.map((job) => (
            <Row
              key={job.name}
              label={t("services.upkeep.self", { every: job.every })}
              hint={scheduleLine(job, enabled, now)}
            />
          ))}
          <Row
            label={t("services.page.limits")}
            hint={t(canSend(tools) ? "services.upkeep.limitsSend" : "services.upkeep.limits", limitWords)}
          >
            <Act aria-label={t("services.upkeep.changeName")} onClick={() => setOpen({ kind: "limits" })}>
              {t("services.upkeep.change")}
            </Act>
          </Row>
        </Rows>
      </Section>

      {open?.kind === "key" && <KeyDialog service={service} url={url} onMade={onChanged} onClose={close} />}
      {open?.kind === "connect" && <ConnectDialog service={service} url={url} onClose={close} />}
      {open?.kind === "broken" && <BrokenDialog service={service} now={now} onClose={close} />}
      {shown && <ToolDialog tool={shown} service={service} names={names} now={now} onClose={close} />}
      {open?.kind === "limits" && (
        <LimitsDialog service={service} onClose={close} onSave={(next) => change(inputOf(service, { limits: next }))} />
      )}
      {open?.kind === "receiver" && (
        <ReceiverDialog
          start={only ?? ""}
          onClose={close}
          onSave={(to) =>
            change(withReceiver(service, to)).then(() =>
              setNote(t(enabled ? "services.page.saved" : "services.page.savedOff")),
            )
          }
        />
      )}
      <ConfirmDialog
        open={open?.kind === "take"}
        title={t("services.take.title", { name: open?.kind === "take" ? open.key.name : "" })}
        description={t("services.take.about")}
        confirmLabel={t("services.keys.take")}
        cancelLabel={t("services.take.keep")}
        busy={busy}
        fallback={heading}
        onClose={close}
        onConfirm={() => {
          if (open?.kind !== "take") return
          const { key } = open
          run(
            () => mcpServiceKeyDelete({ name, key: key.id }),
            () => settle(t("services.take.done", { name: key.name })),
          )
        }}
      />
      <ConfirmDialog
        open={open?.kind === "delete"}
        title={t("services.delete.title", { title })}
        description={`${t("services.delete.about", { count: keys.length })} ${t(file ? "services.delete.code" : "services.delete.ready")}`}
        confirmLabel={t("services.page.delete")}
        busy={busy}
        fallback={heading}
        onClose={close}
        onConfirm={() =>
          run(
            () => mcpServiceDelete({ name }),
            () => {
              onChanged()
              navigate(servicesPath)
            },
          )
        }
      >
        <p className="text-sm text-muted-foreground">{t("services.delete.pause")}</p>
      </ConfirmDialog>
    </Page>
  )
}
