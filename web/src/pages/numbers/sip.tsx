import {
  Button,
  cn,
  CopyButton,
  Dialog,
  DialogContent,
  Field,
  Input,
  SettingsRow,
  SettingsSelect,
  Switch,
} from "@popcan/ui"
import { Collapse } from "@popcan/ui/motion"
import { ChevronDown } from "lucide-react"
import { useId, useState } from "react"
import {
  callsTrunksCertificate,
  callsTrunksCreate,
  callsTrunksUpdate,
  type NumbersLine,
  type SipTrunk,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copy, errorText } from "../../lib/act"
import { announce } from "../../lib/announcer"
import {
  emptyTrunk,
  extensionForm,
  fingerprintText,
  newLine,
  transports,
  trunkForm,
  trunkInput,
  trunkProblem,
  withTransport,
  type TrunkForm,
} from "../calls/calls-model"
import { Failed, Quiet, wideSelect, Wrong, touch } from "./bits"
import { lineName } from "./lines"

function summary(f: TrunkForm): string {
  if (f.transport !== "tls") return t("numbers.sip.summary.plain", { transport: f.transport.toUpperCase() })
  return f.srtp ? t("numbers.sip.summary.full") : t("numbers.sip.summary.half")
}

const start = (
  trunk: SipTrunk | undefined,
  beside: SipTrunk | undefined,
  target: NumbersLine | undefined,
): TrunkForm => {
  if (trunk) return trunkForm(trunk)
  if (beside) return extensionForm(beside)
  return { ...withTransport(emptyTrunk(""), "tls"), line: target?.id ?? newLine }
}

/** The sign-in to a SIP server: a new account, another extension beside one, or an account there is. */
export function SipDialog({
  trunk,
  beside,
  target,
  free,
  onClose,
  onDone,
}: {
  trunk?: SipTrunk
  beside?: SipTrunk
  target?: NumbersLine
  /** The numbers no SIP account carries yet. */
  free: readonly NumbersLine[]
  onClose: () => void
  onDone: (trunk: SipTrunk) => void
}) {
  const more = useId()
  const id = useId()
  const [open, setOpen] = useState(false)
  const [tried, setTried] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [f, setF] = useState(() => start(trunk, beside, target))
  const set = (part: Partial<TrunkForm>) => setF((x) => ({ ...x, ...part }))
  const editing = trunk !== undefined
  const chosen = free.find((l) => l.id === f.line)
  const plain = beside
    ? t("numbers.sip.name.extension", { user: f.username.trim() })
    : chosen
      ? t("numbers.sip.name.calls", { name: lineName(chosen) })
      : [f.host.trim(), f.username.trim()].filter(Boolean).join(", ")
  const form: TrunkForm = {
    ...f,
    name: (f.name.trim() || plain).slice(0, 100),
    number: f.line === newLine ? f.number : "",
  }
  const problem = tried ? trunkProblem(form, editing) : undefined
  const wrong = (field: NonNullable<typeof problem>) =>
    problem === field ? t(`callsp.trunk.problem.${field}`) : undefined
  const submit = () => {
    setTried(true)
    const now = trunkProblem(form, editing)
    if (now === "port" || now === "name") setOpen(true)
    if (now) return
    setBusy(true)
    setError(undefined)
    const body = trunkInput(form, editing)
    ;(trunk ? callsTrunksUpdate({ id: trunk.id }, body) : callsTrunksCreate(body))
      .then(onDone)
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(next) => !next && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={touch}
        title={
          trunk
            ? t("numbersp.account.edit.title", { name: trunk.name })
            : beside
              ? t("callsp.trunk.extension.title", { server: beside.host })
              : target
                ? t("numbers.sip.forLine", { number: target.number })
                : t("numbers.sip.title")
        }
        description={
          trunk
            ? undefined
            : beside
              ? t("numbers.sip.beside", { name: beside.name })
              : target
                ? t("numbers.sip.forLineAbout")
                : t("numbers.sip.about")
        }
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button variant="neutral" type="submit" form={id} loading={busy}>
              {trunk ? t("common.action.save") : beside ? t("numbers.sip.add") : t("numbers.connect.action")}
            </Button>
          </>
        }
      >
        <form
          id={id}
          noValidate
          autoComplete="off"
          className="grid gap-4 pt-2"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          {!beside && (
            <Field label={t("callsp.trunk.field.host")} error={wrong("host")}>
              <Input
                dir="ltr"
                autoCapitalize="none"
                spellCheck={false}
                maxLength={253}
                placeholder="sip.example.net"
                value={f.host}
                onChange={(e) => set({ host: e.target.value })}
              />
            </Field>
          )}
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("callsp.trunk.field.username")} error={wrong("username")}>
              <Input
                dir="ltr"
                autoCapitalize="none"
                spellCheck={false}
                maxLength={128}
                value={f.username}
                onChange={(e) => set({ username: e.target.value })}
              />
            </Field>
            <Field
              label={t("callsp.trunk.field.password")}
              description={trunk?.hasPassword ? t("numbersp.account.field.secret.keep") : undefined}
              error={wrong("password")}
            >
              <Input
                type="password"
                autoComplete="new-password"
                maxLength={256}
                value={f.password}
                onChange={(e) => set({ password: e.target.value })}
              />
            </Field>
          </div>
          {!editing && !beside && !target && free.length > 0 && (
            <Field label={t("numbers.sip.for")} description={t("numbers.sip.forAbout")}>
              <SettingsSelect
                label={t("numbers.sip.for")}
                className={wideSelect}
                value={f.line}
                onValueChange={(line) => set({ line })}
                options={[
                  { value: newLine, label: t("callsp.trunk.field.lineNew") },
                  ...free.map((l) => ({ value: l.id, label: l.label ? `${l.label}, ${l.number}` : l.number })),
                ]}
              />
            </Field>
          )}
          {!editing && !beside && f.line === newLine && (
            <Field label={t("callsp.trunk.field.number")} description={t("numbers.sip.number")} error={wrong("number")}>
              <Input
                dir="ltr"
                type="tel"
                maxLength={32}
                className="tabular-nums"
                value={f.number}
                onChange={(e) => set({ number: e.target.value })}
              />
            </Field>
          )}
          {!beside && (
            <div className="border-y border-border">
              <button
                type="button"
                aria-expanded={open}
                aria-controls={more}
                onClick={() => setOpen(!open)}
                className="flex min-h-12 w-full min-w-0 items-center gap-3 rounded-sm text-start outline-hidden focus-visible:outline-2 focus-visible:outline-ring"
              >
                <span className="font-medium">{t("numbers.sip.connection")}</span>
                <span className="min-w-0 flex-1 truncate text-end text-muted-foreground">{summary(f)}</span>
                <ChevronDown
                  aria-hidden
                  className={cn(
                    "size-4 shrink-0 text-muted-foreground transition-transform duration-150",
                    open && "rotate-180",
                  )}
                />
              </button>
              <Collapse id={more} open={open} keepMounted>
                <div className="grid gap-4 px-0.5 pt-1 pb-5">
                  <div className="grid grid-cols-[minmax(0,1fr)_7rem] gap-3">
                    <Field label={t("callsp.trunk.field.transport")}>
                      <SettingsSelect
                        label={t("callsp.trunk.field.transport")}
                        className={wideSelect}
                        value={f.transport}
                        onValueChange={(v) => setF((x) => withTransport(x, transports.find((o) => o === v) ?? "tls"))}
                        options={["tls", "tcp", "udp"].map((v) => ({
                          value: v,
                          label: v === "tls" ? t("numbers.sip.tls") : v.toUpperCase(),
                        }))}
                      />
                    </Field>
                    <Field label={t("callsp.trunk.field.port")} error={wrong("port")}>
                      <Input
                        dir="ltr"
                        inputMode="numeric"
                        maxLength={5}
                        placeholder={t("callsp.trunk.field.portAuto")}
                        value={f.port}
                        onChange={(e) => set({ port: e.target.value })}
                      />
                    </Field>
                  </div>
                  {f.transport === "tls" ? (
                    <SettingsRow
                      className="min-h-0 px-0 py-0"
                      label={t("callsp.trunk.field.srtp")}
                      description={t("numbers.sip.srtp")}
                    >
                      <Switch
                        aria-label={t("callsp.trunk.field.srtp")}
                        checked={f.srtp}
                        onCheckedChange={(srtp) => set({ srtp })}
                      />
                    </SettingsRow>
                  ) : (
                    <Quiet className="text-xs">{t("callsp.trunk.field.transportPlain")}</Quiet>
                  )}
                  <Field
                    label={t("numbers.connect.name")}
                    description={t("numbers.connect.nameAbout")}
                    error={wrong("name")}
                  >
                    <Input
                      dir="auto"
                      maxLength={100}
                      placeholder={plain}
                      value={f.name}
                      onChange={(e) => set({ name: e.target.value })}
                    />
                  </Field>
                  <div className="grid gap-4 sm:grid-cols-2">
                    <Field label={t("callsp.trunk.field.domain")} description={t("callsp.trunk.field.domainHint")}>
                      <Input
                        dir="ltr"
                        maxLength={253}
                        value={f.domain}
                        onChange={(e) => set({ domain: e.target.value })}
                      />
                    </Field>
                    <Field label={t("numbers.sip.signIn")} description={t("numbers.sip.signInAbout")}>
                      <Input
                        dir="ltr"
                        maxLength={128}
                        value={f.authUser}
                        onChange={(e) => set({ authUser: e.target.value })}
                      />
                    </Field>
                  </div>
                </div>
              </Collapse>
            </div>
          )}
          <Failed text={error} />
          {!editing && !beside && (
            <Quiet className="text-xs">{chosen ? t("numbers.sip.note.provider") : t("numbers.sip.note.own")}</Quiet>
          )}
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function Fingerprint({ value }: { value: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <div className="grid min-w-0 gap-1.5 border-y border-border py-4">
      <div className="flex min-w-0 items-center justify-between gap-3">
        <h3 className="text-xs text-muted-foreground">{t("callsp.trunk.certificate.fingerprint")}</h3>
        <CopyButton
          {...kitProps.copyButton}
          copied={copied}
          onClick={() => copy(fingerprintText(value), () => setCopied(true))}
        />
      </div>
      <code
        dir="ltr"
        className="grid grid-cols-[repeat(8,auto)] justify-between gap-y-1.5 font-mono text-base select-all"
      >
        {(value.match(/../g) ?? []).map((pair, i) => (
          // oxlint-disable-next-line react/no-array-index-key
          <span key={i}>{pair.toUpperCase()}</span>
        ))}
      </code>
    </div>
  )
}

export function CertificateDialog({
  trunk,
  onClose,
  onChanged,
}: {
  trunk: SipTrunk
  onClose: () => void
  onChanged: () => void
}) {
  const shown = trunk.certificate
  const changed = Boolean(trunk.accepted)
  if (!shown) return null
  const trust = () => {
    onClose()
    void attempt(async () => {
      await callsTrunksCertificate({ id: trunk.id }, { fingerprint: shown })
      announce(t("numbers.certificate.done"))
      onChanged()
    })
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={touch}
        title={changed ? t("numbers.certificate.changed") : t("numbers.certificate.known")}
        description={t(changed ? "numbers.certificate.changedAbout" : "numbers.certificate.knownAbout", {
          server: trunk.host,
        })}
        footer={
          <>
            <Button variant={changed ? "neutral" : "secondary"} onClick={onClose}>
              {t("numbers.certificate.leave")}
            </Button>
            <Button variant={changed ? "danger-ghost" : "neutral"} onClick={trust}>
              {t("callsp.trunk.certificate.accept")}
            </Button>
          </>
        }
      >
        <div className="grid min-w-0 gap-4 pt-2 leading-normal">
          {changed && <Wrong>{t("numbers.certificate.changedWarning")}</Wrong>}
          <p>{t("numbers.certificate.compare")}</p>
          <Fingerprint value={shown} />
          <Quiet>{t("numbers.certificate.then")}</Quiet>
        </div>
      </DialogContent>
    </Dialog>
  )
}
