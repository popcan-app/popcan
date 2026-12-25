import { CodeBlock, SettingsSelect, Tabs, TabsContent, TabsList, TabsTrigger } from "@popcan/ui"
import { useState } from "react"
import { addressGet, type AddressAddressNow } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import type { BodyProps } from "../settings/body"
import { settingsPath } from "../settings/map"
import { nameOf, placeOf } from "./address-model"
import { Act, PageHead, Section, Text, Unread, useCopied } from "./bits"
import { serverOf } from "./failures"

const caddy = (panel: string, pages: string, at: string, port: number) => `${panel} {
	reverse_proxy ${at}:${port}
}

${pages} {
	reverse_proxy ${at}:${port + 1}
}`

const nginx = (host: string, at: string, port: number) => `server {
	listen 443 ssl;
	server_name ${host};
	ssl_certificate     /etc/ssl/${host}/fullchain.pem;
	ssl_certificate_key /etc/ssl/${host}/privkey.pem;

	client_max_body_size 0;

	location / {
		proxy_pass http://${at}:${port};
		proxy_http_version 1.1;
		proxy_set_header Host $http_host;
		proxy_set_header Upgrade $http_upgrade;
		proxy_set_header Connection $connection_upgrade;
		proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
		proxy_set_header X-Forwarded-Proto $scheme;
		proxy_buffering off;
		proxy_request_buffering off;
		proxy_read_timeout 1h;
	}
}`

const upgrade = `map $http_upgrade $connection_upgrade {
	default upgrade;
	''      close;
}`

const cloudflared = (panel: string, pages: string, at: string, port: number) => `tunnel: <tunnel id>
credentials-file: /etc/cloudflared/<tunnel id>.json
ingress:
  - hostname: ${panel}
    service: http://${at}:${port}
  - hostname: ${pages}
    service: http://${at}:${port + 1}
  - service: http_status:404`

const TABS = ["caddy", "nginx", "tunnel", "else"] as const
const MUST = ["tls", "name", "live", "who"] as const

function Block({ title, code }: { title: string; code: string }) {
  const [copied, setCopied] = useCopied()
  return (
    <CodeBlock
      {...kitProps.codeBlock}
      title={title}
      label={title}
      code={code}
      maxHeight="lg"
      copied={copied === code}
      copyLabel={t("settings.address.guide.copy", { what: title })}
      onCopy={setCopied}
      className="max-md:[&_button]:min-h-11 max-md:[&_button]:min-w-11"
    />
  )
}

function Body({ s, now }: { s: Settings; now: AddressAddressNow }) {
  const local = placeOf(now)
  const self = local.kind === "self"
  const [place, setPlace] = useState(self ? "same" : "other")
  const known = nameOf(s.get("server.origin"))
  const knownPages = nameOf(s.get("server.pagesOrigin"))
  const panel = known ?? "popcan.example.com"
  const pages = knownPages ?? "pages.example.com"
  const at = place === "same" ? "127.0.0.1" : serverOf(local)
  const { port } = local
  const tabs = {
    caddy: "Caddy",
    nginx: "nginx",
    tunnel: t("settings.address.guide.tab.tunnel"),
    else: t("settings.address.guide.tab.else"),
  }
  const names = !known
    ? t("settings.address.guide.yours")
    : knownPages
      ? ""
      : t("settings.address.guide.yoursPages", { pages })
  return (
    <>
      <PageHead
        title={t("settings.map.addressGuide.label")}
        text={[
          t("settings.address.guide.text", { panel, pages, port: String(port), pagesPort: String(port + 1) }),
          names,
        ]
          .filter(Boolean)
          .join(" ")}
      />
      <div className="grid gap-2 border-y border-border py-2.5">
        <div className="flex min-h-9 min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-2">
          <span className="text-base">{t("settings.address.guide.place.line")}</span>
          <SettingsSelect
            label={t("settings.address.guide.place.label")}
            value={place}
            onValueChange={setPlace}
            className="max-md:min-h-11"
            options={[
              { value: "other", label: t("settings.address.guide.place.other"), disabled: self },
              { value: "same", label: t("settings.address.guide.place.same") },
            ]}
          />
        </div>
        {place === "same" ? (
          <Text className="text-sm">
            {t("settings.address.guide.place.container")} {self ? t("settings.address.guide.place.self") : null}
          </Text>
        ) : local.url ? null : (
          <Text className="text-sm">{t("settings.address.guide.ip", { ip: at })}</Text>
        )}
      </div>
      <Tabs defaultValue="caddy" className="gap-5">
        <TabsList aria-label={t("settings.address.guide.which")}>
          {TABS.map((id) => (
            <TabsTrigger key={id} value={id} className="max-md:min-h-11">
              {tabs[id]}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="caddy" className="grid min-w-0 gap-4">
          <Text>{t("settings.address.guide.caddy")}</Text>
          <Block title="Caddyfile" code={caddy(panel, pages, at, port)} />
        </TabsContent>
        <TabsContent value="nginx" className="grid min-w-0 gap-4">
          <Text>{t("settings.address.guide.nginx")}</Text>
          <Block title={t("settings.address.guide.live")} code={upgrade} />
          <Block title={panel} code={nginx(panel, at, port)} />
          <Block title={pages} code={nginx(pages, at, port + 1)} />
        </TabsContent>
        <TabsContent value="tunnel" className="grid min-w-0 gap-4">
          <Text>{t("settings.address.guide.tunnel.line")}</Text>
          <Block title="config.yml" code={cloudflared(panel, pages, at, port)} />
          <Text>{t("settings.address.guide.tunnel.host")}</Text>
          <Text>{t("settings.address.guide.tunnel.login")}</Text>
        </TabsContent>
        <TabsContent value="else">
          <Text>{t("settings.address.guide.else")}</Text>
        </TabsContent>
      </Tabs>
      <Section title={t("settings.address.guide.must.line")}>
        <ul className="grid divide-y divide-border border-y border-border text-base">
          {MUST.map((id) => (
            <li key={id} className="grid gap-x-4 gap-y-0.5 py-3 md:grid-cols-[14rem_minmax(0,1fr)]">
              <span className="font-medium">{t(`settings.address.guide.must.${id}`)}</span>
              <span className="text-muted-foreground">{t(`settings.address.guide.must.${id}Text`)}</span>
            </li>
          ))}
        </ul>
        {place === "other" ? <Text className="pt-2 text-sm">{t("settings.address.guide.last")}</Text> : null}
      </Section>
      <Act variant="neutral" className="justify-self-start" onClick={() => navigate(settingsPath("address/own"))}>
        {t("settings.address.guide.done")}
      </Act>
    </>
  )
}

export function Guide({ s }: BodyProps) {
  const q = useQuery("address", () => addressGet())
  return (
    <div className="grid min-w-0 gap-9">{s.ready && q.data ? <Body s={s} now={q.data} /> : <Unread of={[q]} />}</div>
  )
}
