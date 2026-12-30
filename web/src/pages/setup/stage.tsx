import { POPCAN_MARK_PATHS } from "@popcan/brand"
import { cn } from "@popcan/ui"
import {
  Bell,
  CalendarDays,
  Camera,
  Check,
  DatabaseBackup,
  Image,
  Languages,
  Link2Off,
  Lock,
  Mail,
  MapPin,
  MessageCircle,
  MousePointer2,
  Music,
  Newspaper,
  Phone,
  Power,
  Search,
  ShoppingBasket,
  Store,
  Volume2,
  type LucideIcon,
} from "lucide-react"
import type { ReactNode } from "react"
import { t } from "../../i18n"
import type { Profile } from "../../lib/a11y-profiles"
import { isListed, isStuck, type PhoneView, type StepId } from "./model"

export type Scene = StepId | "link" | "changed"

export interface StageState {
  fits: boolean
  name: string
  typed: number
  profiles: readonly Profile[]
  large: boolean
  google: boolean
  store: boolean
  agent: boolean
  ask: boolean
  traffic: boolean
  grants: boolean
  stash: boolean
  phone: PhoneView
  /** How much of Android has arrived, from 0 to 100 */
  percent: number
  finished: boolean
}

export const BLANK_STAGE: StageState = {
  fits: true,
  name: "",
  typed: 0,
  profiles: [],
  large: false,
  google: true,
  store: true,
  agent: true,
  ask: true,
  traffic: true,
  grants: true,
  stash: false,
  phone: "on",
  percent: 0,
  finished: true,
}

export const PAINT: Readonly<Record<Scene, string>> = {
  welcome: "bg-app-indigo text-app-ink",
  you: "bg-wallpaper-from text-app-ink",
  link: "bg-wallpaper-from text-app-ink",
  languages: "bg-app-sky text-app-ink",
  access: "bg-app-violet text-app-ink",
  services: "bg-app-emerald text-app-ink",
  changed: "bg-app-emerald text-app-ink",
  power: "bg-stage text-stage-foreground",
  backups: "bg-app-blue text-app-ink",
  agent: "bg-app-orange text-app-ink",
  allow: "bg-app-teal text-app-ink",
  stash: "bg-app-sky text-app-ink",
  done: "bg-app-yellow text-app-ink-dark",
}

const POSE: Readonly<Record<Scene, string>> = {
  welcome: "lg:translate-y-32 -rotate-8 lg:scale-106",
  you: "rotate-5",
  link: "-rotate-9",
  languages: "-rotate-5 lg:scale-104",
  access: "lg:scale-108",
  services: "lg:scale-104",
  changed: "lg:scale-104",
  power: "lg:translate-y-10",
  backups: "rotate-4 lg:scale-104",
  agent: "rotate-4 lg:scale-106",
  allow: "lg:translate-y-64 lg:scale-108",
  stash: "-rotate-4 lg:scale-104",
  done: "lg:scale-102",
}

/** Which part of the phone a narrow page shows. */
const STRIP: Readonly<Record<Scene, string>> = {
  welcome: "max-lg:-top-53",
  you: "max-lg:-top-22",
  link: "max-lg:-top-33",
  languages: "max-lg:-top-22",
  access: "max-lg:top-4",
  services: "max-lg:top-4",
  changed: "max-lg:top-4",
  power: "max-lg:-top-39",
  backups: "max-lg:-top-22",
  agent: "max-lg:top-4",
  allow: "max-lg:top-4",
  stash: "max-lg:-top-5",
  done: "max-lg:top-4",
}

const moves =
  "transition-[transform,translate,scale,rotate,opacity] duration-500 ease-out motion-reduce:transition-none"

function Mark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 100 100" className={className} fill="currentColor" fillRule="evenodd">
      <path d={POPCAN_MARK_PATHS.rim} />
      <path d={POPCAN_MARK_PATHS.opening} transform="matrix(0.8 0 0 0.8 10 -0.288)" />
      <path d={POPCAN_MARK_PATHS.tab} />
    </svg>
  )
}

const line = { fill: "none", stroke: "currentColor", strokeLinecap: "round", strokeLinejoin: "round" } as const

function Backdrop({ scene, s }: { scene: Scene; s: StageState }): ReactNode {
  const shape = cn("absolute overflow-visible opacity-20 max-lg:hidden", moves)
  switch (scene) {
    case "welcome":
      return (
        <Mark
          className={cn(shape, "-bottom-115 left-1/2 -ms-125 size-250 starting:-rotate-45", !s.fits && "-rotate-24")}
        />
      )
    case "you":
      return (
        <svg
          viewBox="0 0 400 200"
          className={cn(shape, "-bottom-10 -left-40 w-290", s.typed >= 10 ? "-rotate-28" : "-rotate-18")}
          {...line}
          strokeWidth="34"
        >
          <circle cx="90" cy="100" r="62" />
          <path d="M152 100H372M300 100V152M352 100V140" />
        </svg>
      )
    case "link":
      return (
        <svg
          viewBox="0 0 400 200"
          className={cn(shape, "top-1/2 left-1/2 -mt-70 -ml-140 w-280")}
          {...line}
          strokeWidth="30"
        >
          <path d="M150 52H92A48 48 0 0 0 92 148H150" />
          <path d="M250 52H308A48 48 0 0 1 308 148H250" />
        </svg>
      )
    case "access":
      return (
        <p
          className={cn(
            shape,
            "-bottom-24 -left-6 origin-bottom-left text-[38rem] leading-none font-bold tracking-tighter",
            s.large ? "scale-116" : "scale-92",
          )}
        >
          Aa
        </p>
      )
    case "services":
    case "changed":
      return (
        <svg viewBox="-400 -400 800 800" className={cn(shape, "inset-0 size-full")} {...line} strokeWidth="26">
          {[250, 340, 430, 520].map((r, i) => (
            <circle key={r} r={r} opacity={s.google ? 1 - i * 0.2 : 0.3} className={cn(moves, "starting:scale-50")} />
          ))}
        </svg>
      )
    case "power":
      return (
        <div
          className={cn(
            "absolute inset-0 origin-bottom transition-transform duration-500 motion-reduce:transition-none",
            isStuck(s.phone) ? "bg-app-slate" : "bg-app-emerald",
          )}
          style={{ transform: `scaleY(${s.phone === "on" ? 1 : s.percent / 100})` }}
        />
      )
    case "backups":
      return (
        <svg
          viewBox="-100 -100 200 200"
          className={cn(shape, "-top-16 left-1/2 -ms-130 size-260")}
          {...line}
          strokeWidth="9"
        >
          <path d="M-62 -30A70 70 0 1 1 -68 18" className={cn(moves, "starting:-rotate-90")} />
          <path d="M-66 -66V-28H-28M0 -34V4L26 22" />
        </svg>
      )
    case "agent":
      return (
        <svg
          viewBox="-100 -100 200 200"
          fill="currentColor"
          className={cn(shape, "-top-24 -left-24 size-250 starting:-rotate-45", !s.agent && "scale-60 -rotate-20")}
        >
          <path d="M0 -96C8 -34 34 -8 96 0C34 8 8 34 0 96C-8 34 -34 8 -96 0C-34 -8 -8 -34 0 -96Z" />
        </svg>
      )
    case "allow":
      return (
        <svg viewBox="-400 -260 800 520" className={cn(shape, "-top-8 left-1/2 -ms-90 w-180")}>
          {s.traffic ? (
            <path
              fill="currentColor"
              fillRule="evenodd"
              d="M-390 0C-250 -210 250 -210 390 0C250 210 -250 210 -390 0ZM0 -118A104 104 0 1 0 0 90A104 104 0 1 0 0 -118Z"
            />
          ) : (
            <path
              {...line}
              strokeWidth="30"
              d="M-370 0C-250 130 250 130 370 0M-236 84L-276 150M-84 116L-98 192M84 116L98 192M236 84L276 150"
            />
          )}
        </svg>
      )
    case "stash":
      return (
        <svg
          viewBox="-100 -100 200 200"
          fill="currentColor"
          className={cn(shape, "-top-16 left-1/2 -ms-130 size-260 starting:-rotate-45", s.stash && "rotate-90")}
        >
          <path
            fillRule="evenodd"
            d="M0 -98A98 98 0 1 0 0 98A98 98 0 1 0 0 -98ZM0 -84A84 84 0 1 1 0 84A84 84 0 1 1 0 -84Z"
          />
          {Array.from({ length: 24 }, (_, i) => (
            <rect
              key={i}
              x="-1.6"
              y="-76"
              width="3.2"
              height={i % 3 ? 9 : 17}
              rx="1.6"
              transform={`rotate(${i * 15})`}
            />
          ))}
        </svg>
      )
    default:
      return s.finished ? <Mark className={cn(shape, "-right-60 -bottom-60 size-250 starting:rotate-45")} /> : null
  }
}

const APPS: readonly (readonly [LucideIcon, string])[] = [
  [Phone, "bg-app-green"],
  [MessageCircle, "bg-app-blue"],
  [Mail, "bg-app-red"],
  [Camera, "bg-app-charcoal"],
  [Image, "bg-app-gold"],
  [CalendarDays, "bg-app-teal"],
  [Music, "bg-app-pink"],
  [MapPin, "bg-app-purple"],
]

const center = "absolute inset-0 grid place-items-center"

function HomeScreen({ s, banner = false, children }: { s: StageState; banner?: boolean; children?: ReactNode }) {
  return (
    <div className="absolute inset-0 bg-wallpaper-from px-5 pt-16 text-app-ink">
      <div
        className={cn(
          "absolute inset-x-3 top-12 flex items-center gap-3 rounded-3xl bg-paper p-3.5 text-paper-foreground",
          moves,
          banner ? "translate-y-0 starting:-translate-y-55" : "-translate-y-55",
        )}
      >
        <span className="grid size-11 shrink-0 place-items-center rounded-2xl bg-app-emerald text-app-ink">
          <ShoppingBasket className="size-6" />
        </span>
        <span className="min-w-0">
          <b className="block text-base font-semibold">{t("setup.stage.order")}</b>
          <span className="text-xs">{t("setup.stage.shop")}</span>
        </span>
      </div>
      <div className={cn("grid grid-cols-4 gap-x-3 gap-y-5", moves, banner ? "translate-y-24" : "translate-y-8")}>
        {APPS.map(([Icon, paint]) => (
          <span key={paint} className={cn("grid size-14 place-items-center rounded-2xl", paint)}>
            <Icon className="size-7" />
          </span>
        ))}
        <span
          className={cn(
            "grid size-14 place-items-center rounded-2xl bg-app-emerald",
            moves,
            s.store ? "scale-100 starting:scale-0" : "scale-0",
          )}
        >
          <Store className="size-7" />
        </span>
      </div>
      {children}
    </div>
  )
}

const TALKS = ["setup.stage.first", "setup.stage.second", "setup.stage.third"] as const

function AccessScreen({ s }: { s: StageState }) {
  const text = s.profiles.includes("screenReader")
  const voice = s.profiles.includes("voice")
  return (
    <div className="absolute inset-0 bg-stage px-4 pt-13 text-stage-foreground">
      <p className="flex h-10 items-center justify-between gap-2 rounded-full bg-app-charcoal ps-4 pe-1.5 text-xs font-medium text-app-ink">
        {t("setup.stage.services")}
        <span className={cn("rounded-full px-3 py-1.5", isListed(s.profiles) ? "bg-app-violet" : "bg-app-slate")}>
          {isListed(s.profiles) ? "Popcan" : t("setup.stage.none")}
        </span>
      </p>
      <p className="mt-5 text-2xl font-semibold tracking-tight">{t("setup.stage.messages")}</p>
      <ul className="mt-3 grid gap-2">
        {TALKS.map((key, i) => (
          <li
            key={key}
            className={cn(
              "flex min-h-16 items-center gap-2 rounded-2xl px-4 py-3 text-app-ink",
              text ? "inset-ring-2 inset-ring-app-yellow" : "bg-app-charcoal",
              s.large ? "text-xl" : "text-base",
            )}
          >
            <span className="min-w-0 flex-1">{t(key)}</span>
            {voice ? (
              <span className="grid size-8 shrink-0 place-items-center rounded-full bg-app-yellow text-md font-bold text-app-ink-dark starting:scale-0">
                {i + 1}
              </span>
            ) : null}
          </li>
        ))}
      </ul>
      {text || voice ? (
        <p className="absolute inset-x-3 bottom-6 flex items-center gap-3 rounded-3xl bg-app-violet p-4 text-title font-semibold text-app-ink">
          <Volume2 className="size-6.5 shrink-0" />
          {t(text ? "setup.stage.first" : "setup.stage.tap")}
        </p>
      ) : null}
    </div>
  )
}

function LockScreen({ s }: { s: StageState }) {
  return (
    <div className="absolute inset-0 bg-wallpaper-via px-6 pt-28 text-center text-app-ink">
      <p className="text-2xl font-semibold [overflow-wrap:anywhere]">
        {t("setup.stage.hi", { name: s.name.trim() || t("setup.stage.owner") })}
      </p>
      <div className="mx-auto mt-16 grid w-42 grid-cols-5 gap-3.5">
        {Array.from({ length: 10 }, (_, i) => (
          <i
            key={i}
            className={cn("size-5 rounded-full bg-current", moves, i < s.typed ? "scale-100" : "scale-75 opacity-30")}
          />
        ))}
      </div>
      <span
        className={cn(
          "mx-auto mt-14 grid size-20 place-items-center rounded-full bg-app-ink text-wallpaper-from",
          moves,
          s.typed >= 10 ? "scale-100" : "scale-0",
        )}
      >
        <Check className="size-10" strokeWidth={3} />
      </span>
    </div>
  )
}

function AgentScreen({ s }: { s: StageState }) {
  return (
    <div className="absolute inset-0 bg-paper px-4 pt-14 text-paper-foreground">
      <p className="px-1 text-2xl font-semibold tracking-tight">{t("setup.stage.mail")}</p>
      <div className="mt-3 grid gap-2.5">
        {["bg-app-teal", "bg-app-pink", "bg-app-gold", "bg-app-slate"].map((paint) => (
          <div key={paint} className={cn("grid gap-2 rounded-2xl p-4 text-app-ink", paint)}>
            <i className="h-2.5 w-1/2 rounded-full bg-current" />
            <i className="h-2 w-4/5 rounded-full bg-current opacity-50" />
          </div>
        ))}
      </div>
      <MousePointer2
        className={cn(
          "absolute top-30 left-50 size-13 fill-app-orange text-app-ink duration-1000",
          moves,
          s.agent ? "starting:-translate-x-36 starting:translate-y-96" : "opacity-0",
        )}
      />
      <div
        className={cn(
          "absolute inset-x-3 bottom-4 rounded-3xl bg-app-orange p-4 text-app-ink",
          moves,
          s.agent ? "translate-y-0 starting:translate-y-50" : "translate-y-50",
        )}
      >
        <p className="text-md font-semibold">{t("setup.stage.task")}</p>
        <p className="text-sm">{t("setup.stage.reading")}</p>
      </div>
    </div>
  )
}

function Card({ icon: Icon, title, text }: { icon: LucideIcon; title: string; text?: string }) {
  return (
    <div className={cn("rounded-3xl bg-paper p-4 text-paper-foreground starting:translate-x-80", moves)}>
      <p className="flex items-center gap-2 text-title font-semibold">
        <Icon className="size-5 shrink-0" />
        {title}
      </p>
      {text ? <p className="mt-0.5 text-sm">{text}</p> : null}
    </div>
  )
}

function AllowScreen({ s }: { s: StageState }) {
  return (
    <div className="absolute inset-0 grid content-start gap-2.5 bg-wallpaper-from px-3 pt-14">
      {s.agent ? (
        <Card
          key={s.ask ? "ask" : "own"}
          icon={s.ask ? Bell : Check}
          title={t(s.ask ? "setup.stage.send" : "setup.stage.sent")}
          text={t("setup.stage.to")}
        />
      ) : null}
      {s.traffic ? (
        <Card key="read" icon={Search} title={t("setup.stage.read")} text={t("setup.stage.total")} />
      ) : (
        <Card key="closed" icon={Lock} title={t("setup.stage.closed")} />
      )}
      <Card
        key={s.grants ? "granted" : "wants"}
        icon={s.grants ? Check : MapPin}
        title={t(s.grants ? "setup.stage.granted" : "setup.stage.wants")}
      />
      <Card icon={Newspaper} title="popcan.app" />
    </div>
  )
}

function StashScreen({ s }: { s: StageState }) {
  const row = (label: string, value: string) => (
    <div
      className={cn(
        "rounded-2xl p-4 transition-colors duration-300 motion-reduce:transition-none",
        s.stash ? "bg-paper text-paper-foreground" : "bg-app-indigo",
      )}
    >
      <p className="text-xs">{label}</p>
      <p className={cn("h-6 text-md font-semibold", moves, !s.stash && "-translate-x-3 opacity-0")}>{value}</p>
    </div>
  )
  return (
    <div className="absolute inset-0 bg-wallpaper-from px-5 pt-20 text-app-ink">
      <p className="text-3xl font-semibold tracking-tight">{t("setup.stage.signIn")}</p>
      <div className="mt-6 grid gap-3">
        {row(t("setup.stage.login"), "agent-test")}
        {row(t("setup.stage.password"), "••••••••••")}
      </div>
      <p className="mt-5 flex items-center gap-2 text-title font-medium">
        {s.stash ? <Check className="size-4.5" strokeWidth={3} /> : null}
        {t(s.stash ? "setup.stage.filled" : "setup.stage.waiting")}
      </p>
    </div>
  )
}

function BootScreen({ s }: { s: StageState }) {
  if (s.phone === "on") return <HomeScreen s={s} />
  const level =
    isStuck(s.phone) || s.phone === "off" ? 0 : s.phone === "starting" || s.phone === "waking" ? 100 : s.percent
  return (
    <div className={cn(center, "bg-bezel text-app-ink")}>
      <div className="relative size-40">
        <Mark className="absolute inset-0 size-full opacity-20" />
        <div
          className="absolute inset-0 transition-[clip-path] duration-500 motion-reduce:transition-none"
          style={{ clipPath: `inset(${100 - level}% 0 0 0)` }}
        >
          <Mark className="size-full" />
        </div>
      </div>
    </div>
  )
}

const Dark = () => (
  <div className={cn(center, "bg-bezel text-app-slate")}>
    <Power className="size-28" />
  </div>
)

function Screen({ scene, s }: { scene: Scene; s: StageState }): ReactNode {
  switch (scene) {
    case "welcome":
      return (
        <div className={cn(center, "bg-wallpaper-from text-app-ink")}>
          <Mark className={cn("size-32", moves, "starting:scale-50", !s.fits && "opacity-30")} />
        </div>
      )
    case "link":
      return (
        <div className={cn(center, "bg-wallpaper-via text-app-ink")}>
          <Link2Off className="size-26" strokeWidth={1.6} />
        </div>
      )
    case "you":
      return <LockScreen s={s} />
    case "languages":
      return (
        <div className={cn(center, "bg-wallpaper-from text-app-ink")}>
          <Languages className={cn("size-32", moves, "starting:scale-50")} strokeWidth={1.4} />
        </div>
      )
    case "access":
      return <AccessScreen s={s} />
    case "services":
      return <HomeScreen s={s} banner={s.google} />
    case "changed":
      return s.phone === "off" ? <Dark /> : <HomeScreen s={s} banner={s.google} />
    case "power":
      return <BootScreen s={s} />
    case "backups":
      return (
        <div className={cn(center, "bg-wallpaper-from text-app-ink")}>
          <DatabaseBackup className={cn("size-32", moves, "starting:scale-50")} strokeWidth={1.4} />
        </div>
      )
    case "agent":
      return <AgentScreen s={s} />
    case "allow":
      return <AllowScreen s={s} />
    case "stash":
      return <StashScreen s={s} />
    default:
      return s.phone === "on" ? (
        <HomeScreen s={s}>
          {s.finished ? (
            <span
              className={cn(
                "absolute bottom-16 left-1/2 -ms-16 grid size-32 place-items-center rounded-full bg-app-yellow text-app-ink-dark starting:scale-0",
                moves,
              )}
            >
              <Check className="size-17" strokeWidth={3} />
            </span>
          ) : null}
        </HomeScreen>
      ) : (
        <Dark />
      )
  }
}

function badgeKey(view: PhoneView) {
  if (view === "on" || view === "off") return `setup.badge.${view}` as const
  if (isStuck(view)) return "setup.badge.failed"
  return view === "getting" || view === "slow" ? "setup.badge.getting" : "setup.badge.starting"
}

/** The picture beside a question. It shows what the answers do and says nothing the words do not. */
export function Stage({ scene, s, badge = false }: { scene: Scene; s: StageState; badge?: boolean }) {
  return (
    <div
      aria-hidden
      dir="ltr"
      className={cn(
        "absolute inset-0 isolate overflow-hidden transition-colors duration-500 motion-reduce:transition-none lg:inset-3 lg:left-0 lg:rounded-3xl",
        PAINT[scene],
      )}
    >
      <Backdrop key={scene} scene={scene} s={s} />
      <div
        className={cn(
          "absolute left-1/2 -translate-x-1/2 max-lg:origin-top max-lg:scale-62 lg:top-1/2 lg:-translate-y-1/2",
          STRIP[scene],
        )}
      >
        <div
          className={cn(
            "relative h-[43rem] w-84 rounded-[3.5rem] bg-bezel p-3 outline-2 outline-app-slate starting:translate-y-[56rem] starting:-rotate-20",
            moves,
            POSE[scene],
          )}
        >
          <div className="relative size-full overflow-hidden rounded-[2.8rem] bg-bezel">
            <div key={scene} className={cn("absolute inset-0 starting:opacity-0", moves)}>
              <Screen scene={scene} s={s} />
            </div>
            <i className="absolute top-3 left-1/2 z-10 -ms-3 size-6 rounded-full bg-bezel" />
          </div>
        </div>
      </div>
      {badge ? (
        <p className="absolute end-9 top-9 flex items-center gap-2 rounded-full bg-bezel px-3.5 py-2 text-sm font-medium text-app-ink max-lg:end-3 max-lg:top-3 max-lg:py-1.5">
          <i
            className={cn(
              "size-2 rounded-full",
              isStuck(s.phone) ? "bg-app-pink" : s.phone === "on" ? "bg-ok" : "bg-app-yellow",
            )}
          />
          {t(badgeKey(s.phone))}
        </p>
      ) : null}
    </div>
  )
}
