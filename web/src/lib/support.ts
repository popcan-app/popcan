export function supportUrl(siteUrl: string, amount: number, currency: string, frequency: "month" | "once"): string {
  const url = new URL(siteUrl)
  if (url.protocol !== "https:") throw new Error("support site must be https")
  url.search = new URLSearchParams({
    amount: String(Math.round(amount)),
    currency,
    period: frequency,
  }).toString()
  url.hash = ""
  return url.toString()
}
