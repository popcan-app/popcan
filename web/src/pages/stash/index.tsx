import { Button, Empty, LoadError, PhoneLayout, Toast, ToastProvider, ToastViewport } from "@popcan/ui"
import { Plus, TriangleAlert } from "lucide-react"
import { useRef, useState, type ReactNode } from "react"
import {
  agreementsGet,
  stashAlike,
  stashClear,
  stashDelete,
  stashDeleted,
  stashDuplicate,
  stashGet,
  stashList,
  stashPasskeyRemove,
  stashRestore,
  stashSlots,
  stashTakeOut,
  stashUpdate,
  type StashEntry,
  type StashPart,
  type StashPasskey,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { navigate } from "../../lib/router"
import { useOnePane } from "../../lib/use-media"
import { useQuery } from "../../lib/use-query"
import type { RouteProps } from "../../routes"
import { PageShell } from "../../shell/page-shell"
import { usePhoneApps } from "./apps"
import { StashConsent } from "./consent"
import { DeletedPage } from "./deleted"
import { Detail } from "./detail"
import {
  DeleteAllDialog,
  DeleteDialog,
  ExportDialog,
  ImportDialog,
  PasskeyDialog,
  SafetyDialog,
  TakeOutDialog,
} from "./dialogs"
import { DuplicatesDialog } from "./duplicates"
import { ItemForm } from "./form"
import { noFilters, StashList, useStashItems, type ListFilters } from "./list"
import { touch } from "./parts"
import { SlotsDialog } from "./slots"
import { emptySlots } from "./slots-model"
import { editOf, isStale, listed, type Access } from "./stash-model"

const addIcon = <Plus aria-hidden />

type Shown =
  | { is: "duplicates" | "import" | "export" | "slots" | "delete" | "clear" }
  | { is: "passkey"; passkey: StashPasskey }
  | { is: "part"; part: StashPart }

interface Said {
  id: number
  text: string
  undo?: () => void
}

function First({ onAdd, onImport, onDeleted }: { onAdd: () => void; onImport: () => void; onDeleted: () => void }) {
  return (
    <div className="h-full min-h-0 min-w-0 overflow-y-auto">
      <div className="mx-auto grid w-full max-w-140 content-start gap-6 px-6 pt-24 pb-14 max-md:px-4 max-md:pt-10">
        <h2 className="text-3xl font-medium tracking-tight">{t("stash.first.title")}</h2>
        <p className="text-md leading-relaxed text-muted-foreground">{t("stash.first.text")}</p>
        <div className="flex flex-wrap gap-2">
          <Button variant="neutral" size="lg" onClick={onAdd}>
            {t("stash.first.add")}
          </Button>
          <Button variant="ghost" size="lg" onClick={onImport}>
            {t("stash.first.import")}
          </Button>
        </div>
        <div className="mt-4 flex flex-wrap gap-1 border-t border-border pt-4">
          <Button variant="quiet" className="-ms-2.75" onClick={onDeleted}>
            {t("stash.deleted.title")}
          </Button>
        </div>
      </div>
    </div>
  )
}

function Failed({ onRetry }: { onRetry: () => void }) {
  return (
    <div className="mx-auto w-full max-w-140 px-6 pt-24 max-md:px-4 max-md:pt-10">
      <LoadError {...kitProps.loadError} title={t("stash.failed")} onRetry={onRetry} />
    </div>
  )
}

function Safety({ onClick }: { onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="flex min-h-7 max-w-full items-center gap-1.5 rounded-md px-1.5 text-sm text-foreground hover:bg-hover focus-visible:-outline-offset-2 max-md:min-h-11"
    >
      <TriangleAlert aria-hidden className="size-3.5 shrink-0 text-warn" />
      <span className="truncate underline decoration-border underline-offset-4">{t("stash.safety.badge")}</span>
    </button>
  )
}

function Stash({ app, badge }: { app: string; badge: ReactNode }) {
  const onePane = useOnePane()
  const apps = usePhoneApps()
  const [filters, setFilters] = useState<ListFilters>(noFilters)
  const [open, setOpen] = useState("")
  const [form, setForm] = useState<"" | "new" | "edit">("")
  const [bin, setBin] = useState(false)
  const [shown, setShown] = useState<Shown>()
  const [said, setSaid] = useState<Said>()
  const [fresh, setFresh] = useState<{ entry: StashEntry; at: number }>()
  const [saving, setSaving] = useState<Access>()
  const count = useRef(0)
  const usedBy = useRef(new Map<string, readonly string[]>())
  const whole = useQuery("stash", () => stashList({ limit: 1 }))
  const found = useStashItems(filters, app)
  const pairs = useQuery("stash-alike", () => stashAlike())
  const slots = useQuery("stash-slots", () => stashSlots())
  const deleted = useQuery("stash-deleted", () => stashDeleted())
  const loaded = useQuery(`stash-entry:${open}`, () => (open ? stashGet({ id: open }) : Promise.resolve(undefined)))
  const newer =
    fresh !== undefined &&
    fresh.entry.id === open &&
    (fresh.entry.version > (loaded.data?.version ?? 0) || fresh.at > (loaded.updated ?? 0))
  const item = newer ? fresh.entry : open ? loaded.data : undefined

  const say = (text: string, undo?: () => void) => setSaid({ id: ++count.current, text, undo })
  const close = () => setShown(undefined)
  const reload = () => {
    setFresh(undefined)
    for (const q of [whole, found.first, pairs, slots, deleted, loaded]) q.reload()
  }
  const show = (id: string) => {
    setForm("")
    setOpen(id)
  }
  const add = () => {
    setBin(false)
    setForm("new")
  }
  const restore = (entry: { id: string; name: string }) =>
    attempt(async () => {
      await stashRestore({ id: entry.id })
      const skills = usedBy.current.get(entry.id) ?? []
      say(
        skills.length > 0
          ? t("stash.said.backSkills", { name: entry.name, skills: listed(skills), count: skills.length })
          : t("stash.said.back", { name: entry.name }),
      )
      reload()
    })
  const setAccess = (entry: StashEntry, access: Access) => {
    if (saving) return
    setSaving(access)
    void attempt(async () => {
      try {
        const saved = await stashUpdate({ id: entry.id }, editOf(entry, { access }))
        setFresh({ entry: saved, at: Date.now() })
        found.first.reload()
      } catch (e) {
        if (!isStale(e)) throw e
        reload()
        throw new Error(t("stash.stale.short"), { cause: e })
      }
    }).then(() => setSaving(undefined))
  }

  const backTo = bin
    ? () => setBin(false)
    : onePane && (form || open)
      ? () => {
          if (form) setForm("")
          else setOpen("")
        }
      : undefined
  const total = whole.data?.total ?? 0
  const first = whole.data !== undefined && total === 0 && !form
  const adding = whole.data !== undefined && !first && !bin && !form && !(onePane && open)

  let body: ReactNode = null
  if (whole.error && !whole.data) body = <Failed onRetry={reload} />
  else if (!whole.data) body = null
  else if (bin)
    body = (
      <DeletedPage
        list={deleted}
        onRestore={restore}
        onPurged={(name) => {
          deleted.reload()
          say(t("stash.said.purged", { name }))
        }}
      />
    )
  else if (first)
    body = <First onAdd={add} onImport={() => setShown({ is: "import" })} onDeleted={() => setBin(true)} />
  else
    body = (
      <PhoneLayout
        {...kitProps.phoneLayout}
        listWidth="21.25rem"
        mode={onePane ? "narrow" : "wide"}
        view={form || open ? "detail" : "list"}
        onBack={() => setOpen("")}
        detailHeader={false}
        listLabel={t("stash.list.label")}
        detailLabel={t(form ? "stash.form.label" : "stash.detail.label")}
        list={
          <StashList
            found={found}
            filters={filters}
            onFilters={setFilters}
            app={app ? apps.nameOf(app) : ""}
            onNoApp={() => navigate("/stash", true)}
            chosen={form === "new" ? undefined : open}
            pairs={pairs.data?.pairs.length ?? 0}
            emptySlots={emptySlots(slots.data?.slots ?? [])}
            deleted={deleted.data?.items.length ?? 0}
            onOpen={(entry) => show(entry.id)}
            onPairs={() => setShown({ is: "duplicates" })}
            onSlots={() => setShown({ is: "slots" })}
            onDeleted={() => setBin(true)}
            menu={[
              { id: "in", label: t("stash.import.title"), onSelect: () => setShown({ is: "import" }) },
              { id: "out", label: t("stash.export.menu"), onSelect: () => setShown({ is: "export" }) },
              {
                id: "slots",
                label: t("stash.slots.title"),
                separated: true,
                onSelect: () => setShown({ is: "slots" }),
              },
              {
                id: "all",
                label: t("stash.clear.menu"),
                tone: "danger",
                separated: true,
                onSelect: () => setShown({ is: "clear" }),
              },
            ]}
          />
        }
        placeholder={
          <Empty
            className="grid h-full content-center"
            title={t("stash.detail.choose")}
            description={t("stash.detail.chooseText")}
          />
        }
        detail={
          form && (form === "new" || item) ? (
            <ItemForm
              key={form === "new" ? "new" : open}
              entry={form === "edit" ? item : undefined}
              apps={apps}
              onCancel={() => setForm("")}
              onSaved={(entry) => {
                reload()
                setFresh({ entry, at: Date.now() })
                show(entry.id)
                say(t("stash.said.saved"))
              }}
            />
          ) : item ? (
            <Detail
              key={item.id}
              entry={item}
              apps={apps}
              saving={saving}
              onAccess={(access) => setAccess(item, access)}
              onEdit={() => setForm("edit")}
              onDuplicate={() =>
                void attempt(async () => {
                  const copy = await stashDuplicate({ id: item.id })
                  reload()
                  show(copy.id)
                  say(t("stash.said.duplicated"))
                })
              }
              onDelete={() => setShown({ is: "delete" })}
              onRemovePasskey={(passkey) => setShown({ is: "passkey", passkey })}
              onTakeOut={(part) => setShown({ is: "part", part })}
              onSlots={() => setShown({ is: "slots" })}
              onBack={(entry) => {
                reload()
                setFresh({ entry, at: Date.now() })
                say(t("stash.said.earlierBack"))
              }}
              onForgotten={() => {
                loaded.reload()
                say(t("stash.said.earlierGone"))
              }}
            />
          ) : open && loaded.error ? (
            <Failed onRetry={loaded.reload} />
          ) : null
        }
      />
    )

  return (
    <ToastProvider {...kitProps.toastProvider}>
      <PageShell
        section="vault"
        status={badge}
        onBack={backTo}
        actions={
          adding
            ? [{ id: "add", label: t("common.action.add"), icon: addIcon, variant: "ghost", onSelect: add }]
            : undefined
        }
      >
        <div className={`${touch} h-full min-h-0 min-w-0`}>{body}</div>
      </PageShell>
      {shown?.is === "duplicates" && (
        <DuplicatesDialog
          pairs={pairs.data?.pairs ?? []}
          apps={apps}
          onChanged={reload}
          onJoined={(into) => {
            if (!onePane || open) show(into)
          }}
          onClose={close}
        />
      )}
      {shown?.is === "slots" && (
        <SlotsDialog
          slots={slots.data?.slots ?? []}
          onChanged={() => {
            slots.reload()
            loaded.reload()
          }}
          onClose={close}
        />
      )}
      {shown?.is === "import" && <ImportDialog onDone={reload} onClose={close} />}
      {shown?.is === "export" && <ExportDialog onClose={close} />}
      {shown?.is === "clear" && (
        <DeleteAllDialog
          count={total}
          onClose={close}
          onDone={async () => {
            await stashClear()
            close()
            show("")
            setFilters(noFilters)
            reload()
            say(t("stash.said.cleared"))
          }}
        />
      )}
      {shown?.is === "delete" && item && (
        <DeleteDialog
          item={item}
          onClose={close}
          onDone={async () => {
            await stashDelete({ id: item.id })
            usedBy.current.set(item.id, item.skills)
            close()
            show("")
            reload()
            say(
              t("stash.said.deleted", { name: item.name }),
              () => void restore(item).then((ok) => ok && show(item.id)),
            )
          }}
        />
      )}
      {shown?.is === "passkey" && item && (
        <PasskeyDialog
          item={item}
          passkey={shown.passkey}
          onClose={close}
          onDone={async () => {
            await stashPasskeyRemove({ id: item.id, passkey: shown.passkey.id })
            close()
            reload()
            say(t("stash.said.passkey"))
          }}
        />
      )}
      {shown?.is === "part" && item && (
        <TakeOutDialog
          item={item}
          part={shown.part}
          onClose={close}
          onDone={async () => {
            await stashTakeOut({ id: item.id }, { part: shown.part.id })
            close()
            reload()
            say(t("stash.said.apart", { name: shown.part.name }))
          }}
        />
      )}
      {said && (
        <Toast
          {...kitProps.toast}
          key={said.id}
          title={said.text}
          action={said.undo && { label: t("stash.said.undo"), altText: t("stash.said.undoAlt"), onClick: said.undo }}
          onOpenChange={(next) => !next && setSaid(undefined)}
        />
      )}
      <ToastViewport />
    </ToastProvider>
  )
}

export default function StashPage({ match }: RouteProps) {
  const [why, setWhy] = useState(false)
  const agreements = useQuery("agreements", () => agreementsGet())
  const consent = agreements.data?.consents.find((c) => c.id === "stash")
  const badge = <Safety onClick={() => setWhy(true)} />
  return (
    <>
      {agreements.data && !consent?.pending ? (
        <Stash app={match.query.get("app") ?? ""} badge={badge} />
      ) : (
        <PageShell section="vault" status={badge}>
          {consent ? (
            <StashConsent view={consent} onAgreed={agreements.reload} onWhy={() => setWhy(true)} />
          ) : agreements.error ? (
            <Failed onRetry={agreements.reload} />
          ) : null}
        </PageShell>
      )}
      {why && <SafetyDialog onClose={() => setWhy(false)} />}
    </>
  )
}
