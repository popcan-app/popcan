import {
  Button,
  CardView,
  Dialog,
  DialogClose,
  DialogContent,
  EntryTypePicker,
  Field,
  Input,
  KeyValueList,
  KeyValueRow,
  Panel,
  PersonaView,
  RadioGroup,
  RadioGroupItem,
  RiskAcceptDialog,
  Switch,
  Tag,
  type CardField,
  type EntryTypeOption,
  type Persona,
  type VaultKind,
} from "@popcan/ui"
import { useState, type ReactNode } from "react"
import { stashCreate, type StashCard, type StashEntry, type StashInput, type StashSecret } from "../api/api.gen"
import { locale, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { formText } from "../lib/form"
import {
  addItem,
  formatBirthday,
  fromPersona,
  maskedNumber,
  NEW_KINDS,
  nextItemId,
  RISKY_KINDS,
  storedKind,
  toPersona,
  withPreferred,
  type EntryChange,
  type NewKind,
} from "./vault-model"

export function Group({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="grid min-w-0 gap-1.5">
      <div className="flex min-w-0 items-center gap-2">
        <h3 className="min-w-0 flex-1 truncate text-label font-semibold text-muted-foreground">{title}</h3>
        {action}
      </div>
      {children}
    </section>
  )
}

function copy(text: string) {
  void navigator.clipboard.writeText(text)
}

export function PersonaGroups({
  entry,
  secret,
  editing,
  draft,
  onDraft,
  onReveal,
  onSave,
}: {
  entry: StashEntry
  secret: StashSecret | undefined
  editing: boolean
  draft: Persona | null
  onDraft: (p: Persona) => void
  onReveal: () => void
  onSave: (change: EntryChange) => void
}) {
  const [copied, setCopied] = useState<string | null>(null)
  const source = secret?.persona ?? entry.persona
  const shown = draft ?? toPersona(source, secret?.fields ?? entry.meta.fields)
  const pickups = source?.pickups ?? []
  return (
    <>
      <Group
        title={t("stash.persona.group.recipient")}
        action={
          secret || editing ? undefined : (
            <Button size="sm" variant="ghost" onClick={onReveal}>
              {t("stash.reveal.label")}
            </Button>
          )
        }
      >
        <PersonaView
          {...kitProps.personaView}
          persona={shown}
          editing={editing}
          onChange={onDraft}
          onAdd={(list) => onDraft(addItem(shown, list, nextItemId(shown)))}
          onCopy={(text, key) => {
            copy(text)
            setCopied(key)
          }}
          copiedKey={copied}
          formatBirthday={(iso) => formatBirthday(iso, locale)}
        />
      </Group>
      {pickups.length > 0 && source ? (
        <Group title={t("stash.pickup.title")}>
          <Panel padding="none" className="overflow-hidden">
            <RadioGroup
              variant="row"
              value={source.preferred ?? ""}
              onValueChange={(id) => onSave(() => ({ persona: withPreferred(fromPersona(shown, source), id) }))}
              aria-label={t("stash.pickup.label")}
              disabled={!secret && pickups.some((p) => p.sensitive)}
            >
              {pickups.map((p) => (
                <RadioGroupItem
                  key={p.id}
                  value={p.id}
                  label={p.value || p.label || p.id}
                  description={p.value ? p.label : undefined}
                  end={
                    source.preferred === p.id ? (
                      <Tag tone="primary" size="sm">
                        {t("stash.pickup.preferred")}
                      </Tag>
                    ) : undefined
                  }
                />
              ))}
            </RadioGroup>
          </Panel>
        </Group>
      ) : null}
    </>
  )
}

function cardRule(rule: Partial<StashCard>): EntryChange {
  return ({ meta }) => ({ meta: meta.card ? { ...meta, card: { ...meta.card, ...rule } } : meta })
}

export function CardGroups({
  entry,
  secret,
  now,
  onReveal,
  onHide,
  onSave,
}: {
  entry: StashEntry
  secret: StashSecret | undefined
  now: number
  onReveal: () => void
  onHide: () => void
  onSave: (change: EntryChange) => void
}) {
  const [copied, setCopied] = useState<CardField | null>(null)
  const card = entry.meta.card
  if (!card) return null
  return (
    <>
      <Group title={t("stash.card.title")}>
        <CardView
          {...kitProps.cardView}
          name={entry.name}
          brand={card.brand}
          number={secret?.value || maskedNumber(card.last)}
          holder={card.holder || undefined}
          expiry={card.expires || undefined}
          cvc={secret?.cvc || undefined}
          now={now}
          revealed={secret !== undefined}
          onRevealedChange={(r) => (r ? onReveal() : onHide())}
          copiedField={copied}
          onCopy={
            secret
              ? (text, field) => {
                  copy(text)
                  setCopied(field)
                }
              : undefined
          }
        />
      </Group>
      <Group title={t("stash.card.pay.title")}>
        <KeyValueList>
          <KeyValueRow
            label={t("stash.card.pay.askFirst")}
            value={
              <Switch
                aria-label={t("stash.card.pay.askFirst")}
                checked={card.askFirst}
                onCheckedChange={(v) => onSave(cardRule({ askFirst: v }))}
              />
            }
          />
          <KeyValueRow label={t("stash.card.pay.limit")} value={card.limit || "—"} />
          <KeyValueRow
            label={t("stash.card.pay.boundOnly")}
            value={
              <Switch
                aria-label={t("stash.card.pay.boundOnly")}
                checked={card.boundOnly}
                onCheckedChange={(v) => onSave(cardRule({ boundOnly: v }))}
              />
            }
          />
        </KeyValueList>
      </Group>
    </>
  )
}

type Step = "closed" | "type" | "risk" | "form"

function entryTypes(): EntryTypeOption[] {
  const risk = (
    <Tag tone="warn" size="sm">
      {t("stash.new.atYourRisk")}
    </Tag>
  )
  return NEW_KINDS.map((kind) => ({
    kind,
    label: t(`stash.new.type.${kind}.label`),
    description: t(`stash.new.type.${kind}.description`),
    end: RISKY_KINDS.has(kind) ? risk : undefined,
  }))
}

function risks(kind: "persona" | "card") {
  return {
    title: t(`stash.risk.${kind}.title`),
    risks: [t(`stash.risk.${kind}.item1`), t(`stash.risk.${kind}.item2`), t("stash.panel.risk.sealed")],
    acknowledgement: kind === "card" ? t("stash.panel.risk.cardAck") : t("stash.risk.persona.acknowledgement"),
    accept: t(`stash.risk.${kind}.accept`),
  }
}

function inputFor(kind: NewKind, f: FormData): StashInput {
  const name = formText(f, "name")
  const value = formText(f, "value")
  if (kind === "persona") return { kind: "persona", name, persona: { ...emptyPersona, name: formText(f, "recipient") } }
  if (kind === "card")
    return {
      kind: "card",
      name,
      value,
      cvc: formText(f, "cvc"),
      meta: {
        card: {
          brand: "",
          last: "",
          holder: formText(f, "holder"),
          expires: formText(f, "expires"),
          askFirst: true,
          boundOnly: true,
        },
        readers: { skills: "bound", agents: "ask", mcp: "never" },
      },
    }
  return { kind: storedKind(kind), name, username: formText(f, "username"), value }
}

const emptyPersona = { name: "", emails: [], phones: [], addresses: [], extra: [], pickups: [] }

export function NewEntry({
  open,
  onOpenChange,
  onSaved,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  onSaved: (id: string) => void
}) {
  const [step, setStep] = useState<Step>(open ? "type" : "closed")
  const [kind, setKind] = useState<NewKind>("password")
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  if (open && step === "closed") setStep("type")
  const close = () => {
    setStep("closed")
    setError(undefined)
    onOpenChange(false)
  }
  const risky = kind === "persona" || kind === "card" ? risks(kind) : null
  return (
    <>
      <Dialog open={open && step === "type"} onOpenChange={(o) => !o && close()}>
        <DialogContent
          {...kitProps.dialogContent}
          size="lg"
          title={t("stash.new.title")}
          description={t("stash.new.description")}
          footer={
            <>
              <DialogClose asChild>
                <Button>{t("common.action.cancel")}</Button>
              </DialogClose>
              <Button variant="primary" onClick={() => setStep(risky ? "risk" : "form")}>
                {t("stash.new.continue")}
              </Button>
            </>
          }
        >
          <EntryTypePicker
            label={t("stash.new.typeLabel")}
            options={entryTypes()}
            value={kind}
            onValueChange={(k: VaultKind) =>
              setKind((NEW_KINDS as readonly VaultKind[]).includes(k) ? (k as NewKind) : "password")
            }
          />
        </DialogContent>
      </Dialog>
      {risky ? (
        <RiskAcceptDialog
          {...kitProps.riskAcceptDialog}
          open={open && step === "risk"}
          onOpenChange={(o) => !o && close()}
          title={risky.title}
          risksTitle={t("stash.risk.dialog.risksTitle")}
          risks={risky.risks}
          acknowledgement={risky.acknowledgement}
          acceptLabel={risky.accept}
          cancelLabel={t("common.action.cancel")}
          disabledReason={t("stash.risk.dialog.disabledReason")}
          onAccept={() => setStep("form")}
        />
      ) : null}
      <Dialog open={open && step === "form"} onOpenChange={(o) => !o && close()}>
        <DialogContent {...kitProps.dialogContent} title={t(`stash.new.type.${kind}.label`)}>
          <form
            className="grid gap-3"
            onSubmit={(e) => {
              e.preventDefault()
              setBusy(true)
              setError(undefined)
              stashCreate(inputFor(kind, new FormData(e.currentTarget)))
                .then((r) => {
                  close()
                  onSaved(r.id)
                })
                .catch((err: unknown) => setError(err instanceof Error ? err.message : t("app.error")))
                .finally(() => setBusy(false))
            }}
          >
            <Field label={t("stash.new.name")}>
              <Input name="name" required maxLength={200} dir="auto" />
            </Field>
            {kind === "persona" ? (
              <Field label={t("stash.persona.name")} error={error}>
                <Input name="recipient" maxLength={200} dir="auto" autoComplete="off" />
              </Field>
            ) : kind === "card" ? (
              <>
                <Field label={t("stash.card.number")}>
                  <Input name="value" required inputMode="numeric" autoComplete="off" maxLength={23} />
                </Field>
                <div className="grid grid-cols-2 gap-3">
                  <Field label={t("stash.card.expires")}>
                    <Input name="expires" placeholder="MM/YY" maxLength={7} autoComplete="off" />
                  </Field>
                  <Field label={t("stash.card.cvc")}>
                    <Input name="cvc" type="password" inputMode="numeric" maxLength={4} autoComplete="off" />
                  </Field>
                </div>
                <Field label={t("stash.card.holder")} error={error}>
                  <Input name="holder" maxLength={120} autoComplete="off" />
                </Field>
              </>
            ) : (
              <>
                {kind === "password" ? (
                  <Field label={t("stash.value.username")}>
                    <Input name="username" maxLength={300} autoComplete="off" />
                  </Field>
                ) : null}
                <Field label={t("stash.new.value")} description={t("stash.new.valueHint")} error={error}>
                  <Input
                    name="value"
                    type={kind === "note" ? "text" : "password"}
                    autoComplete="new-password"
                    maxLength={16384}
                  />
                </Field>
              </>
            )}
            <Button type="submit" variant="primary" disabled={busy}>
              {t("stash.new.create")}
            </Button>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
