# errtext

Words of an error for whoever is outside the code: a program at a service, an agent, the owner. Errors begin with the name of their package, which helps in the server's log and nowhere else.

- `Of(err)` takes the name off the error and off every error it wraps, and `script error:` in front of what a script threw. `Plain(text)` does it where only the text is left, at its beginning.
- What a script said itself is never changed, even when it begins with a word that is a package too.
- `packages` is a closed list, so that a word like `card:` stays. `TestEveryPackageIsKnown` fails when an error begins with the name of a package that is missing there.

It is used where an error leaves: `toolbox.Message`, `api.Register`, the error of a run (`internal/runs`), the answers of services, views and test results. Logs keep the full error.
