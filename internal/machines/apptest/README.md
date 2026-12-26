# apptest

A main machine and one that runs server apps, in one process and over a real line of `internal/machines/remote` and `helper`, for tests of what lies between them. `New` starts it over a `helper.Apps`: `Fake` over the runtime of `runtest`, or a real engine. `Far` is the main machine's view, `Stop` and `Start` cut the helper and bring it back with its files.
