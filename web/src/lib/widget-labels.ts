import type { WidgetBlockLabels, WidgetSize } from "@popcan/ui"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"

export const sizeLabels: Record<WidgetSize, string> = {
  s: t("ui.widgetLookMenu.sizeLabels.s"),
  m: t("ui.widgetLookMenu.sizeLabels.m"),
  l: t("ui.widgetLookMenu.sizeLabels.l"),
  w: t("ui.widgetLookMenu.sizeLabels.w"),
}

export const blockLabels: WidgetBlockLabels = {
  list: kitProps.widgetList,
  chart: kitProps.widgetChart,
  gallery: kitProps.widgetGallery,
  updated: kitProps.widgetUpdated.labels,
  wallet: kitProps.walletFace,
}
