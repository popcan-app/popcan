import {
  Button,
  Dialog,
  DialogContent,
  Field,
  Input,
  RadioGroup,
  RadioGroupItem,
  StatusLabel,
  TextButton,
} from "@popcan/ui"
import { RotateCw } from "lucide-react"
import { useId, useState } from "react"
import {
  numbersBoxesConfirm,
  numbersBoxesPhoneStop,
  numbersBoxesRefresh,
  type NumbersAccount,
  type NumbersBox,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { errorText } from "../../lib/act"
import { clock } from "../../lib/format"
import { Quiet, soft, touch, Wrong } from "./bits"
import { FaultNote, NoBox, PressLeft, useBoxAct, useServerNow, type BoxAct } from "./box"
import { boxState, isUnfinished, numberName, remedyOf, stepOf } from "./box-model"
import { useBox, type KnownBox } from "./use-box"

const ways = ["phone", "code", "press"] as const
type Way = (typeof ways)[number]

/** How the box is now, in words, with what waits for the owner. */
function BoxNow({ known, action }: { known: KnownBox; action: BoxAct }) {
  const now = useServerNow(30_000)
  const { box, error } = known
  if (!box)
    return error ? (
      <Wrong>{errorText(error)}</Wrong>
    ) : (
      <StatusLabel status="busy">{t("numbers.box.state.loading")}</StatusLabel>
    )
  const state = boxState(box)
  const { heldUntil } = box.confirm
  const held = heldUntil !== undefined && heldUntil > now
  return (
    <div className="grid min-w-0 gap-3">
      <div role="status" className="grid min-w-0 gap-1.5">
        {state.is === "failed" ? (
          <FaultNote fault={state.fault} until={state.until} />
        ) : (
          <StatusLabel status={state.is === "ok" ? "ok" : "busy"}>{t(`numbers.box.state.${state.is}`)}</StatusLabel>
        )}
        {held && !(state.is === "failed" && state.fault === "confirm-held") && (
          <Wrong tone="warn">{t("numbers.box.state.held", { time: clock(heldUntil) })}</Wrong>
        )}
        {stepOf(box, "sms")?.state === "done" && !box.confirm.on && (
          <Wrong tone="warn">{t("numbers.box.state.off")}</Wrong>
        )}
      </div>
      {state.is === "waiting" && (
        <div className="grid min-w-0 justify-items-start gap-3 *:w-full">
          <PressLeft until={state.until} />
          <Button
            {...soft}
            className="w-auto! bg-hover"
            loading={action.busy === "stop"}
            onClick={() => action.act("stop", () => numbersBoxesPhoneStop({ id: box.id }))}
          >
            {t("common.action.stop")}
          </Button>
        </div>
      )}
    </div>
  )
}

/** The state of the box a number comes from, on the page of that number. */
export function BoxOfLine({ id, onOpen, onChanged }: { id: string; onOpen: () => void; onChanged: () => void }) {
  const known = useBox(id)
  const action = useBoxAct(known, onChanged)
  return (
    <section aria-label={t("numbers.box.name")} className="grid min-w-0 gap-2 border-y border-border py-4">
      <div className="flex min-w-0 items-center justify-between gap-3">
        <h3 className="text-sm font-medium">{t("numbers.box.name")}</h3>
        <TextButton className="max-md:min-h-11" onClick={onOpen}>
          {t("numbers.box.state.open")}
        </TextButton>
      </div>
      <BoxNow known={known} action={action} />
      {action.error}
    </section>
  )
}

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 [overflow-wrap:anywhere]">{value}</dd>
    </>
  )
}

function smsText(box: NumbersBox): string {
  const state = stepOf(box, "sms")?.state
  if (state === "done" || state === "none" || state === "failed") return t(`numbers.box.sms.${state}`)
  return t("numbers.box.sms.open")
}

function Confirming({ box, action }: { box: NumbersBox; action: BoxAct }) {
  const form = useId()
  const [asked, setAsked] = useState(false)
  const [secret, setSecret] = useState("")
  const [tried, setTried] = useState(false)
  const { way, hasCode } = box.confirm
  const phone = box.numbers.some((n) => n.phone === "ready")
  const shown: Way = asked ? "code" : way
  const save = (next: Way, value?: string) =>
    action.act("way", () => numbersBoxesConfirm({ id: box.id }, { way: next, ...(value && { secret: value }) }))
  const choose = (next: string) => {
    const found = ways.find((w) => w === next)
    setTried(false)
    setSecret("")
    setAsked(found === "code" && !hasCode)
    if (found && found !== way && (found !== "code" || hasCode)) save(found)
  }
  const about = (w: Way) =>
    w === "phone" && !phone ? t("numbers.box.confirm.phone.need") : t(`numbers.box.confirm.${w}.about`)
  return (
    <section className="grid min-w-0 gap-3">
      <div className="grid gap-1">
        <h3 className="text-sm font-medium">{t("numbers.box.confirm.title")}</h3>
        <Quiet>{t("numbers.box.confirm.about")}</Quiet>
      </div>
      <RadioGroup
        aria-label={t("numbers.box.confirm.title")}
        className="max-md:gap-5"
        value={shown}
        onValueChange={choose}
      >
        {ways.map((w) => (
          <RadioGroupItem
            key={w}
            value={w}
            label={t(`numbers.box.confirm.${w}.label`)}
            description={about(w)}
            disabled={w === "phone" && !phone && way !== "phone"}
          />
        ))}
      </RadioGroup>
      {asked && (
        <form
          id={form}
          noValidate
          autoComplete="off"
          className="grid min-w-0 gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            setTried(true)
            const value = secret.trim()
            if (!value) return
            save("code", value)
            setAsked(false)
            setSecret("")
          }}
        >
          <Field
            label={t("numbers.box.confirm.secret")}
            description={t("numbers.box.confirm.secretAbout")}
            error={tried && !secret.trim() ? t("numbers.box.problem.secret") : undefined}
          >
            <Input
              dir="ltr"
              type="password"
              autoComplete="new-password"
              maxLength={2048}
              value={secret}
              onChange={(e) => setSecret(e.target.value)}
            />
          </Field>
          <Button {...soft} type="submit" className="justify-self-start bg-hover">
            {t("common.action.save")}
          </Button>
        </form>
      )}
    </section>
  )
}

/** What Popcan could do by itself on this box and does not yet. */
function OwnUser({ box, onSetUp }: { box: NumbersBox; onSetUp: () => void }) {
  const { hasCode, noCode } = box.confirm
  if (isUnfinished(box) || (box.own && hasCode)) return null
  return (
    <div className="grid min-w-0 justify-items-start gap-3">
      {noCode ? (
        <FaultNote fault={noCode} />
      ) : (
        <Quiet>{box.own ? t("numbers.box.own.again") : t("numbers.box.own.offer")}</Quiet>
      )}
      <Button {...soft} onClick={onSetUp}>
        {t("numbers.box.own.action")}
      </Button>
    </div>
  )
}

export function BoxAccountDialog({
  account,
  onClose,
  onChanged,
  onEdit,
  onPhone,
  onCertificate,
  onRemove,
}: {
  account: NumbersAccount
  onClose: () => void
  onChanged: () => void
  onEdit: () => void
  /** Makes the telephone for this number. */
  onPhone: (number: string) => void
  onCertificate: () => void
  onRemove: () => void
}) {
  const known = useBox(account.id)
  const action = useBoxAct(known, onChanged)
  const { box } = known
  const remove = (
    <Button variant="danger-ghost" className="me-auto -ms-3.5" onClick={onRemove}>
      {t("numbersp.account.remove.action")}
    </Button>
  )
  if (!box)
    return (
      <Dialog open onOpenChange={(open) => !open && onClose()}>
        <NoBox error={known.error} onRetry={known.reload} onClose={onClose} extra={known.error && remove} />
      </Dialog>
    )
  const state = boxState(box)
  const remedy = state.is !== "failed" ? undefined : state.step === "user" ? "sign-in" : remedyOf(state.fault)
  const review = remedy === "certificate" && box.offered !== undefined
  const main = review ? onCertificate : remedy === "sign-in" ? onEdit : undefined
  const free = state.is === "ok" || state.is === "failed"
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={touch}
        title={<span dir="auto">{box.name}</span>}
        description={t("numbers.box.name")}
        footer={
          <>
            {remove}
            <Button onClick={onClose}>{t("common.action.close")}</Button>
            {main && (
              <Button variant="neutral" onClick={main}>
                {review ? t("callsp.trunk.certificate.review") : t("numbers.account.edit")}
              </Button>
            )}
          </>
        }
      >
        <div className="grid min-w-0 gap-5 pt-2">
          <BoxNow known={known} action={action} />
          <dl className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2.5 border-y border-border py-4 text-sm">
            <Fact label={t("numbers.box.fact.address")} value={box.address} />
            <Fact label={t("numbers.box.fact.user")} value={box.user} />
            <Fact label={t("numbers.box.fact.sms")} value={smsText(box)} />
          </dl>
          {box.plain && stepOf(box, "sms")?.state === "done" && <Quiet>{t("numbers.box.sms.plain")}</Quiet>}
          <section className="grid min-w-0 gap-2">
            <h3 className="text-sm font-medium">{t("numbers.box.numbers.title")}</h3>
            {box.numbers.length === 0 ? (
              <Quiet>{t("numbers.box.none.about")}</Quiet>
            ) : (
              <ul className="grid min-w-0 divide-y divide-border">
                {box.numbers.map((n) => (
                  <li key={n.number} className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2 py-2.5">
                    <span className="grid min-w-0 flex-1 basis-40 gap-0.5">
                      <span dir="ltr" className="truncate tabular-nums rtl:text-end">
                        {numberName(n)}
                      </span>
                      <span className="text-sm text-muted-foreground">{t(`numbers.box.numbers.${n.phone}`)}</span>
                    </span>
                    {n.phone === "none" && (
                      <Button
                        {...soft}
                        disabled={!free}
                        aria-label={t("numbers.box.numbers.connectOf", { number: numberName(n) })}
                        onClick={() => onPhone(n.number)}
                      >
                        {t("numbers.box.numbers.connect")}
                      </Button>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </section>
          {free && <OwnUser box={box} onSetUp={onEdit} />}
          {stepOf(box, "sms")?.state === "done" && !(box.own && box.confirm.hasCode) && (
            <Confirming box={box} action={action} />
          )}
          <div className="flex flex-wrap gap-2">
            {remedy !== "sign-in" && (
              <Button {...soft} onClick={onEdit}>
                {t("numbers.account.edit")}
              </Button>
            )}
            <Button
              {...soft}
              disabled={!free}
              loading={action.busy === "check"}
              onClick={() => action.act("check", () => numbersBoxesRefresh({ id: box.id }))}
            >
              <RotateCw aria-hidden />
              {t("numbers.box.check")}
            </Button>
          </div>
          {action.error}
        </div>
      </DialogContent>
    </Dialog>
  )
}
