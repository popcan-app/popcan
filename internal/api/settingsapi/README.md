# settingsapi

`GET /api/v1/settings`, `PUT` and `DELETE /api/v1/settings/{key}` over `internal/settings`. Secret values are never returned, only `isSet`. Unknown keys are 404, invalid values 422.
