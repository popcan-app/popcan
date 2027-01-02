import { Button, Callout } from "@popcan/ui"
import {
  appsClosedForget,
  appsGet,
  appsStoreApp,
  appsStoreSources,
  type AppClosed,
  type AppRow,
  type StoreApp,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import { useQuery } from "../../lib/use-query"
import { nameOf } from "../apps-model"
import { storeLinks } from "../store-model"

export type StoreFacts = Pick<StoreApp, "links" | "by" | "categories">

const ITSELF: ReadonlySet<AppClosed["kind"]> = new Set(["crash", "missing", "quit"])
const TEXTS: Partial<Record<AppClosed["kind"], MessageKey>> = {
  missing: "apps.closed.missing",
  memory: "apps.closed.memory",
  silent: "apps.closed.silent",
  ended: "apps.closed.ended",
}

function textOf(c: AppClosed, store: StoreFacts | undefined): MessageKey {
  const text = TEXTS[c.kind]
  if (text) return text
  if (c.kind === "crash" && !c.own) return "apps.closed.error"
  return store?.categories.some((x) => x.toLowerCase() === "finance") ? "apps.closed.bank" : "apps.closed.unknown"
}

async function storeFacts(app: string): Promise<StoreFacts | undefined> {
  const { origin, package: id } = await appsGet({ app })
  const source = origin?.kind === "file" ? undefined : origin?.source
  if (!source || !(await appsStoreSources()).some((s) => s.id === source)) return undefined
  return (await appsStoreApp({ source, id })).app
}

interface NoteProps {
  row: AppRow
  /** An agent works on the screen, so the owner does not start apps there */
  held: boolean
  open: () => Promise<unknown>
  reload: () => void
}

/** What the phone said about a start that ended at once. Nothing while the last start went well. */
export function AppClosedNote(props: NoteProps) {
  return props.row.closed ? <Note {...props} key={props.row.app} closed={props.row.closed} /> : null
}

function Note({ closed, ...props }: NoteProps & { closed: AppClosed }) {
  const store = useQuery(`apps:closed:${props.row.app}`, () => storeFacts(props.row.app))
  return <ClosedCallout {...props} closed={closed} store={store.data} />
}

export function ClosedCallout({
  row,
  closed,
  store,
  held,
  open,
  reload,
}: NoteProps & { closed: AppClosed; store?: StoreFacts }) {
  const { busy, error, act } = useAct(reload)
  const name = nameOf(row)
  const website = store && storeLinks(store).find((l) => l.kind === "website")
  const forget = () => appsClosedForget({ app: row.app })
  return (
    <Callout
      tone="warn"
      role="status"
      title={t(ITSELF.has(closed.kind) ? "apps.closed.title.itself" : "apps.closed.title.was", { name })}
    >
      <p>{t(textOf(closed, store))}</p>
      <div className="mt-2 flex flex-wrap gap-2">
        <Button
          size="sm"
          loading={busy === "open"}
          disabled={held || busy !== undefined}
          onClick={() => act("open", () => open().then(forget))}
        >
          {t("common.action.retry")}
        </Button>
        {website ? (
          <Button asChild size="sm" variant="ghost">
            <a href={website.href} target="_blank" rel="noreferrer">
              {t("apps.closed.website", { name })}
            </a>
          </Button>
        ) : null}
        <Button size="sm" variant="ghost" disabled={busy !== undefined} onClick={() => act("close", forget)}>
          {t("common.action.close")}
        </Button>
      </div>
      {closed.error ? (
        <details className="mt-1 min-w-0">
          <summary className="min-h-8 cursor-pointer py-1 max-md:min-h-11">{t("apps.closed.details")}</summary>
          <code dir="ltr" className="[overflow-wrap:anywhere]">
            {closed.error}
          </code>
        </details>
      ) : null}
      <ErrorLine text={error} />
    </Callout>
  )
}
