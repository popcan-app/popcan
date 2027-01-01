import { PopcanMark } from "@popcan/brand"
import {
  AccountMenu,
  AppShell,
  CountBadge,
  IconButton,
  PageHeader,
  Sidebar,
  SourceList,
  SourceListGroup,
  SourceListItem,
  StatusDot,
} from "@popcan/ui"
import { CircleUserRound, House, LogOut, Mail, Moon, Sun } from "lucide-react"
import { useState, type ReactNode } from "react"
import { findLook } from "@popcan/tokens/looks"
import type { Me, MyApp } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { otherLook, syncLook } from "../../lib/look"
import { followLink, navigate } from "../../lib/router"
import { AppMark } from "./mark"
import { MY_ACCOUNT, MY_APPS, MY_MESSAGES, openPath } from "./paths"

export const outside = { target: "_blank", rel: "noopener" } as const

function Look() {
  const [next, setNext] = useState(otherLook)
  const look = findLook(next)
  return (
    <IconButton
      label={t("shell.look.switch", { look: look?.name ?? next })}
      onClick={() => {
        syncLook(next)
        setNext(otherLook())
      }}
    >
      {look?.scheme === "dark" ? <Moon aria-hidden /> : <Sun aria-hidden />}
    </IconButton>
  )
}

const TITLES = {
  home: "member.home.title",
  messages: "appposts.mine.title",
  account: "member.account.title",
} as const

/** The window of an invited person: their apps, their account and nothing of the panel. */
export function MemberFrame({
  me,
  apps,
  at,
  unread,
  onOut,
  children,
}: {
  me: Me
  apps: readonly MyApp[]
  at: "home" | "messages" | "account"
  /** How many messages of apps were not read yet */
  unread: number
  onOut: () => void
  children: ReactNode
}) {
  const [menuOpen, setMenuOpen] = useState(false)
  const go = (path: string) => {
    setMenuOpen(false)
    navigate(path)
  }
  return (
    <div className="h-dvh min-h-0">
      <AppShell
        {...kitProps.appShell}
        menuOpen={menuOpen}
        onMenuOpenChange={setMenuOpen}
        sidebar={
          <Sidebar
            variant="quiet"
            onClick={followLink}
            header={
              <span className="px-2">
                <PopcanMark size={21} decorative />
              </span>
            }
            footer={
              <AccountMenu
                {...kitProps.accountMenu}
                name={me.name}
                server={window.location.host}
                items={[
                  {
                    id: "account",
                    label: t("member.account.title"),
                    icon: <CircleUserRound aria-hidden />,
                    onSelect: () => go(MY_ACCOUNT),
                  },
                  {
                    id: "out",
                    label: t("member.account.out"),
                    icon: <LogOut aria-hidden />,
                    separated: true,
                    onSelect: onOut,
                  },
                ]}
                action={<Look />}
              />
            }
          >
            <SourceList label={t("shell.nav.label")}>
              <SourceListGroup>
                <SourceListItem
                  size="nav"
                  icon={<House />}
                  label={t("member.home.title")}
                  href={MY_APPS}
                  selected={at === "home"}
                />
                <SourceListItem
                  size="nav"
                  icon={<Mail />}
                  label={t("appposts.mine.title")}
                  href={MY_MESSAGES}
                  selected={at === "messages"}
                  badge={
                    unread > 0 ? (
                      <CountBadge count={unread} label={t("appposts.mine.unread", { count: unread })} />
                    ) : undefined
                  }
                />
                {apps
                  .filter((a) => a.address !== "")
                  .map((a) => (
                    <SourceListItem
                      key={a.id}
                      size="nav"
                      icon={<AppMark title={a.title} small />}
                      label={a.title}
                      href={openPath(a.id)}
                      {...outside}
                      badge={
                        a.works ? undefined : (
                          <StatusDot status="off" label={t("member.app.stopped", { host: me.host })} />
                        )
                      }
                    />
                  ))}
              </SourceListGroup>
            </SourceList>
          </Sidebar>
        }
        header={<PageHeader {...kitProps.pageHeader} pageKey={at} title={t(TITLES[at])} />}
      >
        {children}
      </AppShell>
    </div>
  )
}
