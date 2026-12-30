import { Button, Callout } from "@popcan/ui"
import type { ReactNode } from "react"
import type { TicketHelp } from "../../api/api.gen"
import { t } from "../../i18n"
import { dateTime } from "../../lib/format"
import { navigate } from "../../lib/router"
import { TAKE_OVER } from "../machines/paths"
import { whyText } from "./model"

const ID_SETTINGS = "/settings/advanced/popcan"

export function Column({ children }: { children: ReactNode }) {
  return (
    <div className="mx-auto grid w-full max-w-180 min-w-0 content-start gap-7 px-4 pt-5 pb-14 md:px-6 md:pt-7">
      {children}
    </div>
  )
}

function Way({ to, children }: { to: string; children: string }) {
  return (
    <Button size="sm" variant="flat" onClick={() => navigate(to)}>
      {children}
    </Button>
  )
}

/** What keeps letters and answers from passing, and what the owner can do about it. */
export function Notices({ help, id = true }: { help: TicketHelp; id?: boolean }) {
  const { link } = help
  const list: ReactNode[] = []
  if (link === "off") list.push(<Callout key="off" tone="neutral" title={t("help.line.off")} />)
  else if (link === "held")
    list.push(
      <Callout
        key="held"
        tone="warn"
        title={t("help.line.held")}
        actions={<Way to={TAKE_OVER}>{t("help.line.heldAction")}</Way>}
      />,
    )
  else if (link !== "on" && id)
    list.push(
      <Callout
        key="id"
        tone="warn"
        title={whyText(link, help)}
        actions={<Way to={ID_SETTINGS}>{t("help.line.idAction")}</Way>}
      />,
    )
  if (link !== "off" && help.clockWrong) list.push(<Callout key="clock" tone="warn" title={t("help.line.clock")} />)
  if (link !== "off" && help.noNewsSince)
    list.push(<Callout key="news" tone="warn" title={t("help.line.noNews", { date: dateTime(help.noNewsSince) })} />)
  return list.length > 0 ? <div className="grid min-w-0 gap-2">{list}</div> : null
}

export function Safety() {
  return <p className="text-xs text-muted-foreground">{t("help.safety")}</p>
}
