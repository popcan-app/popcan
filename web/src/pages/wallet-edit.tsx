import { Button, Dialog, DialogContent, Field, Input } from "@popcan/ui"
import { useState } from "react"
import { walletGet, walletUpdate, type WalletInput, type WalletItem } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { ErrorLine, useAct } from "../lib/act"
import { formText } from "../lib/form"
import { needsReauth, Reauth } from "../shell/reauth"

const pad = (n: number) => String(n).padStart(2, "0")

export function dateFields(unixSeconds: number | undefined): { date: string; time: string } {
  if (!unixSeconds) return { date: "", time: "" }
  const d = new Date(unixSeconds * 1000)
  return {
    date: `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`,
    time: `${pad(d.getHours())}:${pad(d.getMinutes())}`,
  }
}

export interface Changes {
  title: string
  number?: string
  balance?: string
  unit?: string
  date?: string
  time?: string
}

/** What the owner changed of the item the form was opened with. */
export function changesOf(it: WalletItem, next: Changes): Partial<Changes> {
  const day = dateFields(it.deadline)
  const { title, number, balance, unit, date, time } = next
  const moved = date !== undefined && (date !== day.date || time !== day.time)
  return {
    ...(title === it.title ? {} : { title }),
    ...(number === undefined || number === (it.number ?? "") ? {} : { number }),
    ...(balance === undefined || balance === (it.balance ?? "") ? {} : { balance }),
    ...(unit === undefined || unit === (it.unit ?? "") ? {} : { unit }),
    ...(moved ? { date, time } : {}),
  }
}

/** The whole item with what the owner changed: the server keeps only what it is sent. */
export function editedItem(it: WalletItem, next: Partial<Changes>): WalletInput {
  const number = next.number ?? it.number
  const balance = next.balance ?? it.balance
  const deadline = next.date ? Math.floor(Date.parse(`${next.date}T${next.time || "00:00"}`) / 1000) : undefined
  return {
    kind: it.kind,
    title: next.title ?? it.title,
    subtitle: it.subtitle,
    app: it.app,
    color: it.color,
    number,
    codeFormat: it.codeFormat,
    codeValue: number === it.number ? it.codeValue : undefined,
    balance,
    balanceValue: balance === it.balance ? it.balanceValue : undefined,
    unit: next.unit ?? it.unit,
    status: it.status,
    deadline: next.date === undefined ? it.deadline : deadline,
    action: it.action,
    stashSlug: it.stashSlug,
    profile: it.profile,
    data: it.data,
  }
}

const numbered = new Set<WalletItem["kind"]>(["card", "giftcard", "promo", "pass", "ticket"])
const counted = new Set<WalletItem["kind"]>(["card", "giftcard", "pass"])

export function EditItem({ it, onClose, onSaved }: { it: WalletItem; onClose: () => void; onSaved: () => void }) {
  const { busy, error, act } = useAct(() => undefined)
  const [reauth, setReauth] = useState<() => void>()
  const when = dateFields(it.deadline)
  const kept = Boolean(it.key)
  const save = (next: Changes) =>
    act("save", () =>
      walletGet({ id: it.id })
        .then((latest) => walletUpdate({ id: it.id }, editedItem(latest, changesOf(it, next))))
        .then(onSaved, (e: unknown) => {
          if (!needsReauth(e)) throw e
          setReauth(() => () => save(next))
        }),
    )
  return (
    <>
      <Dialog open onOpenChange={(open) => !open && onClose()}>
        <DialogContent
          {...kitProps.dialogContent}
          title={t("wallet.edit.title", { kind: it.kind })}
          footer={
            <>
              <Button onClick={onClose}>{t("common.action.cancel")}</Button>
              <Button type="submit" form="wallet-edit" variant="neutral" loading={busy === "save"}>
                {t("common.action.save")}
              </Button>
            </>
          }
        >
          <form
            id="wallet-edit"
            className="grid gap-5 py-2"
            onSubmit={(e) => {
              e.preventDefault()
              const f = e.currentTarget
              const title = formText(f, "title").trim()
              if (!title) return
              save({
                title,
                ...(numbered.has(it.kind) ? { number: formText(f, "number").trim() } : {}),
                ...(counted.has(it.kind)
                  ? { balance: formText(f, "balance").trim(), unit: formText(f, "unit").trim() }
                  : {}),
                ...(it.kind === "ticket" ? { date: formText(f, "date"), time: formText(f, "time") } : {}),
              })
            }}
          >
            <Field label={t("wallet.edit.name")}>
              <Input name="title" required maxLength={200} defaultValue={it.title} />
            </Field>
            {numbered.has(it.kind) && (
              <Field
                label={t("wallet.new.number")}
                description={it.codeFormat === "none" ? undefined : t("wallet.edit.numberHint")}
              >
                <Input name="number" dir="ltr" maxLength={128} autoComplete="off" defaultValue={it.number} />
              </Field>
            )}
            {counted.has(it.kind) && (
              <div className="grid grid-cols-2 gap-3">
                <Field label={t("wallet.new.balance")}>
                  <Input name="balance" maxLength={40} defaultValue={it.balance} />
                </Field>
                <Field label={t("wallet.edit.unit")}>
                  <Input name="unit" maxLength={20} defaultValue={it.unit} />
                </Field>
              </div>
            )}
            {it.kind === "ticket" && (
              <div className="grid grid-cols-2 gap-3">
                <Field label={t("wallet.edit.day")}>
                  <Input name="date" type="date" defaultValue={when.date} />
                </Field>
                <Field label={t("wallet.edit.time")}>
                  <Input name="time" type="time" defaultValue={when.time} />
                </Field>
              </div>
            )}
            {kept && <p className="text-sm text-pretty text-muted-foreground">{t("wallet.edit.hint")}</p>}
            <ErrorLine text={error} />
          </form>
        </DialogContent>
      </Dialog>
      {reauth && (
        <Reauth
          open
          onOpenChange={(open) => !open && setReauth(undefined)}
          onDone={() => {
            setReauth(undefined)
            reauth()
          }}
        />
      )}
    </>
  )
}
