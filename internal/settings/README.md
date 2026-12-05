# settings

Every server setting the owner edits in the panel: a closed list of typed definitions (`Builtin`), stored in the `settings` table, read through a cache. Unknown keys and invalid values are refused (`ErrUnknown`, `ErrInvalid`). Unset keys read as their default. `Subscribe` callbacks run synchronously after a successful `Set`, in subscription order. Secret settings (`Secret: true`) are never returned by the API; only whether they are set.
