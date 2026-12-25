/** The namespaces the panel shows before a page has loaded. The words of all others come with the first page. */
export const START_NAMESPACES: readonly string[] = [
  "a11y",
  "agentp",
  "agreements",
  "app",
  "apps",
  "auth",
  "callcard",
  "callsp",
  "commands",
  "common",
  "inbox",
  "requests",
  "settings",
  "setup",
  "shell",
  "skillsp",
  "ui",
  "usage",
]

export const isStartKey = (key: string): boolean => START_NAMESPACES.includes(key.slice(0, key.indexOf(".")))
