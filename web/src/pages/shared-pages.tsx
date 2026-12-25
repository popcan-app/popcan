import {
  Button,
  Callout,
  Checkbox,
  CopyField,
  Dialog,
  DialogContent,
  Field,
  InlineConfirm,
  Input,
  Panel,
  PermissionsDelta,
  RadioGroup,
  RadioGroupItem,
  SectionHeading,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Tag,
} from "@popcan/ui"
import { TriangleExclamationPoint } from "lucide-react"
import { useState, type FormEvent } from "react"
import {
  calendarPhone,
  sharedPageLinkCreate,
  sharedPageLinkDelete,
  sharedPagePreview,
  sharedPagePublish,
  sharedPages,
  sharedPageWithdraw,
  type PhoneCalendars,
  type SharedLink,
  type SharedPage,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { attempt, copy, ErrorLine, errorText } from "../lib/act"
import { dateTime } from "../lib/format"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import {
  books,
  failedAs,
  linkInput,
  LIVES,
  newLink,
  noTimesFor,
  pageRights,
  shareState,
  withKind,
  type LinkDraft,
} from "./shared-pages-model"

const LOOK_MS = 60_000
const warnIcon = <TriangleExclamationPoint />

/** The server knows that a preview was opened once its window asked for the page, so the list is read again when the owner is back. */
export function onReturn(run: () => void, page: Pick<EventTarget, "addEventListener"> = window) {
  page.addEventListener("focus", run, { once: true })
}

/** The window opens with the press, because browsers block one that opens after an answer. */
async function openPreview(name: string) {
  const tab = window.open("about:blank", "_blank")
  if (!tab) throw new Error(t("pages.shared.previewBlocked"))
  tab.opener = null
  try {
    tab.location.replace((await sharedPagePreview({ name })).url)
  } catch (e) {
    tab.close()
    throw e
  }
}

function LinkFields({
  draft,
  taken,
  onChange,
}: {
  draft: LinkDraft
  taken: boolean
  onChange: (next: LinkDraft) => void
}) {
  return (
    <>
      <Field label={t("pages.shared.form.kind")}>
        <RadioGroup
          value={draft.kind}
          onValueChange={(v) => onChange(withKind(draft, v === "readable" ? "readable" : "secret"))}
        >
          <RadioGroupItem
            value="secret"
            label={t("pages.shared.link.secret")}
            description={t("pages.shared.link.secretHint")}
          />
          <RadioGroupItem
            value="readable"
            label={t("pages.shared.link.readable")}
            description={t("pages.shared.link.readableHint")}
          />
        </RadioGroup>
      </Field>
      {draft.kind === "readable" && (
        <Field
          label={t("pages.shared.form.path")}
          description={t("pages.shared.form.pathHint")}
          error={taken ? t("pages.shared.form.pathTaken") : undefined}
        >
          <Input
            value={draft.path}
            maxLength={48}
            dir="ltr"
            className="font-mono"
            autoComplete="off"
            onChange={(e) => onChange({ ...draft, path: e.target.value })}
          />
        </Field>
      )}
      <Field label={t("pages.shared.form.life")}>
        <Select value={String(draft.days)} onValueChange={(v) => onChange({ ...draft, days: Number(v) })}>
          <SelectTrigger />
          <SelectContent>
            {LIVES.map((days) => (
              <SelectItem key={days} value={String(days)}>
                {days === 0 ? t("pages.shared.form.forever") : t("pages.shared.form.days", { count: days })}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
    </>
  )
}

/** Said before publishing, because a visitor only sees that the call failed. */
export function CannotSend({ page }: { page: SharedPage }) {
  if (!page.cannotSend) return null
  return (
    <Callout
      tone="warn"
      actions={
        <Button size="sm" onClick={() => navigate("/settings/agents/policy")}>
          {t("pages.shared.toAgents")}
        </Button>
      }
    >
      {t("pages.shared.cannotSend")}
    </Callout>
  )
}

/** The one warning before a page is published. It is made from the page's own code and not from what its author says. */
export function PublishWarning({ page }: { page: SharedPage }) {
  const functions = page.functions.map((f) => f.name)
  const rights = pageRights(page)
  return (
    <Callout tone="danger" icon={warnIcon} title={t("pages.shared.warning.title")}>
      <div className="grid min-w-0 gap-2 text-sm text-foreground">
        <p>{t(page.published ? "pages.shared.warning.again" : "pages.shared.warning.about", { title: page.title })}</p>
        <p>{t("pages.shared.warning.risk")}</p>
        <p>{t("pages.shared.warning.code")}</p>
        {page.shared.length > 0 && (
          <p>
            {t("pages.shared.warning.both", { count: page.shared.length })}{" "}
            <bdi className="font-mono">{page.shared.join(", ")}</bdi>
          </p>
        )}
        {functions.length > 0 && (
          <p>
            {t("pages.shared.warning.functions", { count: functions.length })}{" "}
            <bdi className="font-mono">{functions.join(", ")}</bdi>
          </p>
        )}
        {rights.added.length + rights.unchanged.length > 0 && (
          <>
            <p>{t("pages.shared.warning.may", { count: functions.length })}</p>
            <PermissionsDelta {...kitProps.permissionsDelta} {...rights} defaultUnchangedOpen headingLevel={3} />
          </>
        )}
        <p>{t("pages.shared.warning.server")}</p>
        <p>{t("pages.shared.warning.version")}</p>
      </div>
    </Callout>
  )
}

/** Publishing takes only the version whose preview was opened, so a page that changed meanwhile asks for another look. */
export function LookFirst({ page, onLooked }: { page: SharedPage; onLooked: () => void }) {
  return (
    <Callout
      tone="info"
      actions={
        <Button size="sm" onClick={() => void attempt(() => openPreview(page.name).then(() => onReturn(onLooked)))}>
          {t("pages.shared.preview")}
        </Button>
      }
    >
      {t("pages.shared.previewFirst")}
      {page.functions.length > 0 && ` ${t("pages.shared.previewCalls")}`}
    </Callout>
  )
}

function MadeLink({ link, onClose }: { link: SharedLink; onClose: () => void }) {
  return (
    <div className="grid min-w-0 gap-3">
      <CopyField {...kitProps.copyField} label={t("pages.shared.link.copy")} value={link.url ?? ""} onCopy={copy} />
      {link.kind === "secret" && <Callout tone="warn">{t("pages.shared.link.once")}</Callout>}
      <div className="flex justify-end">
        <Button variant="primary" onClick={onClose}>
          {t("pages.shared.done.close")}
        </Button>
      </div>
    </div>
  )
}

function ShareForm({
  page,
  publish,
  onDone,
  onStale,
  onClose,
}: {
  page: SharedPage
  publish: boolean
  onDone: (link: SharedLink | undefined) => void
  onStale: () => void
  onClose: () => void
}) {
  const withLink = !publish || shareState(page) !== "public"
  const [draft, setDraft] = useState(() => newLink(page))
  const [accepted, setAccepted] = useState<string>()
  const understood = accepted === page.version
  const [busy, setBusy] = useState(false)
  const [taken, setTaken] = useState(false)
  const [error, setError] = useState<string>()
  const link = withLink ? linkInput(draft) : undefined
  const ready = (!withLink || link !== undefined) && (!publish || (understood && page.previewed))

  const send = async () => {
    setBusy(true)
    setTaken(false)
    setError(undefined)
    try {
      const { name, version } = page
      if (publish) onDone((await sharedPagePublish({ name }, { version, understood, link })).link)
      else if (link) onDone((await sharedPageLinkCreate({ name }, link)).link)
    } catch (e) {
      if (failedAs(e, "taken")) setTaken(true)
      else setError(failedAs(e, "changed") || failedAs(e, "preview") ? t("pages.shared.moved") : errorText(e))
      onStale()
    } finally {
      setBusy(false)
    }
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !busy) void send()
  }
  return (
    <form className="grid min-w-0 gap-3" onSubmit={submit}>
      {publish && !page.previewed && <LookFirst page={page} onLooked={onStale} />}
      {publish && <CannotSend page={page} />}
      {publish && <PublishWarning page={page} />}
      {withLink && (
        <LinkFields
          draft={draft}
          taken={taken}
          onChange={(next) => {
            setTaken(false)
            setDraft(next)
          }}
        />
      )}
      {publish && (
        <label className="flex items-center gap-2 text-sm font-medium">
          <Checkbox checked={understood} onCheckedChange={(v) => setAccepted(v === true ? page.version : undefined)} />
          {t("pages.shared.warning.accept")}
        </label>
      )}
      <ErrorLine text={error} />
      <div className="flex min-w-0 flex-wrap justify-end gap-2">
        <Button onClick={onClose}>{t("common.action.cancel")}</Button>
        <Button type="submit" variant={publish ? "danger" : "primary"} loading={busy} disabled={!ready}>
          {t(publish ? "pages.shared.publish" : "pages.shared.form.create")}
        </Button>
      </div>
    </form>
  )
}

interface Sharing {
  page: SharedPage
  publish: boolean
}

function ShareDialog({ page, publish, onChanged, onClose }: Sharing & { onChanged: () => void; onClose: () => void }) {
  const [made, setMade] = useState<SharedLink>()
  const done = (link: SharedLink | undefined) => {
    onChanged()
    if (link) setMade(link)
    else onClose()
  }
  const asking = publish ? t("pages.shared.publish") : t("pages.shared.newLink")
  const finished = publish ? t("pages.shared.done.title") : t("pages.shared.done.link")
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={made ? finished : asking} showClose>
        {made ? (
          <MadeLink link={made} onClose={onClose} />
        ) : (
          <ShareForm page={page} publish={publish} onDone={done} onStale={onChanged} onClose={onClose} />
        )}
      </DialogContent>
    </Dialog>
  )
}

function LinkRow({ page, link, onChanged }: { page: SharedPage; link: SharedLink; onChanged: () => void }) {
  const secret = link.kind === "secret"
  const life = link.expires
    ? t("pages.shared.link.ends", { time: dateTime(link.expires) })
    : t("pages.shared.link.endless")
  return (
    <li className="flex min-w-0 flex-wrap items-center gap-2">
      <div className="grid min-w-0 flex-1 basis-60 gap-0.5">
        {link.url && !link.ended ? (
          <CopyField {...kitProps.copyField} label={t("pages.shared.link.copy")} value={link.url} onCopy={copy} />
        ) : (
          <span className="text-sm">{t(secret ? "pages.shared.link.secret" : "pages.shared.link.readable")}</span>
        )}
        <span className="text-xs text-muted-foreground">{link.ended ? t("pages.shared.link.ended") : life}</span>
      </div>
      <InlineConfirm
        {...kitProps.inlineConfirm}
        label={t("pages.shared.link.end")}
        question={t("pages.shared.link.endAsk")}
        confirmLabel={t("pages.shared.link.end")}
        onConfirm={() =>
          void attempt(() => sharedPageLinkDelete({ name: page.name, id: link.id }).then(onChanged, failing(onChanged)))
        }
      />
    </li>
  )
}

/** The list is read again also after a failure, which may mean that it is out of date. */
const failing = (after: () => void) => (e: unknown) => {
  after()
  throw e
}

const tones = { private: "neutral", public: "warn", noLink: "neutral" } as const

export function SharedPageCard({
  page,
  address,
  noTimes,
  onShare,
  onChanged,
}: {
  page: SharedPage
  address: boolean
  noTimes?: PhoneCalendars["gap"]
  onShare: (publish: boolean) => void
  onChanged: () => void
}) {
  const state = shareState(page)
  return (
    <Panel as="li">
      <div className="flex min-w-0 items-center gap-2">
        <span className="min-w-0 flex-1 truncate text-sm font-semibold" dir="auto">
          {page.title}
        </span>
        <Tag tone={tones[state]}>{t(`pages.shared.state.${state}`)}</Tag>
      </div>
      {page.description && (
        <p className="line-clamp-2 text-sm text-muted-foreground" dir="auto">
          {page.description}
        </p>
      )}
      {page.changed && page.published && (
        <p className="text-xs text-warn">{t("pages.shared.changed", { time: dateTime(page.published) })}</p>
      )}
      <CannotSend page={page} />
      {noTimes && (
        <Callout
          tone="warn"
          actions={
            <Button size="sm" onClick={() => navigate("/calendar")}>
              {t("pages.shared.toCalendar")}
            </Button>
          }
        >
          {noTimes === "full"
            ? `${t("calendar.phone.noTimes.title")}. ${t("calendar.phone.noTimes.full")}`
            : t("pages.shared.noTimes")}
        </Callout>
      )}
      {page.links.length > 0 && (
        <ul className="grid min-w-0 gap-2">
          {page.links.map((l) => (
            <LinkRow key={l.id} page={page} link={l} onChanged={onChanged} />
          ))}
        </ul>
      )}
      <div className="flex min-w-0 flex-wrap gap-2">
        <Button
          size="sm"
          disabled={!address}
          onClick={() => void attempt(() => openPreview(page.name).then(() => onReturn(onChanged)))}
        >
          {t("pages.shared.preview")}
        </Button>
        {(!page.published || page.changed) && (
          <Button size="sm" variant="primary" disabled={!address} onClick={() => onShare(true)}>
            {t(page.published ? "pages.shared.publishAgain" : "pages.shared.publish")}
          </Button>
        )}
        {page.published && (
          <>
            <Button size="sm" disabled={!address} onClick={() => onShare(false)}>
              {t("pages.shared.newLink")}
            </Button>
            <InlineConfirm
              {...kitProps.inlineConfirm}
              label={t("pages.shared.stop")}
              question={t("pages.shared.stopAsk", { title: page.title })}
              confirmLabel={t("pages.shared.stop")}
              onConfirm={() =>
                void attempt(() => sharedPageWithdraw({ name: page.name }).then(onChanged, failing(onChanged)))
              }
            />
          </>
        )}
      </div>
    </Panel>
  )
}

/** Pages for visitors. Nothing shows while the workspace has none. */
export function SharedPagesSection() {
  const q = useQuery("shared-pages", () => sharedPages(), LOOK_MS)
  const phone = useQuery(
    `calendar-phone:${String(q.data?.pages.some(books) ?? false)}`,
    () => (q.data?.pages.some(books) ? calendarPhone() : Promise.resolve(undefined)),
    LOOK_MS,
  )
  const [sharing, setSharing] = useState<Sharing>()
  if (!q.data || q.data.pages.length === 0) return null
  const address = !!q.data.address
  return (
    <section className="grid min-w-0 gap-3 px-4.5 pb-4" aria-labelledby="shared-pages">
      <SectionHeading as="h2" variant="title" headingId="shared-pages" title={t("pages.shared.title")} />
      <p className="px-1 text-sm text-muted-foreground">{t("pages.shared.subtitle")}</p>
      {!address && (
        <Callout
          tone="info"
          actions={
            <Button size="sm" onClick={() => navigate("/settings/network")}>
              {t("pages.shared.toSettings")}
            </Button>
          }
        >
          {t("pages.shared.noAddress")}
        </Callout>
      )}
      <ul className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(20rem,100%),1fr))] gap-3.5">
        {q.data.pages.map((p) => (
          <SharedPageCard
            key={p.name}
            page={p}
            address={address}
            noTimes={noTimesFor(p, phone.data)}
            onShare={(publish) => setSharing({ page: p, publish })}
            onChanged={q.reload}
          />
        ))}
      </ul>
      {sharing && (
        <ShareDialog
          {...sharing}
          page={q.data.pages.find((p) => p.name === sharing.page.name) ?? sharing.page}
          onChanged={q.reload}
          onClose={() => setSharing(undefined)}
        />
      )}
    </section>
  )
}
