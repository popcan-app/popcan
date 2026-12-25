import {
  Button,
  cn,
  Dialog,
  DialogContent,
  Field,
  Input,
  RadioGroup,
  RadioGroupItem,
  SettingsSelect,
  Switch,
} from "@popcan/ui"
import { Collapse } from "@popcan/ui/motion"
import { useId, useRef, useState } from "react"
import { mailAccountsCreate, mailAccountsUpdate, type MailAccount } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine, errorText } from "../../lib/act"
import {
  BOX_PROBLEMS,
  boxProblem,
  emptyForm,
  formOf,
  formProblem,
  incomingOf,
  inputOf,
  needsSignInPage,
  outgoingOf,
  type BoxProblem,
  type FormProblem,
  type MailboxForm,
  type ServerForm,
} from "./mail-model"
import { field, soft, tallButton, tap } from "./parts"

const SECURITY = [
  { value: "tls", label: "mailp.account.security.tls" },
  { value: "starttls", label: "mailp.account.security.starttls" },
  { value: "none", label: "mailp.account.security.none" },
] as const

type Problem = FormProblem | BoxProblem

function ServerFields({
  value,
  onChange,
  error,
  address,
}: {
  value: ServerForm
  onChange: (next: ServerForm) => void
  error?: string
  address: string
}) {
  return (
    <div className="grid min-w-0 gap-4">
      <Field label={t("mailp.account.field.host")} error={error}>
        <Input
          className={field}
          dir="ltr"
          maxLength={253}
          autoCapitalize="none"
          spellCheck={false}
          value={value.host}
          onChange={(e) => onChange({ ...value, host: e.target.value })}
        />
      </Field>
      <div className="grid min-w-0 grid-cols-[6rem_minmax(0,1fr)] gap-3">
        <Field label={t("mailp.account.field.port")}>
          <Input
            className={cn(field, "tabular-nums")}
            inputMode="numeric"
            maxLength={5}
            value={value.port}
            onChange={(e) => onChange({ ...value, port: e.target.value })}
          />
        </Field>
        <Field label={t("mailp.account.field.security")}>
          <SettingsSelect
            label={t("mailp.account.field.security")}
            className="min-h-8 w-full max-w-none max-md:min-h-11"
            value={value.security}
            onValueChange={(next) =>
              onChange({ ...value, security: SECURITY.find((x) => x.value === next)?.value ?? "tls" })
            }
            options={SECURITY.map((x) => ({ value: x.value, label: t(x.label) }))}
          />
        </Field>
      </div>
      <Field label={t("mailp.account.field.username.label")}>
        <Input
          className={field}
          maxLength={254}
          autoCapitalize="none"
          autoComplete="off"
          spellCheck={false}
          placeholder={address || t("mailp.account.field.username.placeholder")}
          value={value.user}
          onChange={(e) => onChange({ ...value, user: e.target.value })}
        />
      </Field>
    </div>
  )
}

function Form({ box, onClose, onSaved }: { box?: MailAccount; onClose: () => void; onSaved: () => void }) {
  const formId = useId()
  const [f, setF] = useState<MailboxForm>(() => (box ? formOf(box) : emptyForm()))
  const set = (change: Partial<MailboxForm>) => setF((now) => ({ ...now, ...change }))
  const lost = box !== undefined && (box.error === "auth" || box.error === "secret" || !box.hasPassword)
  const [problem, setProblem] = useState<Problem | undefined>(() =>
    box?.enabled && (box.error === "auth" || box.error === "secret" || box.error === "invalid") ? box.error : undefined,
  )
  const [failure, setFailure] = useState<string>()
  const [servers, setServers] = useState(box?.error === "invalid")
  const [busy, setBusy] = useState(false)
  const form = useRef<HTMLFormElement>(null)
  const passwordRef = useRef<HTMLInputElement>(null)
  const address = f.address.trim()
  const incoming = incomingOf(f)
  const blocked = needsSignInPage(address)
  const stop = (next: Problem) => {
    setProblem(next)
    if (next === "host" || next === "connect" || next === "invalid") setServers(true)
    if (next === "auth" || next === "secret" || next === "password") return passwordRef.current?.focus()
    setTimeout(() =>
      form.current?.querySelector<HTMLElement>("input[aria-invalid=true], [data-wrong] [role=radio]")?.focus(),
    )
    return undefined
  }
  const submit = () => {
    if (blocked || busy) return
    const lacks = formProblem(f, { password: !box || !box.hasPassword, agents: !box })
    setFailure(undefined)
    if (lacks) return stop(lacks)
    setProblem(undefined)
    setBusy(true)
    const body = inputOf(f, box?.enabled ?? true)
    ;(box ? mailAccountsUpdate({ id: box.id }, body) : mailAccountsCreate(body))
      .then(() => {
        onSaved()
        onClose()
      })
      .catch((e: unknown) => {
        const why = boxProblem(e)
        if (why) stop(why)
        if (!why || why === "server" || why === "storage") setFailure(why ? t(BOX_PROBLEMS[why].title) : errorText(e))
        setBusy(false)
      })
  }
  const passwordError =
    problem === "auth"
      ? t(f.password ? "mailp.dialog.password.refused" : "mailp.dialog.password.last")
      : problem === "secret"
        ? t("mailp.dialog.password.lost")
        : problem === "password"
          ? t("mailp.dialog.password.missing")
          : undefined
  const hostError =
    problem === "connect"
      ? t("mailp.dialog.host.away")
      : problem === "host" || problem === "invalid"
        ? t("mailp.dialog.host.missing")
        : undefined
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={box ? t("mailp.account.edit.title", { name: box.name }) : t("mailp.dialog.connect")}
      description={box ? undefined : t("mailp.dialog.separate")}
      footer={
        <>
          <Button className={tallButton} onClick={onClose}>
            {t("common.action.cancel")}
          </Button>
          <Button
            type="submit"
            form={formId}
            variant="neutral"
            className={tallButton}
            loading={busy}
            disabled={blocked}
          >
            {box ? t("common.action.save") : busy ? t("mailp.box.checking") : t("mailp.dialog.go")}
          </Button>
        </>
      }
    >
      <form
        ref={form}
        id={formId}
        noValidate
        autoComplete="off"
        className="grid min-w-0 gap-4 pt-2 pb-3"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        <Field
          label={t("mailp.dialog.address")}
          error={
            blocked
              ? t("mailp.dialog.signInPage")
              : problem === "address"
                ? t("mailp.dialog.addressMissing")
                : undefined
          }
        >
          <Input
            className={field}
            type="email"
            maxLength={254}
            value={f.address}
            onChange={(e) => {
              set({ address: e.target.value })
              if (problem === "address") setProblem(undefined)
            }}
          />
        </Field>
        <Field
          label={t("mailp.account.field.password.label")}
          description={t(box && !lost ? "mailp.dialog.password.keep" : "mailp.dialog.password.app")}
          error={passwordError}
        >
          <Input
            className={field}
            type="password"
            autoComplete="new-password"
            maxLength={1000}
            ref={passwordRef}
            autoFocus={lost}
            value={f.password}
            onChange={(e) => {
              set({ password: e.target.value })
              if (passwordError) setProblem(undefined)
            }}
          />
        </Field>
        <Field label={t("mailp.dialog.name")}>
          <Input
            className={field}
            maxLength={100}
            placeholder={address.split("@")[0] || t("mailp.dialog.nameExample")}
            value={f.name}
            onChange={(e) => set({ name: e.target.value })}
          />
        </Field>

        {!box && (
          <div className="grid min-w-0 gap-2 border-t border-border pt-4">
            <div className="grid gap-0.5">
              <p id={`${formId}-agents`} className="font-medium">
                {t("mailp.dialog.agents.title")}
              </p>
              <p className="text-muted-foreground">{t("mailp.dialog.agents.text")}</p>
            </div>
            <RadioGroup
              aria-labelledby={`${formId}-agents`}
              data-wrong={problem === "agents" ? "" : undefined}
              aria-describedby={problem === "agents" ? `${formId}-agents-error` : undefined}
              value={f.agents === undefined ? "" : f.agents ? "yes" : "no"}
              onValueChange={(next) => {
                set({ agents: next === "yes" })
                if (problem === "agents") setProblem(undefined)
              }}
              className="max-md:*:min-h-11 max-md:*:items-center"
            >
              <RadioGroupItem value="yes" label={t("mailp.dialog.agents.yes")} />
              <RadioGroupItem value="no" label={t("mailp.dialog.agents.no")} />
            </RadioGroup>
            <div id={`${formId}-agents-error`}>
              <ErrorLine text={problem === "agents" ? t("mailp.dialog.agents.missing") : undefined} />
            </div>
          </div>
        )}

        <div className="grid min-w-0 border-t border-border pt-2">
          <div className={cn("flex min-w-0 items-center gap-3", servers ? "pt-2 pb-4" : "min-h-13")}>
            <div className="grid min-w-0 flex-1">
              <p className="font-medium">{t("mailp.dialog.incoming")}</p>
              {!servers && (
                <p className="truncate text-muted-foreground" title={incoming.host}>
                  {incoming.host
                    ? t("mailp.dialog.hostPort", { host: incoming.host, port: incoming.port })
                    : t("mailp.dialog.guessed")}
                </p>
              )}
            </div>
            {!servers && (
              <Button
                variant="ghost"
                className={soft}
                aria-label={t("mailp.dialog.changeIncoming")}
                onClick={() => setServers(true)}
              >
                {t("mailp.dialog.change")}
              </Button>
            )}
          </div>
          <Collapse open={servers} className="-mx-1">
            <div className="px-1 pb-5">
              <ServerFields
                value={incoming}
                address={address}
                error={hostError}
                onChange={(next) => {
                  set({ incoming: next })
                  if (hostError) setProblem(undefined)
                }}
              />
            </div>
          </Collapse>
          <label
            htmlFor={`${formId}-send`}
            className={cn("flex min-h-13 min-w-0 items-center gap-3 border-t border-border py-2", tap)}
          >
            <span className="grid min-w-0 flex-1">
              <span className="font-medium">{t("mailp.dialog.send.label")}</span>
              <span className="text-muted-foreground">{t("mailp.dialog.send.text")}</span>
            </span>
            <Switch id={`${formId}-send`} checked={f.sending} onCheckedChange={(sending) => set({ sending })} />
          </label>
          <Collapse open={f.sending} className="-mx-1">
            <div className="grid min-w-0 gap-4 px-1 pt-2 pb-2">
              <p className="font-medium">{t("mailp.dialog.outgoing")}</p>
              <ServerFields
                value={outgoingOf(f)}
                address={incoming.user.trim() || address}
                error={problem === "sendHost" ? t("mailp.dialog.host.sending") : undefined}
                onChange={(outgoing) => {
                  set({ outgoing })
                  if (problem === "sendHost") setProblem(undefined)
                }}
              />
              <Field label={t("mailp.dialog.send.password")} description={t("mailp.dialog.send.same")}>
                <Input
                  className={field}
                  type="password"
                  autoComplete="new-password"
                  maxLength={1000}
                  value={f.sendPassword}
                  onChange={(e) => set({ sendPassword: e.target.value })}
                />
              </Field>
              <Field label={t("mailp.dialog.send.name")}>
                <Input
                  className={field}
                  maxLength={200}
                  value={f.sentName}
                  onChange={(e) => set({ sentName: e.target.value })}
                />
              </Field>
            </div>
          </Collapse>
        </div>
        <ErrorLine text={failure} />
      </form>
    </DialogContent>
  )
}

/** Connects a mailbox, or edits the one it gets. The server tries a mailbox before it keeps it. */
export function MailboxDialog({
  open,
  box,
  onClose,
  onSaved,
}: {
  open: boolean
  box?: MailAccount
  onClose: () => void
  onSaved: () => void
}) {
  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      {open && <Form key={box?.id ?? "new"} box={box} onClose={onClose} onSaved={onSaved} />}
    </Dialog>
  )
}
