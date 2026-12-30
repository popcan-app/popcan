import { Button, cn, Dialog, DialogContent, Field, Input, MailAccountDot, Switch, TextButton } from "@popcan/ui"
import { ChevronRight, CircleAlert, Plus } from "lucide-react"
import { RadioGroup as Swatches } from "radix-ui"
import { useState, type ReactNode } from "react"
import {
  callsRoutesSet,
  numbersLinesRelease,
  numbersLinesUpdate,
  type CallsOverview,
  type NumbersAccount,
  type NumbersLine,
  type NumbersOverview,
  type NumbersUsage,
} from "../../api/api.gen"
import { locale, t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, useAct } from "../../lib/act"
import { navigate } from "../../lib/router"
import { newWaitPath } from "../calls/paths"
import { Failed, Quiet, Row, Rows, soft, Wrong, touch } from "./bits"
import { BoxOfLine } from "./box-account"
import { isBox } from "./box-model"
import {
  accents,
  accountState,
  isProviderAccount,
  labelProblem,
  lineBroken,
  lineDoes,
  lineUsage,
  releaseMatches,
  trunkOf,
  type AccountState,
  type Broken,
} from "./numbers-model"

export const lineName = (l: Pick<NumbersLine, "label" | "number">) => l.label.trim() || l.number

const routeOf = (l: NumbersLine, calls: CallsOverview) => calls.routes.find((r) => r.line === l.id)

function doesText(l: NumbersLine, calls: CallsOverview, paused: boolean): string {
  const route = routeOf(l, calls)
  const what = t(`numbers.line.does.${lineDoes(l, route, paused)}`)
  if (!l.enabled || !route?.voice) return what
  return t(route.voicemail ? "numbers.line.voicemail" : "numbers.line.noVoicemail", { what })
}

function brokenText(b: Broken): string {
  if (b.what === "both") return t("numbers.line.broken.both")
  const why = b.why === "off" ? t("numbers.line.broken.off") : t(`numbers.trouble.${b.why}.short`)
  return t(`numbers.line.broken.${b.what}`, { why })
}

export function LineList({
  overview,
  calls,
  paused,
  notes,
  onOpen,
  onAdd,
}: {
  overview: NumbersOverview
  calls: CallsOverview
  paused: boolean
  notes?: ReactNode
  onOpen: (id: string) => void
  onAdd: () => void
}) {
  const speaking = overview.lines.filter((l) => l.enabled && routeOf(l, calls)?.voice)
  return (
    <section aria-labelledby="your-numbers" className="grid min-w-0 gap-6">
      <div className="flex min-w-0 flex-wrap items-end gap-x-6 gap-y-4">
        <div className="grid min-w-0 flex-1 basis-72 gap-2">
          <h2 id="your-numbers" className="text-3xl leading-tight font-medium tracking-tight">
            {t("numbers.line.title")}
          </h2>
          <Quiet>{t("numbers.line.lead")}</Quiet>
        </div>
        <Button variant="neutral" size="lg" onClick={onAdd}>
          <Plus aria-hidden />
          {t("numbers.line.add")}
        </Button>
      </div>
      {notes}
      {overview.lines.length > 0 && (
        <ul className="grid min-w-0 divide-y divide-border border-y border-border">
          {overview.lines.map((l) => {
            const broken = lineBroken(l, overview, calls)
            return (
              <li
                key={l.id}
                className="relative isolate grid min-w-0 grid-cols-[minmax(0,1fr)_1rem] items-center gap-x-5 py-4 before:absolute before:-inset-x-3 before:inset-y-1 before:-z-10 before:rounded-lg before:transition-colors before:duration-150 hover:before:bg-hover md:grid-cols-[minmax(0,1fr)_auto_1rem]"
              >
                <button
                  type="button"
                  onClick={() => onOpen(l.id)}
                  className="grid min-w-0 gap-1 text-start outline-hidden after:absolute after:-inset-x-3 after:inset-y-1 after:rounded-lg focus-visible:after:outline-2 focus-visible:after:outline-ring"
                >
                  <span
                    dir="ltr"
                    className={cn(
                      "truncate text-xl leading-tight tracking-tight tabular-nums rtl:text-end",
                      !l.enabled && "text-muted-foreground",
                    )}
                  >
                    {l.number}
                  </span>
                  {l.label.trim() && (
                    <span dir="auto" className="min-w-0 truncate text-sm">
                      {l.label}
                    </span>
                  )}
                  <span className="min-w-0 text-sm text-muted-foreground">{doesText(l, calls, paused)}</span>
                  {broken && (
                    <span className="flex min-w-0 items-start gap-1.5 text-sm text-danger">
                      <CircleAlert aria-hidden className="mt-0.5 size-3.5 shrink-0" />
                      {brokenText(broken)}
                    </span>
                  )}
                </button>
                <span className="flex justify-end max-md:hidden">
                  {speaking.includes(l) && !broken && (
                    <Button
                      variant="quiet"
                      className="relative z-10"
                      aria-label={t("numbers.line.wait.of", { name: lineName(l) })}
                      onClick={() => navigate(newWaitPath(l.id))}
                    >
                      {t("callsp.wait.action")}
                    </Button>
                  )}
                </span>
                <ChevronRight aria-hidden className="size-4 text-muted-foreground rtl:-scale-x-100" />
              </li>
            )
          })}
        </ul>
      )}
      {speaking[0] && (
        <Button
          {...soft}
          className="-mt-2 justify-self-start bg-hover md:hidden"
          onClick={() => navigate(newWaitPath(speaking[0]?.id ?? ""))}
        >
          {t("callsp.wait.action")}
        </Button>
      )}
    </section>
  )
}

function Colours({
  value,
  onChange,
}: {
  value: NumbersLine["accent"]
  onChange: (accent: NumbersLine["accent"]) => void
}) {
  return (
    <Swatches.Root
      aria-label={t("numbers.colour.label")}
      value={value}
      onValueChange={(next) => onChange(accents.find((a) => a === next) ?? value)}
      className="-me-2 flex flex-wrap"
    >
      {accents.map((accent) => (
        <Swatches.Item
          key={accent}
          value={accent}
          aria-label={t(`numbers.colour.${accent}`)}
          className="grid size-8 place-items-center rounded-full outline-hidden inset-ring-foreground focus-visible:outline-2 focus-visible:outline-ring data-[state=checked]:inset-ring-[1.5px] max-md:size-11"
        >
          <MailAccountDot accent={accent} className="size-3.5 ring-0" />
        </Swatches.Item>
      ))}
    </Swatches.Root>
  )
}

function Way({
  label,
  account,
  state,
  children,
}: {
  label: string
  account?: NumbersAccount
  state?: AccountState
  children?: ReactNode
}) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="grid min-w-0 justify-items-start gap-0.5 [overflow-wrap:anywhere]">
        {account ? t("numbers.line.through", { account: account.name }) : children}
        {account && state?.trouble && <Wrong>{t(`numbers.trouble.${state.trouble}.short`)}</Wrong>}
        {account && state?.link === "off" && (
          <span className="text-muted-foreground">{t("numbers.line.accountOff")}</span>
        )}
        {account && state?.link === "connecting" && (
          <span className="text-muted-foreground">{t("numbers.link.connecting")}</span>
        )}
      </dd>
    </>
  )
}

export function LineDialog({
  line,
  overview,
  calls,
  usage,
  paused,
  onClose,
  onChanged,
  onRelease,
  onAddCalls,
  onBox,
}: {
  line: NumbersLine
  overview: NumbersOverview
  calls: CallsOverview
  usage: NumbersUsage | undefined
  paused: boolean
  onClose: () => void
  onChanged: () => void
  onRelease: () => void
  onAddCalls: () => void
  /** Opens the box this number is on. */
  onBox: () => void
}) {
  const [name, setName] = useState(line.label)
  const { busy, error, act } = useAct(onChanged)
  const account = overview.accounts.find((a) => a.id === line.account)
  const trunk = trunkOf(line, calls.trunks)
  const voice = overview.accounts.find((a) => a.id === trunk?.id)
  const route = routeOf(line, calls)
  const own = line.provider === "sip"
  const sms = line.caps.includes("sms")
  const renamed = name.trim() !== line.label.trim()
  const problem = renamed ? labelProblem(name) : undefined
  const write = (part: Partial<Pick<NumbersLine, "accent" | "enabled" | "label" | "sms">>) =>
    numbersLinesUpdate(
      { id: line.id },
      { label: line.label, accent: line.accent, enabled: line.enabled, sms: line.sms, ...part },
    )
  const save = (part: Parameters<typeof write>[0]) => act("save", () => write(part))
  const rename = () => act("name", () => write({ label: name.trim() }).then(onClose))
  const used = lineUsage(usage, line.id, locale)
  const month = usage && new Intl.DateTimeFormat(locale, { month: "long", timeZone: "UTC" }).format(usage.since * 1000)
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={touch}
        title={
          own && !line.number.startsWith("+") ? (
            t("numbers.line.extension", { number: line.number })
          ) : (
            <span dir="ltr">{line.number}</span>
          )
        }
        footer={
          <>
            {!own && (
              <Button variant="danger-ghost" className="me-auto -ms-3.5" onClick={onRelease}>
                {t("numbers.release.open")}
              </Button>
            )}
            <Button onClick={onClose}>{renamed ? t("common.action.cancel") : t("common.action.close")}</Button>
            {renamed && (
              <Button variant="neutral" loading={busy === "name"} disabled={problem !== undefined} onClick={rename}>
                {t("numbersp.lineSettings.save")}
              </Button>
            )}
          </>
        }
      >
        <div className="grid min-w-0 gap-5 pt-2">
          <dl className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2.5 text-sm">
            {!own && (
              <Way
                label={t("inbox.calls.line.sms")}
                account={sms ? account : undefined}
                state={account && accountState(account, undefined)}
              >
                {t("numbers.line.noSms")}
              </Way>
            )}
            <Way label={t("inbox.calls.line.calls")} account={voice} state={voice && accountState(voice, trunk)}>
              {line.provider === "fritzbox" ? t("numbers.box.line.needPhone") : t("numbers.line.needSip")}
              <TextButton className="max-md:min-h-11" onClick={onAddCalls}>
                {line.provider === "fritzbox" ? t("numbers.box.numbers.connect") : t("numbers.line.addCalls")}
              </TextButton>
            </Way>
          </dl>
          {account && isBox(account) && <BoxOfLine id={account.id} onOpen={onBox} onChanged={onChanged} />}
          <Field label={t("numbers.line.name")} error={problem && t(`inbox.calls.lineSettings.${problem}`)}>
            <Input dir="auto" maxLength={60} value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Rows>
            <Row label={t("numbers.line.colour.label")} description={t("numbers.line.colour.about")}>
              <Colours value={line.accent} onChange={(accent) => save({ accent })} />
            </Row>
            <Row label={t("numbers.line.on.label")} description={t("numbers.line.on.about")}>
              <Switch
                aria-label={t("numbers.line.on.label")}
                checked={line.enabled}
                onCheckedChange={(enabled) => save({ enabled })}
              />
            </Row>
            {sms && (
              <Row
                label={t("inbox.calls.line.sms")}
                description={paused ? t("numbers.line.sms.paused") : t("numbers.line.sms.about")}
              >
                <Switch
                  aria-label={t("inbox.calls.line.sms")}
                  disabled={!line.enabled}
                  checked={line.sms}
                  onCheckedChange={(on) => save({ sms: on })}
                />
              </Row>
            )}
            {route?.voice && (
              <Row label={t("inbox.calls.settings.voicemail.label")} description={t("callsp.voicemail.description")}>
                <Switch
                  aria-label={t("inbox.calls.settings.voicemail.label")}
                  disabled={!line.enabled}
                  checked={route.voicemail}
                  onCheckedChange={(voicemail) => act("save", () => callsRoutesSet({ id: line.id }, { voicemail }))}
                />
              </Row>
            )}
            {route?.voice && (
              <Row label={t("numbers.line.wait.label")} description={t("numbers.line.wait.about")}>
                <Button
                  {...soft}
                  disabled={!line.enabled}
                  onClick={() => {
                    if (renamed && !problem) void attempt(() => write({ label: name.trim() }))
                    navigate(newWaitPath(line.id))
                  }}
                >
                  {t("callsp.wait.action")}
                </Button>
              </Row>
            )}
          </Rows>
          <Failed text={error} />
          {sms && usage && (
            <dl className="grid grid-cols-2 gap-3 text-sm">
              <Figure label={t("numbers.line.sent", { month: month ?? "" })} value={String(used.sent)} />
              <Figure label={t("numbers.line.cost")} value={used.cost ?? t("numbersp.spending.unknown")} />
            </dl>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}

function Figure({ label, value }: { label: string; value: string }) {
  return (
    <div className="grid min-w-0 content-between gap-0.5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="tabular-nums [overflow-wrap:anywhere]">{value}</dd>
    </div>
  )
}

export function ReleaseDialog({
  line,
  account,
  onClose,
  onDone,
}: {
  line: NumbersLine
  account: NumbersAccount | undefined
  onClose: () => void
  onDone: () => void
}) {
  const [typed, setTyped] = useState("")
  const [left, setLeft] = useState(false)
  const { busy, error, act } = useAct(onDone)
  const service = account && isProviderAccount(account) ? t(`numbersp.provider.${account.provider}`) : ""
  const same = releaseMatches(typed, line.number)
  const values = { name: lineName(line), service }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={touch}
        title={t("numbersp.release.title", { number: line.number })}
        footer={
          <>
            <Button onClick={onClose}>{t("numbers.release.keep")}</Button>
            <Button
              variant="danger"
              disabled={!same}
              loading={busy !== undefined}
              onClick={() =>
                act("release", () => numbersLinesRelease({ id: line.id }, { confirm: typed.trim() }).then(onClose))
              }
            >
              {t("numbersp.release.action")}
            </Button>
          </>
        }
      >
        <div className="grid gap-4 pt-1 leading-normal">
          <p>
            {account && isBox(account)
              ? t("numbers.box.line.release", values)
              : account?.releases
                ? t("numbers.release.about", values)
                : t("numbers.release.unlink", values)}
          </p>
          <p>{t("numbers.release.deleted")}</p>
          <Field
            label={t("numbersp.release.confirm")}
            error={left && typed && !same ? t("numbers.release.wrong") : undefined}
          >
            <Input
              dir="ltr"
              type="tel"
              autoComplete="off"
              maxLength={64}
              placeholder={line.number}
              className="tabular-nums"
              value={typed}
              onBlur={() => setLeft(true)}
              onChange={(e) => setTyped(e.target.value)}
            />
          </Field>
          <Failed text={error} />
        </div>
      </DialogContent>
    </Dialog>
  )
}
