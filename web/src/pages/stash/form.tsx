import { AppIcon, Button, Checkbox, Chip, ChipGroup, Field, IconButton, Input, Textarea } from "@popcan/ui"
import { CircleAlert, Plus, WandSparkles, X } from "lucide-react"
import { useId, useRef, useState } from "react"
import { stashCreate, stashGet, stashReveal, stashUpdate, type StashEntry } from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { attempt, ErrorLine } from "../../lib/act"
import { useNow } from "../../lib/use-now"
import { iconUrl } from "../apps-model"
import { AccessChoice } from "./access"
import type { PhoneApps } from "./apps"
import { bodyOf, draftOf, emptyDraft, formProblems, losesPlace, moved, type Draft, type Problems } from "./form-model"
import { AddButton, addRow, Secret } from "./fields"
import { PersonaFields } from "./persona-fields"
import { useRun } from "./run"
import { atText, isStale, KIND_NAMES, KINDS, strongPassword, whoText, type Kind } from "./stash-model"

const ABOUT: Record<Kind, MessageKey> = {
  login: "stash.form.about.login",
  card: "stash.form.about.card",
  persona: "stash.form.about.persona",
  key: "stash.form.about.key",
  note: "stash.form.about.note",
}

const chip =
  "min-h-8 rounded-lg bg-transparent inset-ring inset-ring-border aria-pressed:bg-selected aria-pressed:text-foreground aria-pressed:inset-ring-foreground/60 max-md:min-h-11"

function Sites({ value, onChange }: { value: readonly string[]; onChange: (next: string[]) => void }) {
  const box = useRef<HTMLDivElement>(null)
  const rows = value.length > 0 ? [...value] : [""]
  const base = useId()
  return (
    <div ref={box} className="grid min-w-0 gap-1.5" role="group" aria-labelledby={base}>
      <span id={base} className="text-xs text-muted-foreground">
        {t("stash.form.sites")}
      </span>
      {rows.map((site, index) => (
        // oxlint-disable-next-line react/no-array-index-key -- a row is its place in the list
        <div key={index} className="flex min-w-0 items-center gap-1">
          <Input
            aria-label={t("stash.form.site", { number: index + 1 })}
            placeholder="shop.example"
            inputMode="url"
            autoCapitalize="none"
            spellCheck={false}
            maxLength={200}
            value={site}
            onChange={(event) => onChange(rows.with(index, event.target.value))}
          />
          {rows.length > 1 && (
            <IconButton
              label={t("stash.form.removeSite", { number: index + 1 })}
              onClick={() => onChange(rows.toSpliced(index, 1))}
            >
              <X aria-hidden />
            </IconButton>
          )}
        </div>
      ))}
      <Button
        variant="ghost"
        className="-ms-2.75 justify-self-start"
        onClick={() => {
          onChange([...rows, ""])
          setTimeout(() => [...(box.current?.querySelectorAll("input") ?? [])].at(-1)?.focus())
        }}
      >
        <Plus aria-hidden />
        {t("stash.form.addSite")}
      </Button>
    </div>
  )
}

function Apps({
  value,
  apps,
  onChange,
}: {
  value: readonly string[]
  apps: PhoneApps
  onChange: (next: string[]) => void
}) {
  const [before] = useState(value)
  const known = apps.rows.filter((row) => !row.system).map((row) => row.app)
  const choices = [...before.filter((app) => !known.includes(app)), ...known]
  if (choices.length === 0) return null
  return (
    <div role="group" aria-label={t("stash.form.apps")} className="grid min-w-0 gap-1.5">
      <span aria-hidden className="text-xs text-muted-foreground">
        {t("stash.form.apps")}
      </span>
      <div className="flex min-w-0 flex-wrap gap-1.5">
        {choices.map((app) => {
          const on = value.includes(app)
          return (
            <Chip
              key={app}
              pressed={on}
              className={chip}
              onClick={() => onChange(on ? value.filter((x) => x !== app) : [...value, app])}
            >
              <AppIcon
                name={apps.nameOf(app)}
                src={iconUrl(app.split("@")[0] ?? app)}
                paint={apps.paintOf(app)}
                size="sm"
                aria-hidden
              />
              <span className="truncate">{apps.nameOf(app)}</span>
            </Chip>
          )
        })}
      </div>
    </div>
  )
}

interface Part {
  draft: Draft
  entry: StashEntry | undefined
  problems: Problems
  set: (change: Partial<Draft>) => void
}

function CardFields({ draft, entry, problems, set }: Part) {
  const saved = entry?.hasValue ?? false
  return (
    <div className="grid min-w-0 grid-cols-2 gap-4">
      <Field label={t("stash.card.number")} className="col-span-2" error={problems.value}>
        <Secret
          label={t("stash.card.number")}
          saved={saved}
          numeric
          maxLength={23}
          value={draft.value}
          onChange={(value) => set({ value })}
        />
      </Field>
      <Field label={t("stash.card.until")}>
        <Input
          autoComplete="off"
          placeholder="MM/YY"
          maxLength={7}
          value={draft.expires}
          onChange={(e) => set({ expires: e.target.value })}
        />
      </Field>
      <Field label={t("stash.card.cvc")}>
        <Secret
          label={t("stash.card.cvc")}
          saved={saved}
          numeric
          maxLength={4}
          value={draft.cvc}
          onChange={(cvc) => set({ cvc })}
        />
      </Field>
      <Field label={t("stash.card.holder")} className="col-span-2">
        <Input
          autoComplete="off"
          maxLength={120}
          value={draft.holder}
          onChange={(e) => set({ holder: e.target.value })}
        />
      </Field>
      <Field label={t("stash.card.billing")} className="col-span-2">
        <Input
          autoComplete="off"
          maxLength={300}
          value={draft.billing}
          onChange={(e) => set({ billing: e.target.value })}
        />
      </Field>
      {saved && <p className="col-span-2 text-xs text-muted-foreground">{t("stash.form.keepHidden")}</p>}
    </div>
  )
}

function NoteField({ draft, entry, problems, set, onShown }: Part & { onShown: (text: string) => void }) {
  const closed = Boolean(entry?.hasValue) && draft.value === ""
  return (
    <div className="grid min-w-0 gap-1">
      <Field
        label={t("stash.field.text")}
        description={closed ? t("stash.form.textHidden") : undefined}
        error={problems.value}
      >
        <Textarea
          className="min-h-32"
          maxLength={16_384}
          value={draft.value}
          onChange={(e) => set({ value: e.target.value })}
        />
      </Field>
      {closed && entry && (
        <Button
          variant="ghost"
          className="-ms-2.75 justify-self-start"
          onClick={() =>
            void attempt(async () => {
              const { value } = await stashReveal({ id: entry.id })
              onShown(value)
              set({ value })
            })
          }
        >
          {t("stash.form.showText")}
        </Button>
      )}
    </div>
  )
}

function Extras({
  open,
  labels,
  onOpen,
}: {
  open: ReadonlySet<string>
  labels: Readonly<Record<string, string>>
  onOpen: (id: string) => void
}) {
  const rest = Object.entries(labels).filter(([id]) => !open.has(id))
  if (rest.length === 0) return null
  return (
    <div className={addRow}>
      {rest.map(([id, label]) => (
        <AddButton key={id} onClick={() => onOpen(id)}>
          {label}
        </AddButton>
      ))}
    </div>
  )
}

function startOpen(entry: StashEntry | undefined): Set<string> {
  const open = new Set<string>()
  if (entry?.code) open.add("code")
  if (entry?.email) open.add("email")
  if (entry?.note) open.add("note")
  if (entry && (entry.unplaced || entry.sites.length + entry.apps.length > 0)) open.add("places")
  return open
}

export function ItemForm({
  entry: start,
  apps,
  onSaved,
  onCancel,
}: {
  entry: StashEntry | undefined
  apps: PhoneApps
  onSaved: (entry: StashEntry) => void
  onCancel: () => void
}) {
  const [entry, setEntry] = useState(start)
  const [draft, setDraft] = useState<Draft>(() => (start ? draftOf(start) : emptyDraft("login")))
  const [stale, setStale] = useState(false)
  const [shownText, setShownText] = useState("")
  const [tick, setTick] = useState(false)
  const [tried, setTried] = useState(false)
  const [open, setOpen] = useState<ReadonlySet<string>>(() => startOpen(start))
  const { busy, error, run } = useRun()
  const now = useNow(60_000)
  const form = useRef<HTMLFormElement>(null)
  const { kind } = draft
  const set = (change: Partial<Draft>) => setDraft((d) => ({ ...d, ...change }))
  const login = kind === "login"
  const risky = !entry && (kind === "card" || kind === "persona")
  const wrong = formProblems(draft, entry)
  const problems: Problems = tried ? wrong : {}
  const places = login || kind === "key" || open.has("places")
  const last = entry?.history[0]
  const part = { draft, entry, problems, set }

  const save = () => {
    setTried(true)
    if (wrong.name || wrong.value || (risky && !tick)) {
      setTimeout(() => form.current?.querySelector<HTMLElement>("[aria-invalid=true]")?.focus())
      return
    }
    const own = shownText && draft.value === shownText ? { ...draft, value: "" } : draft
    run(async () => {
      if (!entry) return onSaved(await stashCreate(bodyOf(draft)))
      try {
        onSaved(await stashUpdate({ id: entry.id }, { ...bodyOf(own, entry), version: entry.version }))
      } catch (e) {
        if (!isStale(e)) throw e
        const next = await stashGet({ id: entry.id })
        setDraft(moved(own, draftOf(entry), draftOf(next)))
        setShownText("")
        setEntry(next)
        setStale(true)
        form.current?.scrollIntoView({ block: "start" })
      }
      return undefined
    })
  }

  const notes = open.has("note") && (
    <Field label={t(kind === "note" ? "stash.field.comment" : "stash.field.notes")}>
      <Textarea maxLength={2000} value={draft.note} onChange={(e) => set({ note: e.target.value })} />
    </Field>
  )

  return (
    <form
      ref={form}
      noValidate
      aria-label={entry ? t("stash.form.edit", { name: entry.name }) : t("stash.form.add")}
      className="flex min-h-full flex-col"
      onSubmit={(event) => {
        event.preventDefault()
        if (!busy) save()
      }}
    >
      <div className="mx-auto grid w-full max-w-142 min-w-0 flex-1 content-start gap-8 px-6 pt-9 pb-10 max-md:px-4 max-md:pt-5">
        <header className="grid min-w-0 gap-1">
          <h2 className="text-2xl font-medium tracking-tight [overflow-wrap:anywhere]">
            {entry ? t("stash.form.edit", { name: entry.name }) : t("stash.form.add")}
          </h2>
          {!entry && (
            <>
              <p className="text-sm text-muted-foreground">{t(ABOUT[kind])}</p>
              <ChipGroup
                label={t("stash.form.what")}
                className="mt-3 max-md:[&>button]:min-h-11 max-md:[&>button]:px-3.5 [&>button]:min-h-8 [&>button]:rounded-lg [&>button]:bg-transparent [&>button]:px-3 [&>button]:text-sm [&>button]:inset-ring [&>button]:inset-ring-border [&>button[aria-pressed=true]]:bg-selected [&>button[aria-pressed=true]]:text-foreground [&>button[aria-pressed=true]]:inset-ring-foreground/60"
                items={KINDS.map((value) => ({ value, label: t(KIND_NAMES[value]) }))}
                value={kind}
                onValueChange={(next) => {
                  setTick(false)
                  setTried(false)
                  setDraft({ ...emptyDraft(KINDS.find((k) => k === next) ?? "login"), name: draft.name })
                }}
              />
            </>
          )}
        </header>

        {stale && (
          <div role="alert" className="flex gap-3 border-s-2 border-warn ps-3.5 text-sm leading-normal">
            <div className="grid gap-1">
              <p className="font-medium">{t("stash.stale.title")}</p>
              <p className="text-muted-foreground">
                {last && `${t("stash.stale.who", { who: whoText(last.actor), when: atText(last.at, now) })} `}
                {t("stash.stale.text")}
              </p>
            </div>
          </div>
        )}

        <div className="grid min-w-0 gap-4">
          <Field label={t(login ? "stash.form.name" : "stash.form.nameInStash")} error={problems.name}>
            <Input dir="auto" maxLength={200} value={draft.name} onChange={(e) => set({ name: e.target.value })} />
          </Field>
          {login && (
            <>
              <Field label={t("stash.field.login")}>
                <Input
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  placeholder={t("stash.form.loginHint")}
                  maxLength={300}
                  value={draft.username}
                  onChange={(e) => set({ username: e.target.value })}
                />
              </Field>
              <Field
                label={t("stash.field.password")}
                description={entry?.password ? t("stash.form.keepPassword") : undefined}
              >
                <Secret
                  label={t("stash.field.password")}
                  saved={entry?.password}
                  value={draft.value}
                  onChange={(value) => set({ value })}
                  end={
                    <IconButton
                      size="sm"
                      label={t("stash.form.makePassword")}
                      onClick={() => set({ value: strongPassword() })}
                    >
                      <WandSparkles aria-hidden />
                    </IconButton>
                  }
                />
              </Field>
              {open.has("code") && (
                <Field
                  label={t("stash.form.seed")}
                  description={t(entry?.code ? "stash.form.keepSeed" : "stash.form.seedHint")}
                >
                  <Input
                    autoComplete="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    maxLength={16_384}
                    value={draft.seed}
                    onChange={(e) => set({ seed: e.target.value })}
                  />
                </Field>
              )}
              {open.has("email") && (
                <Field label={t("stash.form.email")}>
                  <Input
                    type="email"
                    autoComplete="off"
                    maxLength={300}
                    value={draft.email}
                    onChange={(e) => set({ email: e.target.value })}
                  />
                </Field>
              )}
            </>
          )}
          {kind === "card" && <CardFields {...part} />}
          {kind === "note" && <NoteField {...part} onShown={setShownText} />}
          {kind === "persona" && (
            <PersonaFields saved={entry?.persona} value={draft.persona} onChange={(persona) => set({ persona })} />
          )}
          {kind === "key" && (
            <Field
              label={t("stash.field.key")}
              error={problems.value}
              description={t(entry?.hasValue ? "stash.form.keepKey" : "stash.form.keyHint")}
            >
              <Secret
                label={t("stash.field.key")}
                saved={entry?.hasValue}
                value={draft.value}
                onChange={(value) => set({ value })}
              />
            </Field>
          )}
          {notes}
          <Extras
            open={open}
            onOpen={(id) => setOpen(new Set(open).add(id))}
            labels={
              login
                ? {
                    code: t("stash.field.codes"),
                    email: t("stash.form.email"),
                    note: t("stash.field.notes"),
                  }
                : {
                    ...(places ? {} : { places: t("stash.field.places") }),
                    note: t(kind === "note" ? "stash.field.comment" : "stash.field.notes"),
                  }
            }
          />
          {entry && entry.keys.length > 0 && (
            <p className="text-xs text-muted-foreground">{t("stash.form.passkeys")}</p>
          )}
        </div>

        {places && (
          <section className="grid min-w-0 gap-4">
            <h3 className="text-title font-medium">{t("stash.form.where")}</h3>
            <Sites value={draft.sites} onChange={(sites) => set({ sites })} />
            <Apps value={draft.apps} apps={apps} onChange={(chosen) => set({ apps: chosen })} />
            <p role="status" className="text-sm text-warn empty:hidden">
              {losesPlace(draft, entry) ? t("stash.unplaced.formText") : null}
            </p>
          </section>
        )}

        <section className="grid min-w-0 gap-1">
          <h3 className="text-title font-medium">{t("stash.access.title")}</h3>
          <div className="border-t border-border">
            <AccessChoice
              kind={kind}
              passkey={(entry?.keys.length ?? 0) > 0}
              value={draft.access}
              onChange={(access) => set({ access })}
            />
          </div>
        </section>

        {risky && (
          <div className="grid gap-3 text-sm leading-normal">
            <p className="text-muted-foreground">{t(kind === "card" ? "stash.risk.card" : "stash.risk.persona")}</p>
            <div className="grid gap-1">
              <Field layout="choice" label={t(kind === "card" ? "stash.risk.acceptCard" : "stash.risk.acceptPersona")}>
                <Checkbox
                  checked={tick}
                  aria-invalid={tried && !tick ? true : undefined}
                  onCheckedChange={(on) => setTick(on === true)}
                />
              </Field>
              {tried && !tick && (
                <p role="alert" className="flex items-center gap-1 text-xs text-danger">
                  <CircleAlert aria-hidden className="size-3.5" />
                  {t("stash.risk.tick")}
                </p>
              )}
            </div>
          </div>
        )}
      </div>
      <div className="sticky bottom-0 z-10 border-t border-border bg-surface">
        <div className="mx-auto flex w-full max-w-142 min-w-0 items-center justify-end gap-2 px-6 py-3 max-md:px-4">
          <div className="min-w-0 flex-1">
            <ErrorLine text={error} />
          </div>
          <Button variant="ghost" size="lg" onClick={onCancel}>
            {t("common.action.cancel")}
          </Button>
          <Button variant="neutral" size="lg" type="submit" loading={busy}>
            {t("common.action.save")}
          </Button>
        </div>
      </div>
    </form>
  )
}
