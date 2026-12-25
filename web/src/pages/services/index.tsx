import { Empty, SettingsGroup, SettingsRow } from "@popcan/ui"
import { mcpServices } from "../../api/api.gen"
import { t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"

/** The owner's own services for other programs. */
export function Services() {
  const list = useQuery("mcp-services", () => mcpServices())
  return (
    <Loaded q={list}>
      {(services) =>
        services.length === 0 ? (
          <Empty title={t("settings.services.empty")} />
        ) : (
          <SettingsGroup>
            {services.map((x) => (
              <SettingsRow key={x.name} label={<bdi>{x.title}</bdi>} description={x.description}>
                <span className="text-sm text-muted-foreground">
                  {x.enabled ? t("settings.panel.link.state.on") : t("settings.option.off")}
                </span>
              </SettingsRow>
            ))}
          </SettingsGroup>
        )
      }
    </Loaded>
  )
}
