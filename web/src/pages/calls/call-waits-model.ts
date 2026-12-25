/** Whether the server takes this as a code somebody heard: 3 to 12 letters and digits. */
export function goodCode(typed: string): boolean {
  return /^[0-9A-Za-z]{3,12}$/.test(typed.replaceAll(/[ -]/g, ""))
}
