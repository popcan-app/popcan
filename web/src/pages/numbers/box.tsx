import {
  Button,
  ChoiceRows,
  Dialog,
  DialogContent,
  Field,
  formatDuration,
  Input,
  Meter,
  StatusLabel,
  TextButton,
} from "@popcan/ui"
import { useId, useState, type ReactNode } from "react"
import {
  numbersBoxesCreate,
  numbersBoxesPhone,
  numbersBoxesPhoneStop,
  numbersBoxesRefresh,
  numbersBoxesUpdate,
  type NumbersBox,
  type NumbersBoxNumber,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, errorText } from "../../lib/act"
import { announce } from "../../lib/announcer"
import { clock } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { usePhone } from "../../shell/phone"
import { newWaitPath } from "../calls/paths"
import { Failed, Quiet, soft, touch, Wrong } from "./bits"
import {
  boxChange,
  boxForm,
  boxInput,
  boxProblem,
  faultOf,
  faultWords,
  fullNumber,
  isUnfinished,
  isWorking,
  numberName,
  remedyOf,
  stageOf,
  stepOf,
  type BoxFault,
  type BoxForm,
} from "./box-model"
import { Now } from "./connect"
import { Fingerprint } from "./sip"
import { useBox, type KnownBox } from "./use-box"

const PRESS_SECONDS = 120

/** The time of the server in seconds, which the times of a box are told in. */
export function useServerNow(intervalMs: number): number {
  const { snapshot } = usePhone()
  return (useNow(intervalMs) + (snapshot.clockMs || 0)) / 1000
}

export const faultShort = (fault: BoxFault) => t(`numbers.box.fault.${faultWords[fault]}.short`)

/** What a refused request says: a fault of the box, or what the server itself had against it. */
function refusal(e: unknown): { fault: BoxFault } | { text: string } {
  const fault = faultOf(e)
  if (fault) return { fault }
  const code = codeOf(e)
  return { text: code === "exists" || code === "busy" ? t(`numbers.box.taken.${code}`) : errorText(e) }
}

export function FaultNote({ fault, until }: { fault: BoxFault; until?: number }) {
  const now = useServerNow(30_000)
  return (
    <div className="grid min-w-0 gap-1.5">
      <Wrong tone={fault === "confirm-held" ? "warn" : "danger"}>{faultShort(fault)}</Wrong>
      <Quiet>
        {t(`numbers.box.fault.${faultWords[fault]}.next`)}
        {until !== undefined && until > now && ` ${t("numbers.box.again", { time: clock(until) })}`}
      </Quiet>
    </div>
  )
}

export interface BoxAct {
  busy: string | undefined
  error: ReactNode
  act: (id: string, run: () => Promise<NumbersBox>) => void
}

/** Asks the box for one thing at a time and takes its answer. */
export function useBoxAct(known: KnownBox, after?: () => void): BoxAct {
  const [busy, setBusy] = useState<string>()
  const [wrong, setWrong] = useState<ReturnType<typeof refusal>>()
  const act = (id: string, run: () => Promise<NumbersBox>) => {
    if (busy) return
    setBusy(id)
    setWrong(undefined)
    run()
      .then(known.tell, (e: unknown) => {
        setWrong(refusal(e))
        known.reload()
      })
      .finally(() => {
        setBusy(undefined)
        after?.()
      })
  }
  const error = wrong && <WrongNote wrong={wrong} />
  return { busy, error, act }
}

function WrongNote({ wrong }: { wrong: ReturnType<typeof refusal> }) {
  return "fault" in wrong ? (
    <div role="alert">
      <FaultNote fault={wrong.fault} />
    </div>
  ) : (
    <Failed text={wrong.text} />
  )
}

/** The sign-in to a box: a new one, or the one of a box there is. */
function BoxSignIn({
  box,
  onBack,
  onClose,
  onDone,
}: {
  box?: NumbersBox
  onBack?: () => void
  onClose: () => void
  onDone: (box: NumbersBox) => void
}) {
  const form = useId()
  const [f, setF] = useState<BoxForm>(() => boxForm(box, t("numbers.box.name")))
  const [tried, setTried] = useState(false)
  const [busy, setBusy] = useState(false)
  const [wrong, setWrong] = useState<ReturnType<typeof refusal>>()
  const [named, setNamed] = useState(false)
  const editing = box !== undefined
  const fresh = !box || isUnfinished(box)
  const byHand = f.keep || (box !== undefined && (!box.own || isUnfinished(box))) || (wrong && "fault" in wrong)
  const problem = tried ? boxProblem(f, box, named) : undefined
  const edit = (k: keyof BoxForm) => (e: { target: { value: string } }) => setF((x) => ({ ...x, [k]: e.target.value }))
  const says = (field: "address" | "user" | "password") =>
    problem === field ? t(`numbers.box.problem.${field}`) : undefined
  const submit = () => {
    setTried(true)
    if (boxProblem(f, box, named)) return
    setBusy(true)
    setWrong(undefined)
    ;(box ? numbersBoxesUpdate({ id: box.id }, boxChange(f, box)) : numbersBoxesCreate(boxInput(f)))
      .then(onDone)
      .catch((e: unknown) => {
        const why = refusal(e)
        setWrong(why)
        if ("fault" in why && why.fault === "user-name") setNamed(true)
      })
      .finally(() => setBusy(false))
  }
  return (
    <DialogContent
      {...kitProps.dialogContent}
      className={touch}
      title={box ? t("numbersp.account.edit.title", { name: box.name }) : t("numbers.box.connect.title")}
      description={fresh && !f.keep ? t("numbers.box.connect.about") : undefined}
      footer={
        <>
          {onBack ? (
            <Button onClick={onBack}>{t("numbers.connect.back")}</Button>
          ) : (
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
          )}
          <Button variant="neutral" type="submit" form={form} loading={busy}>
            {editing ? t("common.action.save") : t("numbers.connect.action")}
          </Button>
        </>
      }
    >
      <form
        id={form}
        noValidate
        autoComplete="off"
        className="grid gap-4 pt-2"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        <Field
          label={t("numbers.box.connect.address")}
          description={t("numbers.box.connect.addressAbout")}
          error={says("address")}
        >
          <Input
            dir="ltr"
            autoCapitalize="none"
            spellCheck={false}
            maxLength={253}
            value={f.address}
            onChange={edit("address")}
          />
        </Field>
        {f.keep && <Quiet>{t("numbers.box.connect.own")}</Quiet>}
        {(f.keep || named) && (
          <Field label={t("numbers.box.connect.user")} error={says("user")}>
            <Input
              dir="ltr"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              maxLength={64}
              value={f.user}
              onChange={edit("user")}
            />
          </Field>
        )}
        <Field
          label={f.keep ? t("numbers.box.connect.passwordOf") : t("numbers.box.connect.password")}
          description={
            f.keep
              ? editing && !box.own && t("numbersp.account.field.secret.keep")
              : fresh
                ? t("numbers.box.connect.passwordAbout")
                : t("numbers.box.connect.passwordAgain")
          }
          error={says("password")}
        >
          <Input
            dir="ltr"
            type="password"
            autoComplete="new-password"
            maxLength={128}
            value={f.password}
            onChange={edit("password")}
          />
        </Field>
        {byHand && (
          <TextButton
            type="button"
            className="justify-self-start max-md:min-h-11"
            onClick={() => {
              setTried(false)
              setWrong(undefined)
              setF((x) => ({ ...x, keep: !x.keep, password: "", user: !x.keep && box && !box.own ? box.user : "" }))
            }}
          >
            {f.keep ? t("numbers.box.connect.byItself") : t("numbers.box.connect.byHand")}
          </TextButton>
        )}
        {editing && (
          <Field
            label={t("numbers.connect.name")}
            description={t("numbers.connect.nameAbout")}
            error={problem === "name" ? t("numbersp.account.problem.name") : undefined}
          >
            <Input dir="auto" maxLength={100} value={f.name} onChange={edit("name")} />
          </Field>
        )}
        {wrong && <WrongNote wrong={wrong} />}
        <Quiet className="text-xs">{f.keep ? t("numbers.box.connect.kept") : t("numbers.box.connect.once")}</Quiet>
      </form>
    </DialogContent>
  )
}

export function EditBoxDialog({
  id,
  onClose,
  onChanged,
  onReview,
}: {
  id: string
  onClose: () => void
  onChanged: () => void
  onReview: () => void
}) {
  const { box, error, reload } = useBox(id)
  const [started, setStarted] = useState<NumbersBox>()
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      {started ? (
        <BoxSetup
          id={id}
          first={started}
          onChanged={onChanged}
          onReview={onReview}
          onClose={onClose}
          onDone={onClose}
        />
      ) : box ? (
        <BoxSignIn
          box={box}
          onClose={onClose}
          onDone={(next) => {
            onChanged()
            if (isWorking(next)) setStarted(next)
            else onClose()
          }}
        />
      ) : (
        <NoBox error={error} onRetry={reload} onClose={onClose} />
      )}
    </Dialog>
  )
}

/** Stands for a box whose state has not come yet. */
export function NoBox({
  error,
  onRetry,
  onClose,
  extra,
}: {
  error: Error | undefined
  onRetry: () => void
  onClose: () => void
  extra?: ReactNode
}) {
  return (
    <DialogContent
      {...kitProps.dialogContent}
      className={touch}
      title={t("numbers.box.name")}
      footer={
        <>
          {extra}
          <Button onClick={onClose}>{t("common.action.close")}</Button>
          {error && (
            <Button variant="neutral" onClick={onRetry}>
              {t("common.action.retry")}
            </Button>
          )}
        </>
      }
    >
      {error ? (
        <Failed text={errorText(error)} />
      ) : (
        <div role="status">
          <StatusLabel status="busy">{t("numbers.box.state.loading")}</StatusLabel>
        </div>
      )}
    </DialogContent>
  )
}

/** How long the box still waits for a press. */
export function PressLeft({ until }: { until: number | undefined }) {
  const now = useServerNow(1000)
  if (until === undefined) return null
  const left = Math.max(0, until - now)
  const words = formatDuration(Math.ceil(left))
  return left > 0 ? (
    <div className="grid min-w-0 gap-2">
      <p className="flex min-w-0 items-baseline justify-between gap-3 text-sm text-muted-foreground">
        {t("numbers.box.press.left")}
        <span className="text-2xl leading-none font-medium tracking-tight text-foreground tabular-nums">{words}</span>
      </p>
      <Meter label={t("numbers.box.press.left")} value={left} max={PRESS_SECONDS} valueText={words} />
    </div>
  ) : (
    <Quiet>{t("numbers.box.press.over")}</Quiet>
  )
}

/** Connects a box, or makes the telephone for a number of one there is. */
export function BoxDialog({
  id,
  number,
  line,
  onBack,
  onChanged,
  onReview,
  onClose,
  onDone,
}: {
  id?: string
  /** The number to make the telephone for, as the box names it, or the line it is here. */
  number?: string
  line?: string
  onBack?: () => void
  onChanged: () => void
  onReview: (id: string) => void
  onClose: () => void
  /** The first number that rings here is told to the page. */
  onDone: (number: string) => void
}) {
  const [made, setMade] = useState<NumbersBox>()
  const known = made?.id ?? id
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      {known === undefined ? (
        <BoxSignIn
          onBack={onBack}
          onClose={onClose}
          onDone={(box) => {
            setMade(box)
            onChanged()
          }}
        />
      ) : (
        <BoxSetup
          key={known}
          id={known}
          first={made}
          number={number}
          line={line}
          onChanged={onChanged}
          onReview={() => onReview(known)}
          onClose={onClose}
          onDone={onDone}
        />
      )}
    </Dialog>
  )
}

function BoxSetup({
  id,
  first,
  number,
  line,
  onChanged,
  onReview,
  onClose,
  onDone,
}: {
  id: string
  first?: NumbersBox
  number?: string
  line?: string
  onChanged: () => void
  onReview: () => void
  onClose: () => void
  onDone: (number: string) => void
}) {
  const known = useBox(id, first)
  const { box } = known
  const [picked, setPicked] = useState(number)
  const [choice, setChoice] = useState<string>()
  const [seen, setSeen] = useState(false)
  const [editing, setEditing] = useState(false)
  const { busy, error, act } = useBoxAct(known, onChanged)
  if (!box) return <NoBox error={known.error} onRetry={known.reload} onClose={onClose} />
  if (editing)
    return (
      <BoxSignIn
        box={box}
        onBack={() => setEditing(false)}
        onClose={onClose}
        onDone={(next) => {
          setEditing(false)
          known.tell(next)
          onChanged()
        }}
      />
    )
  const wanted = picked ?? box.numbers.find((n) => line !== undefined && n.line === line)?.number
  const stage = stageOf(box, wanted, seen)
  const later = <Button onClick={onClose}>{t("numbers.box.go.later")}</Button>
  const refresh = () => act("refresh", () => numbersBoxesRefresh({ id }))
  const page = (title: string, about: string | undefined, footer: ReactNode, children?: ReactNode) => (
    <DialogContent {...kitProps.dialogContent} className={touch} title={title} description={about} footer={footer}>
      <div className="grid min-w-0 gap-4 pt-2 empty:hidden">
        {children}
        {error}
      </div>
    </DialogContent>
  )
  switch (stage.at) {
    case "none":
      return page(
        t("numbers.box.none.title"),
        t("numbers.box.none.about"),
        <>
          {later}
          <Button variant="neutral" loading={busy === "refresh"} onClick={refresh}>
            {t("numbers.box.check")}
          </Button>
        </>,
      )
    case "choose":
      return page(
        t("numbers.box.choose.title"),
        t("numbers.box.choose.about"),
        <>
          {later}
          <Button variant="neutral" disabled={!choice} onClick={() => setPicked(choice)}>
            {t("numbers.box.choose.next")}
          </Button>
        </>,
        <ChoiceRows
          aria-label={t("numbers.box.choose.title")}
          values={choice ? [choice] : []}
          onPick={setChoice}
          options={box.numbers.map((n) => ({
            value: n.number,
            label: <span dir="ltr">{numberName(n)}</span>,
            note: n.sim ? t("numbers.box.choose.sim") : t("numbers.box.choose.internet"),
            mark: n.phone === "ready" ? t("numbers.box.choose.ready") : undefined,
          }))}
        />,
      )
    case "failed": {
      const remedy =
        stage.asks === "user"
          ? "sign-in"
          : stage.fault === "certificate" && !box.offered
            ? "again"
            : remedyOf(stage.fault)
      const again = () => (stage.asks === "press" ? setSeen(true) : refresh())
      return page(
        t("numbers.box.stopped.title"),
        undefined,
        <>
          <Button onClick={onClose}>{t("common.action.close")}</Button>
          {remedy === "certificate" ? (
            <Button variant="neutral" onClick={onReview}>
              {t("callsp.trunk.certificate.review")}
            </Button>
          ) : remedy === "sign-in" ? (
            <Button variant="neutral" onClick={() => setEditing(true)}>
              {stage.asks === "user" ? t("common.action.retry") : t("numbers.account.edit")}
            </Button>
          ) : (
            <Button variant="neutral" loading={busy === "refresh"} onClick={again}>
              {t("common.action.retry")}
            </Button>
          )}
        </>,
        <div role="alert">
          <FaultNote fault={stage.fault} until={stage.until} />
        </div>,
      )
    }
    case "go":
      return (
        <Go
          box={box}
          number={stage.number}
          busy={busy !== undefined}
          error={error}
          onClose={onClose}
          onStart={(full) => {
            setSeen(false)
            setPicked(stage.number.number)
            act("phone", () => numbersBoxesPhone({ id }, { number: stage.number.number, ...(full && { full }) }))
          }}
        />
      )
    case "asking":
      return page(
        t("numbers.box.asking.title"),
        undefined,
        <Button onClick={onClose}>{t("common.action.close")}</Button>,
        <div role="status">
          <StatusLabel status="busy">{t("numbers.box.asking.about")}</StatusLabel>
        </div>,
      )
    case "press":
      return page(
        t("numbers.box.press.title"),
        undefined,
        <Button loading={busy === "stop"} onClick={() => act("stop", () => numbersBoxesPhoneStop({ id }))}>
          {t("common.action.stop")}
        </Button>,
        <>
          <p role="alert">{stage.again ? t("numbers.box.press.again") : t("numbers.box.press.about")}</p>
          <PressLeft until={box.confirm.pressBy ?? stepOf(box, stage.again ? "phone" : "user")?.until} />
          <Quiet className="text-xs">{t("numbers.box.press.stop")}</Quiet>
        </>,
      )
    case "signing":
      return page(
        t("numbers.box.signing.title"),
        undefined,
        <Button onClick={onClose}>{t("common.action.close")}</Button>,
        <div role="status">
          <StatusLabel status="busy">{t("numbers.box.signing.about")}</StatusLabel>
        </div>,
      )
    default:
      return (
        <Done
          box={box}
          number={stage.number}
          onAnother={() => {
            setPicked("")
            setChoice(undefined)
          }}
          onDone={() => onDone(numberName(stage.number))}
        />
      )
  }
}

function Go({
  box,
  number,
  busy,
  error,
  onClose,
  onStart,
}: {
  box: NumbersBox
  number: NumbersBoxNumber
  busy: boolean
  error: ReactNode
  onClose: () => void
  onStart: (full?: string) => void
}) {
  const form = useId()
  const now = useServerNow(10_000)
  const [typed, setTyped] = useState("")
  const [tried, setTried] = useState(false)
  const held = box.confirm.heldUntil !== undefined && box.confirm.heldUntil > now
  const full = number.full ? undefined : fullNumber(typed)
  const missing = !number.full && !full
  const sms = number.sim && stepOf(box, "sms")?.state === "done"
  const codes = box.own && box.confirm.hasCode
  return (
    <DialogContent
      {...kitProps.dialogContent}
      className={touch}
      title={codes ? t("numbers.box.numbers.connectOf", { number: numberName(number) }) : t("numbers.box.go.title")}
      description={codes ? t("numbers.box.go.codes") : t("numbers.box.go.about")}
      footer={
        <>
          <Button onClick={onClose}>{t("numbers.box.go.later")}</Button>
          <Button variant="neutral" type="submit" form={form} loading={busy} disabled={held}>
            {codes ? t("numbers.box.numbers.connect") : t("numbers.box.go.start")}
          </Button>
        </>
      }
    >
      <form
        id={form}
        noValidate
        autoComplete="off"
        className="grid min-w-0 gap-4 pt-2"
        onSubmit={(e) => {
          e.preventDefault()
          setTried(true)
          if (!missing && !held) onStart(full)
        }}
      >
        {number.full ? (
          <p dir="ltr" className="text-xl leading-tight tracking-tight tabular-nums rtl:text-end">
            {number.full}
          </p>
        ) : (
          <Field
            label={t("numbers.box.go.full")}
            description={t("numbers.box.go.fullAbout", { number: number.number })}
            error={tried && missing ? t("numbers.box.problem.number") : undefined}
          >
            <Input
              dir="ltr"
              type="tel"
              autoComplete="off"
              maxLength={40}
              placeholder="+37060000000"
              className="tabular-nums"
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
            />
          </Field>
        )}
        {held ? (
          <div role="alert">
            <FaultNote fault="confirm-held" until={box.confirm.heldUntil} />
          </div>
        ) : (
          !codes && <Quiet>{t("numbers.box.go.only")}</Quiet>
        )}
        <Quiet>{sms && number.line ? t("numbers.box.go.laterSms") : t("numbers.box.go.calls")}</Quiet>
        {error}
      </form>
    </DialogContent>
  )
}

function Done({
  box,
  number,
  onAnother,
  onDone,
}: {
  box: NumbersBox
  number: NumbersBoxNumber
  onAnother: () => void
  onDone: () => void
}) {
  const sms = number.sim ? stepOf(box, "sms") : undefined
  const { line } = number
  return (
    <DialogContent
      {...kitProps.dialogContent}
      className={touch}
      title={t("numbers.box.done.title", { number: numberName(number) })}
      description={t("numbers.box.done.about")}
      footer={
        <>
          {box.numbers.some((n) => n.phone === "none") && (
            <Button className="me-auto" onClick={onAnother}>
              {t("numbers.box.done.another")}
            </Button>
          )}
          <Button variant="neutral" onClick={onDone}>
            {t("common.action.done")}
          </Button>
        </>
      }
    >
      <div className="grid gap-4 pt-2">
        <dl className="grid divide-y divide-border border-y border-border">
          <Now
            label={t("inbox.calls.line.calls")}
            action={
              line !== undefined && (
                <Button {...soft} onClick={() => navigate(newWaitPath(line))}>
                  {t("callsp.wait.action")}
                </Button>
              )
            }
          >
            {t("numbers.box.done.calls")}
          </Now>
          <Now label={t("inbox.calls.line.sms")}>
            {sms?.state === "done"
              ? t("numbers.box.done.sms")
              : sms?.fault
                ? faultShort(sms.fault)
                : t("numbers.box.done.noSms")}
          </Now>
        </dl>
        {sms?.state === "done" && !box.confirm.on && <Wrong tone="warn">{t("numbers.box.state.off")}</Wrong>}
      </div>
    </DialogContent>
  )
}

export function BoxCertificateDialog({
  id,
  onClose,
  onChanged,
}: {
  id: string
  onClose: () => void
  onChanged: () => void
}) {
  const { box, error, reload } = useBox(id)
  const shown = box?.offered
  const trust = () => {
    onClose()
    void attempt(async () => {
      await numbersBoxesUpdate({ id }, { certificate: shown })
      announce(t("numbers.box.certificate.done"))
      onChanged()
    })
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      {!box ? (
        <NoBox error={error} onRetry={reload} onClose={onClose} />
      ) : (
        <DialogContent
          {...kitProps.dialogContent}
          className={touch}
          title={shown ? t("numbers.box.certificate.title") : box.name}
          description={shown && t("numbers.box.certificate.about", { address: box.address })}
          footer={
            shown ? (
              <>
                <Button variant="neutral" onClick={onClose}>
                  {t("numbers.certificate.leave")}
                </Button>
                <Button variant="danger-ghost" onClick={trust}>
                  {t("callsp.trunk.certificate.accept")}
                </Button>
              </>
            ) : (
              <Button onClick={onClose}>{t("common.action.close")}</Button>
            )
          }
        >
          {shown ? (
            <div className="grid min-w-0 gap-4 pt-2 leading-normal">
              <Wrong tone="warn">{t("numbers.box.certificate.usual")}</Wrong>
              <Fingerprint value={shown} />
            </div>
          ) : (
            <StatusLabel status="ok">{t("numbers.box.state.ok")}</StatusLabel>
          )}
        </DialogContent>
      )}
    </Dialog>
  )
}
