# settingsapi

`GET /api/v1/settings`, `PUT` and `DELETE /api/v1/settings/{key}` over `internal/settings`. Secret values are never returned, only `isSet`. Unknown keys are 404, invalid values 422.

Settings marked `owner` (the agent's consent, its extra scopes, its API key and base URL, the HTTP lists and the sandbox switch) change only for the owner; an API token with `settings.write` gets 403, so no token can widen what agents may do.
