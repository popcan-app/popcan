import { navigate } from "../../lib/router"

export const PEOPLE = "/settings/people"
export const INVITE = "/settings/people/invite"
export const personPath = (id: string): string => `/settings/people/one/${encodeURIComponent(id)}`
/** Who may open one app. */
export const appPeoplePath = (app: string): string => `/settings/people/app/${encodeURIComponent(app)}`

export const toPeople = () => navigate(PEOPLE)
