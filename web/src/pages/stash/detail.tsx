import {
  AppIcon,
  Button,
  Callout,
  cn,
  CopyButton,
  MoreMenu,
  OtpCode,
  SegmentedControl,
  SegmentedControlItem,
  Tag,
} from "@popcan/ui"
import { Collapse } from "@popcan/ui/motion"
import { ChevronDown, Pencil } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import {
  stashOtp,
  stashReveal,
  type StashChange,
  type StashEntry,
  type StashOTP,
  type StashPart,
  type StashPasskey,
  type StashSecret,
} from "../../api/api.gen"
import { locale, t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { iconUrl } from "../apps-model"
import { limitsPath } from "../settings/send-limits-model"
import { AccessChoice } from "./access"
import type { PhoneApps } from "./apps"
import { Line, Mark, PlainLine, SecretLine, Section, useCopied, type Hidden } from "./parts"
import {
  atText,
  changeText,
  KIND_NAMES,
  listed,
  passkeyText,
  personaLines,
  useText,
  whoText,
  type Access,
} from "./stash-model"

/** What the owner asked to see of an entry. Nothing secret is fetched before, and nothing is kept once every line is hidden again. */
function useSecret(entry: StashEntry) {
  const [state, setState] = useState<{ version: number; open: readonly string[]; secret?: StashSecret }>({
    version: entry.version,
    open: [],
  })
  if (state.version !== entry.version) setState({ version: entry.version, open: [] })
  const read = async () => state.secret ?? (await stashReveal({ id: entry.id }))
  const show = (id: string) =>
    void attempt(async () => {
      const secret = await read()
      setState((s) => (s.version === entry.version ? { ...s, secret, open: [...s.open, id] } : s))
    })
  const hide = (id: string) =>
    setState((s) => {
      const open = s.open.filter((x) => x !== id)
      return { version: s.version, open, secret: open.length > 0 ? s.secret : undefined }
    })
  return {
    secret: state.secret,
    line: (id: string, pick: (secret: StashSecret) => string): Hidden => ({
      value: state.secret && state.open.includes(id) ? pick(state.secret) : undefined,
      onShow: () => show(id),
      onHide: () => hide(id),
      read: async () => pick(await read()),
    }),
  }
}

type Secrets = ReturnType<typeof useSecret>

function RunningCode({ otp, onAgain }: { otp: StashOTP; onAgain: () => void }) {
  const now = useNow(1000)
  const { copied, copy } = useCopied()
  if (now >= (otp.issuedAt + otp.period) * 1000) return <ShowCode onClick={onAgain} />
  return (
    <OtpCode
      {...kitProps.otpCode}
      code={otp.code}
      now={now}
      issuedAt={otp.issuedAt * 1000}
      period={otp.period}
      copied={copied !== ""}
      onCopy={(value) => copy("c", value)}
    />
  )
}

function ShowCode({ onClick }: { onClick: () => void }) {
  return (
    <Button variant="ghost" className="-ms-2.75" onClick={onClick}>
      {t("stash.code.show")}
    </Button>
  )
}

function CodeLine({ id }: { id: string }) {
  const [otp, setOtp] = useState<StashOTP>()
  const show = () => void attempt(async () => setOtp(await stashOtp({ id })))
  return (
    <Line label={t("stash.field.code")}>
      {otp ? <RunningCode key={otp.issuedAt} otp={otp} onAgain={show} /> : <ShowCode onClick={show} />}
    </Line>
  )
}

function PasskeyRow({ passkey, onRemove }: { passkey: StashPasskey; onRemove: () => void }) {
  const now = useNow(60_000)
  const text = passkeyText(passkey, now)
  const site = passkey.site
  return (
    <Line label={t(passkey.mark ? "stash.field.olderPasskey" : "stash.field.passkey")}>
      <div className="flex min-w-0 items-center gap-2">
        <div className="grid min-w-0 flex-1 gap-0.5 py-1 [overflow-wrap:anywhere]">
          <span>{text}</span>
          <span className="text-xs text-muted-foreground">
            {passkey.mark === "older"
              ? t("stash.passkey.forOlder", { site })
              : passkey.mark === "replaced"
                ? t("stash.passkey.forReplaced", { site })
                : passkey.username
                  ? t("stash.passkey.forUser", { site, user: passkey.username })
                  : t("stash.passkey.for", { site })}
          </span>
        </div>
        <Button
          variant="quiet"
          className="px-0 not-disabled:not-aria-disabled:hover:bg-transparent not-disabled:not-aria-disabled:hover:text-danger max-md:min-h-11 max-md:min-w-11"
          aria-label={t("stash.passkey.removeName", { passkey: text })}
          onClick={onRemove}
        >
          {t("common.action.remove")}
        </Button>
      </div>
    </Line>
  )
}

function CardFace({ entry }: { entry: StashEntry }) {
  const card = entry.meta.card
  if (!card) return null
  return (
    <div
      aria-hidden
      className="squircle flex aspect-[1.586] w-full max-w-80 min-w-0 flex-col justify-between rounded-3xl bg-app-indigo p-5 text-app-ink"
    >
      <span className="truncate text-md font-medium">{entry.name}</span>
      <span dir="ltr" className="font-mono text-md tracking-wider">
        {`•••• •••• •••• ${card.last}`}
      </span>
      <span className="flex min-w-0 justify-between gap-3 text-sm">
        <span className="truncate">{card.holder}</span>
        <span className="tabular-nums">{card.expires}</span>
      </span>
    </div>
  )
}

function SignIn({
  entry,
  secrets,
  onRemovePasskey,
}: {
  entry: StashEntry
  secrets: Secrets
  onRemovePasskey: (passkey: StashPasskey) => void
}) {
  return (
    <Section title={t("stash.section.signIn")}>
      {entry.username && <PlainLine label={t("stash.field.login")} value={entry.username} />}
      {entry.password ? (
        <SecretLine label={t("stash.field.password")} hidden={secrets.line("value", (s) => s.value)} />
      ) : (
        <Line label={t("stash.field.password")}>
          <span className="text-muted-foreground">
            {t(
              entry.keys.length > 0
                ? "stash.password.passkey"
                : entry.code
                  ? "stash.password.none"
                  : "stash.password.unfinished",
            )}
          </span>
        </Line>
      )}
      {entry.code && <CodeLine key={entry.version} id={entry.id} />}
      {entry.keys.map((passkey) => (
        <PasskeyRow key={passkey.id} passkey={passkey} onRemove={() => onRemovePasskey(passkey)} />
      ))}
    </Section>
  )
}

function Details({ entry, secrets }: { entry: StashEntry; secrets: Secrets }) {
  if (entry.kind === "card") {
    const card = entry.meta.card
    return (
      <Section title={t("stash.section.details")}>
        <SecretLine label={t("stash.card.number")} hidden={secrets.line("value", (s) => s.value)} />
        {card?.expires && <PlainLine label={t("stash.card.until")} value={card.expires} />}
        <SecretLine label={t("stash.card.cvc")} hidden={secrets.line("cvc", (s) => s.cvc ?? "")} />
        {card?.holder && <PlainLine label={t("stash.card.holder")} value={card.holder} />}
        {card?.billing && <PlainLine label={t("stash.card.billing")} value={card.billing} />}
      </Section>
    )
  }
  if (entry.kind === "persona" && entry.persona)
    return (
      <Section title={t("stash.section.details")}>
        {personaLines(entry.persona, locale).map((line) => {
          const end = line.preferred && <Tag>{t("stash.persona.preferred")}</Tag>
          return line.hidden ? (
            <SecretLine
              key={line.id}
              label={line.label}
              end={end}
              hidden={secrets.line(
                line.id,
                (s) => (s.persona && personaLines(s.persona, locale).find((x) => x.id === line.id)?.value) || "",
              )}
            />
          ) : (
            <PlainLine key={line.id} label={line.label} value={line.value} end={end} />
          )
        })}
      </Section>
    )
  const note = entry.kind === "note"
  return (
    <Section title={t(note ? "stash.kind.note" : "stash.section.details")}>
      {entry.username && <PlainLine label={t("stash.field.login")} value={entry.username} />}
      <SecretLine
        label={t(note ? "stash.field.text" : "stash.field.key")}
        long={note}
        hidden={secrets.line("value", (s) => s.value)}
      />
    </Section>
  )
}

function Belongs({ entry, apps }: { entry: StashEntry; apps: PhoneApps }) {
  if (entry.sites.length + entry.apps.length === 0 && !entry.email && !entry.note) return null
  return (
    <Section title={t(entry.kind === "login" ? "stash.section.belongs" : "stash.section.usedFor")}>
      {entry.sites.length > 0 && (
        <Line label={t("stash.field.sites", { count: entry.sites.length })}>
          <ul className="grid gap-1 py-1">
            {entry.sites.map((site) => (
              <li key={site} dir="auto" className="[overflow-wrap:anywhere] select-text">
                {site}
              </li>
            ))}
          </ul>
        </Line>
      )}
      {entry.apps.length > 0 && (
        <Line label={t("stash.field.apps", { count: entry.apps.length })}>
          <ul className="flex flex-wrap gap-x-5 gap-y-1.5 py-1">
            {entry.apps.map((app) => (
              <li key={app} className="flex min-w-0 items-center gap-2">
                <AppIcon
                  name={apps.nameOf(app)}
                  src={iconUrl(app.split("@")[0] ?? app)}
                  paint={apps.paintOf(app)}
                  size="sm"
                  aria-hidden
                />
                <span dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
                  {apps.nameOf(app)}
                </span>
              </li>
            ))}
          </ul>
        </Line>
      )}
      {entry.email && (
        <Line label={t("stash.field.email")}>
          <div className="grid gap-0.5 py-1">
            <span className="[overflow-wrap:anywhere] select-text">{entry.email}</span>
            {entry.alias && (
              <span className="text-xs text-muted-foreground">
                {t("stash.alias.from", {
                  service: entry.alias.service === "addy" ? "addy.io" : "SimpleLogin",
                })}
              </span>
            )}
          </div>
        </Line>
      )}
      {entry.note && (
        <Line label={t(entry.kind === "note" ? "stash.field.comment" : "stash.field.notes")}>
          <p dir="auto" className="py-1 leading-normal [overflow-wrap:anywhere] whitespace-pre-line select-text">
            {entry.note}
          </p>
        </Line>
      )}
    </Section>
  )
}

function Extra({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="grid min-w-0 gap-2 text-sm">
      <h4 className="text-xs text-muted-foreground">{title}</h4>
      {children}
    </div>
  )
}

function Scripts({ entry }: { entry: StashEntry }) {
  const { copied, copy } = useCopied()
  const line = entry.snippet || entry.slug
  return (
    <Extra title={t(entry.snippet ? "stash.script.line" : "stash.script.name")}>
      <div className="flex min-w-0 items-center gap-2">
        <code dir="ltr" className="min-w-0 flex-1 font-mono text-xs [overflow-wrap:anywhere]">
          {line}
        </code>
        <CopyButton
          {...kitProps.copyButton}
          copyLabel={t(entry.snippet ? "stash.script.copyLine" : "stash.script.copyName")}
          copied={copied !== ""}
          onClick={() => copy("x", line)}
        />
      </div>
      {!entry.snippet && <p className="text-xs text-muted-foreground">{t("stash.script.hint")}</p>}
    </Extra>
  )
}

const FIRST = 5

function History({ changes, apps }: { changes: readonly StashChange[]; apps: PhoneApps }) {
  const [only, setOnly] = useState("all")
  const [full, setFull] = useState(false)
  const now = useNow(60_000)
  const id = useId()
  const list =
    only === "all"
      ? changes
      : changes.filter((c) => c.change === "read" || c.change === "give" || c.change === "reveal")
  return (
    <div className="grid min-w-0 gap-2 text-sm">
      <div className="flex min-w-0 items-center justify-between gap-3">
        <h4 id={id} className="text-xs text-muted-foreground">
          {t("stash.history.title")}
        </h4>
        <SegmentedControl
          value={only}
          onValueChange={setOnly}
          aria-label={t("stash.history.shows")}
          className="max-md:[&_button]:min-h-11 max-md:[&_button]:px-4"
        >
          <SegmentedControlItem value="all">{t("common.filter.all")}</SegmentedControlItem>
          <SegmentedControlItem value="uses">{t("stash.history.uses")}</SegmentedControlItem>
        </SegmentedControl>
      </div>
      {list.length === 0 ? (
        <p className="text-muted-foreground">{t("stash.history.none")}</p>
      ) : (
        <ul aria-labelledby={id} className="grid gap-2">
          {(full ? list : list.slice(0, FIRST)).map((change) => (
            <li key={change.id} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4">
              <span className="[overflow-wrap:anywhere]">
                {changeText(change, apps.nameOf)}{" "}
                <span className="text-muted-foreground">{t("stash.history.by", { who: whoText(change.actor) })}</span>
              </span>
              <span className="text-muted-foreground tabular-nums first-letter:uppercase">
                {atText(change.at, now)}
              </span>
            </li>
          ))}
        </ul>
      )}
      {!full && list.length > FIRST && (
        <Button variant="ghost" className="-ms-2.75 justify-self-start" onClick={() => setFull(true)}>
          {t("stash.history.all", { count: list.length })}
        </Button>
      )}
    </div>
  )
}

function More({
  entry,
  apps,
  unresolved,
  onSlots,
}: {
  entry: StashEntry
  apps: PhoneApps
  unresolved: boolean
  onSlots: () => void
}) {
  const [open, setOpen] = useState(false)
  const id = useId()
  const users = [...entry.skills, ...entry.services.map((s) => t("stash.uses.service", { name: s.title || s.name }))]
  const refs = [entry.ref, entry.codeRef].filter((x): x is string => Boolean(x))
  return (
    <section className="min-w-0 border-t border-border">
      <h3>
        <button
          type="button"
          aria-expanded={open}
          aria-controls={id}
          onClick={() => setOpen(!open)}
          className="flex min-h-12 w-full min-w-0 items-center gap-3 rounded-md text-start"
        >
          <span className="text-title font-medium">{t("common.action.more")}</span>
          <span className="min-w-0 flex-1 truncate text-sm text-muted-foreground">{t("stash.more.holds")}</span>
          <ChevronDown
            aria-hidden
            className={cn(
              "size-4 shrink-0 text-muted-foreground transition-transform duration-150",
              open && "rotate-180",
            )}
          />
        </button>
      </h3>
      <div id={id}>
        <Collapse open={open}>
          <div className="grid gap-6 pt-2 pb-6">
            <History changes={entry.history} apps={apps} />
            <Extra title={t("stash.uses.title")}>
              <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
                <span className="min-w-0 [overflow-wrap:anywhere]">
                  {users.length > 0 ? listed(users) : t("stash.uses.none")}
                </span>
                <Button variant="ghost" onClick={onSlots}>
                  {t("stash.slots.title")}
                </Button>
              </div>
            </Extra>
            {refs.length > 0 && (
              <Extra title={t("stash.ref.title")}>
                {refs.map((ref) => (
                  <code key={ref} dir="ltr" className="font-mono text-xs [overflow-wrap:anywhere]">
                    {ref}
                  </code>
                ))}
                {unresolved && <p className="text-danger">{t("stash.ref.unresolved")}</p>}
              </Extra>
            )}
            <Scripts entry={entry} />
          </div>
        </Collapse>
      </div>
    </section>
  )
}

export function Detail({
  entry,
  apps,
  saving,
  onAccess,
  onEdit,
  onDuplicate,
  onDelete,
  onRemovePasskey,
  onTakeOut,
  onSlots,
}: {
  entry: StashEntry
  apps: PhoneApps
  /** The choice on its way to the server */
  saving: Access | undefined
  onAccess: (access: Access) => void
  onEdit: () => void
  onDuplicate: () => void
  onDelete: () => void
  onRemovePasskey: (passkey: StashPasskey) => void
  onTakeOut: (part: StashPart) => void
  onSlots: () => void
}) {
  const now = useNow(60_000)
  const secrets = useSecret(entry)
  const unresolved = secrets.secret?.resolved === false
  const strict = entry.parts?.find((p) => p.stricter && p.access === entry.access)
  return (
    <article className="mx-auto grid w-full max-w-172 min-w-0 content-start gap-8 px-6 pt-9 pb-14 max-md:gap-7 max-md:px-4 max-md:pt-5">
      <header className="flex min-w-0 items-center gap-3.5 max-md:flex-wrap">
        <Mark item={entry} large />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h2 dir="auto" className="text-2xl leading-tight font-medium tracking-tight [overflow-wrap:anywhere]">
            {entry.name}
          </h2>
          <p className="text-sm text-muted-foreground">
            {t("stash.detail.line", { kind: t(KIND_NAMES[entry.kind]), use: useText(entry.lastUse, now) })}
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-1">
          <Button variant="ghost" onClick={onEdit}>
            <Pencil aria-hidden />
            {t("common.action.edit")}
          </Button>
          <MoreMenu
            size="md"
            label={t("stash.more.of", { name: entry.name })}
            items={[
              { id: "copy", label: t("stash.duplicate.action"), onSelect: onDuplicate },
              {
                id: "delete",
                label: t("common.action.delete"),
                tone: "danger",
                separated: true,
                onSelect: onDelete,
              },
            ]}
          />
        </div>
      </header>

      {entry.unplaced && (
        <Callout tone="warn" title={t("stash.unplaced.text")}>
          <Button variant="neutral" className="mt-2" onClick={onEdit}>
            {t("stash.unplaced.choose")}
          </Button>
        </Callout>
      )}
      {unresolved && (
        <p role="alert" className="text-sm text-danger">
          {t("stash.ref.unresolved")}
        </p>
      )}
      {entry.kind === "card" && <CardFace entry={entry} />}
      {entry.kind === "login" ? (
        <SignIn entry={entry} secrets={secrets} onRemovePasskey={onRemovePasskey} />
      ) : (
        <Details entry={entry} secrets={secrets} />
      )}
      <Belongs entry={entry} apps={apps} />

      {entry.parts && entry.parts.length > 0 && (
        <Section title={t("stash.parts.joined")}>
          {entry.parts.map((part) => (
            <div key={part.id} className="flex min-h-13 min-w-0 items-center gap-3 py-1.5 text-sm">
              <div className="grid min-w-0 flex-1">
                <span dir="auto" className="truncate font-medium">
                  {part.name}
                </span>
                {part.joinedAt > 0 && (
                  <span className="truncate text-xs text-muted-foreground">
                    {t("stash.parts.when", { when: atText(part.joinedAt, now) })}
                  </span>
                )}
              </div>
              <Button
                variant="ghost"
                aria-label={t("stash.parts.takeOutName", { name: part.name })}
                onClick={() => onTakeOut(part)}
              >
                {t("stash.parts.takeOut")}
              </Button>
            </div>
          ))}
        </Section>
      )}

      <Section
        title={t("stash.access.title")}
        end={
          <Button
            variant="quiet"
            className="-me-2.75 underline decoration-border underline-offset-4"
            onClick={() => navigate(limitsPath)}
          >
            {t("stash.access.settings")}
          </Button>
        }
      >
        <AccessChoice
          kind={entry.kind}
          passkey={entry.keys.length > 0}
          value={saving ?? entry.access}
          onChange={onAccess}
        />
        {strict && entry.access !== "all" && (
          <p className="py-3 text-xs leading-normal text-muted-foreground">
            {t(entry.access === "ask" ? "stash.access.sinceAsk" : "stash.access.sinceMe", { name: strict.name })}
          </p>
        )}
      </Section>

      <More entry={entry} apps={apps} unresolved={unresolved} onSlots={onSlots} />
    </article>
  )
}
