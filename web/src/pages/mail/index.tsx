import { Button, cn, Empty, LoadError, PhoneLayout } from "@popcan/ui"
import { useState, type ReactNode } from "react"
import { codesList, mailAccountsList, type Code, type MailAccount } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useOnePane } from "../../lib/use-media"
import { useQuery } from "../../lib/use-query"
import { PageShell } from "../../shell/page-shell"
import { MailList, OtherCodes, useMails } from "./list"
import { senderName } from "./mail-model"
import { MailboxDialog } from "./mailbox-dialog"
import { tap } from "./parts"
import { Reader } from "./reader"
import { SetUp } from "./setup"

type Tab = "mail" | "setup"

function First({ codes, onConnect }: { codes: readonly Code[]; onConnect: () => void }) {
  return (
    <div className="h-full min-h-0 min-w-0 overflow-y-auto">
      <div className="mx-auto grid w-full max-w-140 min-w-0 content-start gap-8 px-6 pt-24 pb-14 max-md:px-4 max-md:pt-10">
        <OtherCodes codes={codes} className="-mx-3 mb-4 border-b-0 pb-0" />
        <div className="grid gap-3">
          <h2 className="text-3xl leading-tight font-medium tracking-tight text-balance">{t("mailp.start.title")}</h2>
          <p className="text-md leading-relaxed text-pretty text-muted-foreground">{t("mailp.start.text")}</p>
        </div>
        <ul className="grid gap-3 border-y border-border py-5 text-base">
          <li>{t("mailp.start.separate")}</li>
          <li>{t("mailp.start.reads")}</li>
          <li>{t("mailp.start.kept")}</li>
        </ul>
        <Button
          variant="neutral"
          size="lg"
          className={cn("justify-self-start max-md:justify-self-stretch", tap)}
          onClick={onConnect}
        >
          {t("mailp.dialog.connect")}
        </Button>
      </div>
    </div>
  )
}

interface Opened {
  id: string
  from: string
}

function Inbox({
  accounts,
  codes,
  onePane,
  open,
  onOpen,
  onChecked,
  onSetUp,
}: {
  accounts: readonly MailAccount[]
  codes: readonly Code[]
  onePane: boolean
  open: Opened | undefined
  onOpen: (mail: Opened | undefined) => void
  onChecked: () => void
  onSetUp: () => void
}) {
  const [find, setFind] = useState("")
  const [box, setBox] = useState("")
  const mails = useMails(find, box)
  return (
    <PhoneLayout
      {...kitProps.phoneLayout}
      mode={onePane ? "narrow" : "wide"}
      listWidth="21.25rem"
      detailHeader={false}
      view={open ? "detail" : "list"}
      onBack={() => onOpen(undefined)}
      listLabel={t("mailp.list.label")}
      detailLabel={t("mailp.reader.label")}
      list={
        <MailList
          mails={mails}
          find={find}
          onFind={setFind}
          box={box}
          onBox={setBox}
          accounts={accounts}
          codes={codes}
          selected={open?.id}
          onOpen={(m) => onOpen({ id: m.id, from: senderName(m) })}
          onChecked={onChecked}
          onSetUp={onSetUp}
        />
      }
      placeholder={
        mails.items.length > 0 ? (
          <Empty
            className="grid h-full content-center"
            title={t("mailp.reader.empty.title")}
            description={t("mailp.reader.empty.description")}
          />
        ) : null
      }
      detail={open ? <Reader key={open.id} id={open.id} accounts={accounts} codes={codes} /> : null}
    />
  )
}

export default function Page() {
  const [tab, setTab] = useState<Tab>("mail")
  const [open, setOpen] = useState<Opened>()
  const [connecting, setConnecting] = useState(false)
  const onePane = useOnePane()
  const accounts = useQuery("mail:accounts", () => mailAccountsList(), 60_000)
  const codes = useQuery("codes", () => codesList(), 15_000)
  const boxes = accounts.data?.items
  const live = codes.data?.items ?? []
  const reload = () => {
    accounts.reload()
    codes.reload()
  }
  const back = () => setOpen(undefined)
  const inside = tab === "mail" && onePane && Boolean(boxes?.length) ? open : undefined
  let body: ReactNode = null
  if (accounts.error && !boxes)
    body = (
      <div className="mx-auto w-full max-w-140 px-6 pt-24 max-md:px-4 max-md:pt-10">
        <LoadError {...kitProps.loadError} title={t("mailp.list.failed.title")} onRetry={accounts.reload} />
      </div>
    )
  else if (!boxes) body = null
  else if (tab === "setup") body = <SetUp accounts={boxes} onChanged={reload} />
  else if (boxes.length === 0) body = <First codes={live} onConnect={() => setConnecting(true)} />
  else
    body = (
      <Inbox
        accounts={boxes}
        codes={live}
        onePane={onePane}
        open={open}
        onOpen={setOpen}
        onChecked={reload}
        onSetUp={() => setTab("setup")}
      />
    )
  return (
    <PageShell
      section="mail"
      title={inside ? inside.from : t("inbox.mail.title")}
      onBack={inside ? back : undefined}
      tabs={
        inside
          ? undefined
          : {
              label: t("mailp.tabs.label"),
              value: tab,
              onChange: (v: string) => setTab(v === "setup" ? "setup" : "mail"),
              items: [
                { id: "mail", label: t("mailp.tabs.mail") },
                { id: "setup", label: t("mailp.tabs.setup") },
              ],
            }
      }
    >
      {body}
      <MailboxDialog open={connecting} onClose={() => setConnecting(false)} onSaved={reload} />
    </PageShell>
  )
}
