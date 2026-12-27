import {
  Button,
  Empty,
  KeyValueList,
  KeyValueRow,
  LoadError,
  PhoneLayout,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
  Tag,
  type MoreMenuItem,
} from "@popcan/ui"
import { AppWindow, Brush, LogOut, Smartphone, Trash2 } from "lucide-react"
import { useState, type ReactNode } from "react"
import {
  browserSessionsClear,
  browserSessionsKeep,
  browserSessionsList,
  browserSessionsRemove,
  browserSessionsRemoveUnused,
  browserSessionsShow,
  type BrowserSession,
  type BrowserSessions,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { ErrorLine, useAct } from "../lib/act"
import { bytes, dateTime } from "../lib/format"
import { DeleteQuestion, H2, Line, Lines } from "../lib/page-parts"
import { navigate } from "../lib/router"
import { useNarrow } from "../lib/use-narrow"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { keepOptions, keepRequest, keepValue, madeBy, nameOf, problem, unused } from "./browser-sessions-model"

type Question = { kind: "clear" | "remove" | "unused" } | { kind: "site"; site: string }

function PhoneNote({ state }: { state: BrowserSessions["state"] }) {
  if (state === "ready") return null
  const [title, text] =
    state === "off"
      ? [t("browsersessions.phoneOff.title"), t("browsersessions.phoneOff.text")]
      : state === "old"
        ? [t("browsersessions.phoneOld.title"), t("browsersessions.phoneOld.text")]
        : [t("browsersessions.phoneError.title"), t("browsersessions.phoneError.text")]
  return (
    <div role="status" className="squircle grid min-w-0 gap-0.5 rounded-lg bg-warn-soft px-3 py-2 text-sm">
      <b className="font-medium">{title}</b>
      <span className="[overflow-wrap:anywhere]">{text}</span>
    </div>
  )
}

function StateTag({ session }: { session: BrowserSession }) {
  if (session.removing) return <Tag tone="warn">{t("browsersessions.removing")}</Tag>
  if (session.inUse) return <Tag tone="primary">{t("browsersessions.inUse.label")}</Tag>
  return null
}

function Detail({
  session,
  state,
  busy,
  narrow,
  onKeep,
  onAsk,
  onOpen,
}: {
  session: BrowserSession
  state: BrowserSessions["state"]
  busy: boolean
  narrow: boolean
  onKeep: (value: string) => void
  onAsk: (question: Question) => void
  onOpen: () => void
}) {
  const answers = state === "ready" && !session.removing
  const missing = state === "ready" && !session.known
  return (
    <div className="grid min-w-0 content-start gap-7 px-4.5 py-4">
      <div className="grid min-w-0 gap-3">
        <div className="flex min-w-0 flex-wrap items-center gap-3">
          {!narrow && (
            <h2 className="me-auto min-w-0 text-title font-medium tracking-tight [overflow-wrap:anywhere]">
              <bdi>{nameOf(session)}</bdi>
            </h2>
          )}
          <Button disabled={!answers || busy} onClick={onOpen} className="max-md:w-full">
            <Smartphone aria-hidden />
            {t("browsersessions.open")}
          </Button>
        </div>
        <StateTag session={session} />
        {session.shared && <p className="text-sm text-muted-foreground">{t("browsersessions.shared.text")}</p>}
        {session.inUse && !session.removing && (
          <p className="text-sm text-muted-foreground">{t("browsersessions.inUse.text")}</p>
        )}
      </div>
      <section aria-label={t("browsersessions.details")} className="grid min-w-0 gap-3">
        <KeyValueList>
          {session.madeBy && (
            <KeyValueRow label={t("browsersessions.madeBy.label")} value={<span dir="auto">{madeBy(session)}</span>} />
          )}
          {session.madeAt !== undefined && (
            <KeyValueRow label={t("browsersessions.madeAt")} value={dateTime(session.madeAt)} />
          )}
          {session.usedAt !== undefined && (
            <KeyValueRow label={t("browsersessions.usedAt")} value={dateTime(session.usedAt)} />
          )}
          {!missing && (
            <KeyValueRow
              label={t("browsersessions.size")}
              value={session.known ? bytes(session.bytes) : t("browsersessions.unknown")}
            />
          )}
          {session.shared && (
            <KeyValueRow label={t("browsersessions.keep.label")} value={t("browsersessions.keep.shared")} />
          )}
        </KeyValueList>
        {!session.shared && (
          <SettingsGroup>
            <SettingsRow
              label={t("browsersessions.keep.label")}
              description={session.byOwner ? t("browsersessions.keep.byOwner") : t("browsersessions.keep.hint")}
            >
              <SettingsSelect
                label={t("browsersessions.keep.label")}
                value={keepValue(session)}
                options={keepOptions(session)}
                disabled={busy || session.removing}
                onValueChange={onKeep}
              />
            </SettingsRow>
          </SettingsGroup>
        )}
      </section>
      {session.known && (
        <>
          <section aria-label={t("browsersessions.sites.title")} className="grid min-w-0 gap-2">
            <H2>{t("browsersessions.sites.title")}</H2>
            <p className="text-sm text-muted-foreground">
              {session.sites.length > 0 ? t("browsersessions.sites.hint") : t("browsersessions.sites.none")}
            </p>
            {session.sites.length > 0 && (
              <Lines>
                {session.sites.map((site) => (
                  <Line
                    key={site}
                    title={site}
                    end={
                      <Button
                        size="sm"
                        aria-label={t("browsersessions.site.signOut.label", { site })}
                        disabled={!answers || busy}
                        onClick={() => onAsk({ kind: "site", site })}
                      >
                        {t("browsersessions.site.signOut.button")}
                      </Button>
                    }
                  />
                ))}
              </Lines>
            )}
          </section>
          <section aria-label={t("browsersessions.pages.title")} className="grid min-w-0 gap-2">
            <H2>{t("browsersessions.pages.title")}</H2>
            {session.pages.length > 0 ? (
              <Lines>
                {session.pages.map((p) => (
                  <Line key={p.id} title={p.title || t("browsersessions.page.untitled")} text={p.url} />
                ))}
              </Lines>
            ) : (
              <p className="text-sm text-muted-foreground">{t("browsersessions.pages.none")}</p>
            )}
          </section>
        </>
      )}
    </div>
  )
}

export default function BrowserSessionsPage() {
  const narrow = useNarrow()
  const query = useQuery("browser-sessions", () => browserSessionsList(), 30_000)
  const [picked, setPicked] = useState<string>()
  const [question, setQuestion] = useState<Question>()
  const { busy, error, act } = useAct(query.reload)
  const state = query.data?.state ?? "ready"
  const all = query.data?.sessions ?? []
  const session = all.find((s) => s.id === picked) ?? all[0]
  const separate = all.filter((s) => !s.shared)
  const idle = state === "ready" ? unused(all) : []
  const name = session ? nameOf(session) : ""
  const run = (id: string, call: () => Promise<unknown>) =>
    act(id, () =>
      call().catch((err: unknown) => {
        throw new Error(problem(err, name))
      }),
    )
  const list = () => setPicked(undefined)
  const answers = state === "ready" && session !== undefined && !session.removing
  const open = () => {
    if (!session) return
    run("show", () => browserSessionsShow({ id: session.id }).then(() => navigate("/phone")))
  }
  const menu: MoreMenuItem[] = session
    ? [
        {
          id: "clear",
          label: t("browsersessions.clear.label"),
          icon: <LogOut aria-hidden />,
          tone: "danger",
          disabled: !answers || !session.known || busy !== undefined || (session.inUse && !session.shared),
          onSelect: () => setQuestion({ kind: "clear" }),
        },
        ...(session.shared
          ? []
          : [
              {
                id: "remove",
                label: t("browsersessions.remove.label"),
                icon: <Trash2 aria-hidden />,
                tone: "danger" as const,
                disabled: busy !== undefined || session.inUse || session.removing,
                onSelect: () => setQuestion({ kind: "remove" }),
              },
            ]),
      ]
    : []
  const removeUnused: MoreMenuItem = {
    id: "unused",
    label: t("browsersessions.removeUnused.label"),
    icon: <Brush aria-hidden />,
    disabled: idle.length === 0 || busy !== undefined,
    separated: !narrow,
    onSelect: () => setQuestion({ kind: "unused" }),
  }
  const close = () => setQuestion(undefined)
  const ask = (asked: Question): ReactNode => {
    if (!session) return null
    switch (asked.kind) {
      case "clear":
        return (
          <DeleteQuestion
            title={
              session.shared
                ? t("browsersessions.shared.clear.question")
                : t("browsersessions.clear.question", { name })
            }
            text={
              session.shared
                ? t("browsersessions.shared.clear.text", { count: session.sites.length })
                : t("browsersessions.clear.text")
            }
            label={t("browsersessions.clear.confirm")}
            onClose={close}
            onConfirm={() => run("clear", () => browserSessionsClear({ id: session.id }, {}))}
          />
        )
      case "remove":
        return (
          <DeleteQuestion
            title={t("browsersessions.remove.question", { name })}
            text={t("browsersessions.remove.text")}
            label={t("browsersessions.remove.confirm")}
            onClose={close}
            onConfirm={() => run("remove", () => browserSessionsRemove({ id: session.id }).then(list))}
          />
        )
      case "unused":
        return (
          <DeleteQuestion
            title={t("browsersessions.removeUnused.question", { count: idle.length })}
            text={t("browsersessions.removeUnused.text", { names: idle.map((s) => s.name).join(", ") })}
            label={t("browsersessions.remove.confirm")}
            onClose={close}
            onConfirm={() => run("unused", () => browserSessionsRemoveUnused().then(list))}
          />
        )
      case "site":
        return (
          <DeleteQuestion
            title={t("browsersessions.site.signOut.question", { site: asked.site })}
            text={t("browsersessions.site.signOut.text", { name })}
            label={t("browsersessions.clear.confirm")}
            onClose={close}
            onConfirm={() => run("site", () => browserSessionsClear({ id: session.id }, { site: asked.site }))}
          />
        )
    }
    return null
  }
  const row = (s: BrowserSession) => (
    <Line
      key={s.id}
      media={s.shared ? <Smartphone aria-hidden className="size-4" /> : <AppWindow aria-hidden className="size-4" />}
      title={nameOf(s)}
      text={
        s.shared
          ? t("browsersessions.shared.text")
          : [madeBy(s), s.usedAt ? dateTime(s.usedAt) : ""].filter(Boolean).join(" · ")
      }
      end={s.removing || s.inUse ? <StateTag session={s} /> : s.known ? bytes(s.bytes) : undefined}
      selected={!narrow && s.id === session?.id}
      onOpen={() => setPicked(s.id)}
    />
  )
  let main: ReactNode
  if (query.error && !query.data) main = <LoadError {...kitProps.loadError} onRetry={query.reload} />
  else if (!session) main = <Empty icon={<AppWindow />} title={t("app.loading")} />
  else
    main = (
      <PhoneLayout
        {...kitProps.phoneLayout}
        view={picked && session.id === picked ? "detail" : "list"}
        onBack={list}
        detailHeader={!narrow}
        listWidth="min(20rem,42%)"
        listLabel={t("browsersessions.list")}
        detailLabel={name}
        list={
          <div className="grid min-w-0 content-start gap-6 overflow-y-auto px-4.5 py-4">
            <PhoneNote state={state} />
            <ErrorLine text={error} />
            <Lines aria-label={t("browsersessions.shared.name")}>{all.filter((s) => s.shared).map(row)}</Lines>
            <section aria-label={t("browsersessions.separate")} className="grid min-w-0 gap-2">
              <H2>{t("browsersessions.separate")}</H2>
              {separate.length > 0 ? (
                <Lines>{separate.map(row)}</Lines>
              ) : (
                <Empty
                  icon={<AppWindow />}
                  title={t("browsersessions.none.title")}
                  description={t("browsersessions.none.text")}
                />
              )}
            </section>
          </div>
        }
        detail={
          <div className="min-h-0 min-w-0 flex-1 overflow-y-auto">
            {narrow && picked && (
              <div className="px-4.5 pt-3 empty:hidden">
                <ErrorLine text={error} />
              </div>
            )}
            <Detail
              key={session.id}
              session={session}
              state={state}
              busy={busy !== undefined}
              narrow={narrow}
              onOpen={open}
              onAsk={setQuestion}
              onKeep={(value) => {
                const keep = keepRequest(value)
                if (keep) run("keep", () => browserSessionsKeep({ id: session.id }, keep))
              }}
            />
          </div>
        }
      />
    )
  return (
    <PageShell
      section="browsersessions"
      menu={session ? (narrow ? [removeUnused] : [...menu, removeUnused]) : undefined}
      inside={
        picked && session?.id === picked
          ? { id: session.id, title: name, onBack: list, backLabel: t("browsersessions.back"), menu }
          : undefined
      }
    >
      {question && ask(question)}
      {main}
    </PageShell>
  )
}
