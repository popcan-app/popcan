import {
  Button,
  Dialog,
  DialogContent,
  Field,
  Input,
  LinkRow,
  LinkRowList,
  RadioGroup,
  RadioGroupItem,
} from "@popcan/ui"
import { useId, useState, type ReactNode } from "react"
import {
  numbersAccountsCreate,
  numbersAccountsUpdate,
  type CallNotice,
  type NumbersAccount,
  type NumbersLine,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { errorText } from "../../lib/act"
import { navigate } from "../../lib/router"
import { phraseOf } from "../calls/calls-model"
import { settingsPath } from "../settings/map"
import { Webhook } from "./accounts"
import { Failed, openRow, Quiet, soft, touch } from "./bits"
import {
  accountFields,
  connectInput,
  connectProblem,
  emptyConnect,
  fieldsOf,
  hookState,
  providers,
  secretKinds,
  type ConnectForm,
  type HookState,
  type Provider,
  type ProviderAccount,
} from "./numbers-model"

const REFUSED = "the provider refused these credentials"

export function ServiceChoices({
  onService,
  onBox,
  onSip,
}: {
  onService: (p: Provider) => void
  /** Missing while this server cannot connect a box. */
  onBox?: () => void
  onSip: () => void
}) {
  return (
    <LinkRowList variant="plain" className="[&>li:last-child]:border-b-0">
      {providers.map((p) => {
        const service = t(`numbersp.provider.${p}`)
        return (
          <LinkRow
            key={p}
            className={openRow}
            label={service}
            description={t("numbers.connect.service.about", { service })}
            onClick={() => onService(p)}
          />
        )
      })}
      {onBox && (
        <LinkRow
          className={openRow}
          label={t("numbers.box.name")}
          description={t("numbers.box.about")}
          onClick={onBox}
        />
      )}
      <LinkRow
        className={openRow}
        label={t("numbers.connect.sip.label")}
        description={t("numbers.connect.sip.about")}
        onClick={onSip}
      />
    </LinkRowList>
  )
}

function problemText(p: Provider, problem: NonNullable<ReturnType<typeof connectProblem>>): string {
  if (problem === "secret") return t(`numbers.connect.secretMissing.${secretKinds[p]}`)
  if (problem === "account" && p !== "telnyx") return t(`numbers.connect.accountMissing.${p}`)
  return t(`numbersp.account.problem.${problem}`)
}

/** The sign-in to a service: a new one, or the one of an account there is. */
function SignIn({
  provider,
  account,
  onBack,
  onClose,
  onDone,
}: {
  provider: Provider
  account?: ProviderAccount
  onBack?: () => void
  onClose: () => void
  onDone: (account: NumbersAccount) => void
}) {
  const service = t(`numbersp.provider.${provider}`)
  const form = useId()
  const [f, setF] = useState<ConnectForm>(() =>
    account
      ? {
          ...emptyConnect(provider, account.name),
          account: account.account ?? "",
          publicKey: account.publicKey ?? "",
        }
      : emptyConnect(provider, service),
  )
  const [tried, setTried] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const need = fieldsOf(provider)
  const problem = tried ? connectProblem(f, account !== undefined) : undefined
  const wrong = (field: NonNullable<typeof problem>) => (problem === field ? problemText(provider, problem) : undefined)
  const edit = (k: keyof ConnectForm) => (e: { target: { value: string } }) =>
    setF((x) => ({ ...x, [k]: e.target.value }))
  const submit = () => {
    setTried(true)
    if (connectProblem(f, account !== undefined)) return
    setBusy(true)
    setError(undefined)
    const body = connectInput(f)
    ;(account ? numbersAccountsUpdate({ id: account.id }, body) : numbersAccountsCreate(body))
      .then(onDone)
      .catch((e: unknown) =>
        setError(
          e instanceof ApiError && e.message === REFUSED ? t("numbers.connect.refused", { service }) : errorText(e),
        ),
      )
      .finally(() => setBusy(false))
  }
  const accountLabel = accountFields[provider]
  const keep = account?.hasSecret ? t("numbersp.account.field.secret.keep") : undefined
  return (
    <DialogContent
      {...kitProps.dialogContent}
      className={touch}
      title={
        account
          ? t("numbersp.account.edit.title", { name: account.name })
          : t("numbersp.account.connect.title", { provider: service })
      }
      description={account ? undefined : t("numbers.connect.about")}
      footer={
        <>
          {onBack ? (
            <Button onClick={onBack}>{t("numbers.connect.back")}</Button>
          ) : (
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
          )}
          <Button variant="neutral" type="submit" form={form} loading={busy}>
            {account ? t("common.action.save") : t("numbers.connect.action")}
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
        {need.account && accountLabel && (
          <Field label={t(accountLabel)} error={wrong("account")}>
            <Input dir="ltr" autoComplete="off" maxLength={200} value={f.account} onChange={edit("account")} />
          </Field>
        )}
        <Field label={t(`numbersp.account.field.secret.${provider}`)} description={keep} error={wrong("secret")}>
          <Input
            dir="ltr"
            type="password"
            autoComplete="new-password"
            maxLength={1000}
            value={f.secret}
            onChange={edit("secret")}
          />
        </Field>
        {need.publicKey && (
          <Field
            label={t("numbersp.account.field.publicKey")}
            description={t("numbers.connect.publicKeyAbout")}
            error={wrong("publicKey")}
          >
            <Input dir="ltr" autoComplete="off" maxLength={64} value={f.publicKey} onChange={edit("publicKey")} />
          </Field>
        )}
        {need.signatureSecret && (
          <Field
            label={t("numbersp.account.field.signatureSecret.label")}
            description={keep ?? t("numbersp.account.field.signatureSecret.hint")}
            error={wrong("signatureSecret")}
          >
            <Input
              dir="ltr"
              type="password"
              autoComplete="new-password"
              maxLength={200}
              value={f.signatureSecret}
              onChange={edit("signatureSecret")}
            />
          </Field>
        )}
        <Field label={t("numbers.connect.name")} description={t("numbers.connect.nameAbout")} error={wrong("name")}>
          <Input dir="auto" maxLength={100} value={f.name} onChange={edit("name")} />
        </Field>
        <Failed text={error} />
        {!account && <Quiet className="text-xs">{t("numbers.connect.tryFirst")}</Quiet>}
      </form>
    </DialogContent>
  )
}

export function EditServiceDialog({
  account,
  onClose,
  onChanged,
}: {
  account: ProviderAccount
  onClose: () => void
  onChanged: () => void
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <SignIn
        provider={account.provider}
        account={account}
        onClose={onClose}
        onDone={() => {
          onChanged()
          onClose()
        }}
      />
    </Dialog>
  )
}

export function ConnectDialog({
  provider: started,
  accounts,
  lines,
  hookOrigin,
  onBox,
  onSip,
  onCalls,
  onChanged,
  onClose,
}: {
  provider?: Provider
  accounts: readonly NumbersAccount[]
  lines: readonly NumbersLine[]
  hookOrigin: string | undefined
  onBox?: () => void
  onSip: () => void
  onCalls: (line: string) => void
  onChanged: () => void
  onClose: () => void
}) {
  const [provider, setProvider] = useState(started)
  const [made, setMade] = useState<NumbersAccount>()
  const [sms, setSms] = useState<HookState>()
  const [asFirst] = useState(lines.length === 0)
  const account = accounts.find((a) => a.id === made?.id) ?? made
  const known = accounts.some((a) => a.id === made?.id)
  const found = lines.filter((l) => l.account === account?.id)
  const service = provider ? t(`numbersp.provider.${provider}`) : ""
  const leave = (state: HookState) => {
    if (asFirst && found.length > 0) setSms(state)
    else onClose()
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      {!provider ? (
        <DialogContent
          {...kitProps.dialogContent}
          className={touch}
          title={t("numbers.connect.choose.title")}
          description={t("numbers.connect.choose.about")}
          footer={<Button onClick={onClose}>{t("common.action.cancel")}</Button>}
        >
          <ServiceChoices onBox={onBox} onSip={onSip} onService={setProvider} />
        </DialogContent>
      ) : !account ? (
        <SignIn
          key={provider}
          provider={provider}
          onBack={() => setProvider(undefined)}
          onClose={onClose}
          onDone={(a) => {
            setMade(a)
            onChanged()
          }}
        />
      ) : sms ? (
        <FirstNumber
          numbers={found}
          service={service}
          sms={sms}
          onHook={() => setSms(undefined)}
          onCalls={() => onCalls(found[0]?.id ?? "")}
          onClose={onClose}
        />
      ) : (
        <DialogContent
          {...kitProps.dialogContent}
          className={touch}
          title={t("numbers.connect.hook.title")}
          description={known ? t("numbers.connect.hook.about", { service, count: found.length }) : undefined}
          footer={
            <>
              <Button disabled={!known} onClick={() => leave(hookState(account))}>
                {t("numbers.connect.hook.later")}
              </Button>
              {hookOrigin ? (
                <Button variant="neutral" disabled={!known} onClick={() => leave("set")}>
                  {t("numbers.connect.hook.done")}
                </Button>
              ) : (
                <Button variant="neutral" onClick={() => navigate(settingsPath("address"))}>
                  {t("numbers.connect.hook.openAddress")}
                </Button>
              )}
            </>
          }
        >
          <div className="grid gap-4 pt-2">
            <Webhook account={account} hookOrigin={hookOrigin} />
            <Quiet className="text-xs">{t("numbers.connect.hook.again")}</Quiet>
          </div>
        </DialogContent>
      )}
    </Dialog>
  )
}

export function Now({ label, children, action }: { label: string; children: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2 py-3.5">
      <dt className="w-14 shrink-0 font-medium">{label}</dt>
      <dd className="min-w-0 flex-1 basis-40 leading-normal text-muted-foreground">{children}</dd>
      {action && <dd className="shrink-0">{action}</dd>}
    </div>
  )
}

function FirstNumber({
  numbers,
  service,
  sms,
  onHook,
  onCalls,
  onClose,
}: {
  numbers: readonly NumbersLine[]
  service: string
  sms: HookState
  onHook: () => void
  onCalls: () => void
  onClose: () => void
}) {
  return (
    <DialogContent
      {...kitProps.dialogContent}
      className={touch}
      title={t("numbers.connect.first.title", { count: numbers.length })}
      description={<span dir="ltr">{numbers.map((l) => l.number).join(", ")}</span>}
      footer={
        <Button variant="neutral" onClick={onClose}>
          {t("common.action.done")}
        </Button>
      }
    >
      <div className="grid gap-4 pt-2">
        <dl className="grid divide-y divide-border border-y border-border">
          <Now
            label={t("inbox.calls.line.sms")}
            action={
              sms !== "set" && (
                <Button {...soft} onClick={onHook}>
                  {t("numbers.connect.first.setHook")}
                </Button>
              )
            }
          >
            {t(`numbers.connect.first.sms.${sms}`)}
          </Now>
          <Now
            label={t("inbox.calls.line.calls")}
            action={
              <Button {...soft} onClick={onCalls}>
                {t("numbers.line.addCalls")}
              </Button>
            }
          >
            {t("numbers.connect.first.callsNeed", { service })}
          </Now>
        </dl>
        <Quiet>{t("numbers.connect.first.sites")}</Quiet>
      </div>
    </DialogContent>
  )
}

const recordChoices: readonly { value: string; label: MessageKey }[] = [
  { value: "manual", label: "callsp.record.manual" },
  { value: "waits", label: "callsp.record.waits" },
  { value: "every", label: "callsp.record.every" },
]

export const recordOptions = () => recordChoices.map(({ value, label }) => ({ value, label: t(label) }))

/** What to know before a line of this server rings for the first time. */
export function FirstCalls({
  number,
  record,
  notice,
  transcribe,
  onRecord,
  onClose,
}: {
  number: string
  record: string | undefined
  notice: CallNotice | undefined
  transcribe: string | undefined
  onRecord: (when: string) => void
  onClose: () => void
}) {
  const phrase = notice?.scope === "on" && !notice.own ? phraseOf(notice.phrases, notice.language, transcribe) : ""
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={touch}
        title={t("numbers.firstCalls.title")}
        description={t("numbers.firstCalls.about", { number })}
        footer={
          <Button variant="neutral" onClick={onClose}>
            {t("common.action.done")}
          </Button>
        }
      >
        <div className="grid gap-5 pt-2">
          <section className="grid gap-3">
            <h3 className="text-sm font-medium">{t("inbox.calls.settings.record.label")}</h3>
            <RadioGroup
              aria-label={t("inbox.calls.settings.record.label")}
              className="max-md:gap-5"
              value={record ?? "manual"}
              onValueChange={onRecord}
            >
              {recordOptions().map(({ value, label }) => (
                <RadioGroupItem key={value} value={value} label={label} />
              ))}
            </RadioGroup>
          </section>
          <div className="grid gap-2 border-t border-border pt-4">
            {phrase && (
              <>
                <Quiet>{t("numbers.firstCalls.law")}</Quiet>
                <p dir="auto" className="text-sm">{`“${phrase}”`}</p>
              </>
            )}
            {transcribe !== "local" && transcribe !== "any" && <Quiet>{t("numbers.firstCalls.listen")}</Quiet>}
            <Quiet>{t("callsp.trunk.sites")}</Quiet>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}
