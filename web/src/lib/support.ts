const TOKEN = /^#t=[\w.~-]{1,4096}$/

export function supportUrl(
  siteUrl: string,
  amount: number,
  currency: string,
  frequency: "month" | "once",
  keepToken = false,
): string {
  const url = new URL(siteUrl)
  if (url.protocol !== "https:" || url.username || url.password) throw new Error("support site must be https")
  const hash = keepToken && TOKEN.test(url.hash) ? url.hash : ""
  url.search = new URLSearchParams({
    amount: String(Math.round(amount)),
    currency,
    period: frequency,
  }).toString()
  url.hash = hash
  return url.toString()
}
