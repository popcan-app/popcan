import type { WidgetBlockLabels, WidgetSize } from "@popcan/ui"
import { t } from "../i18n"
import { widgetProps } from "../i18n/kit-widgets.gen"

export const sizeLabels: Record<WidgetSize, string> = {
  s: t("ui.widgetLookMenu.sizeLabels.s"),
  m: t("ui.widgetLookMenu.sizeLabels.m"),
  l: t("ui.widgetLookMenu.sizeLabels.l"),
  w: t("ui.widgetLookMenu.sizeLabels.w"),
}

export const blockLabels: WidgetBlockLabels = {
  list: widgetProps.widgetList,
  chart: widgetProps.widgetChart,
  gallery: widgetProps.widgetGallery,
  updated: widgetProps.widgetUpdated.labels,
  wallet: widgetProps.walletFace,
  face: widgetProps.widgetFace.labels,
}
