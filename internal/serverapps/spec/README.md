# spec

What a server app is after its file was read. Later parts see this and never the file.

- `Plan` holds every value that is needed to run the app, with the defaults written out: services, the order to start them, folders with their owner, configs, secrets as references, the way to the internet, the page, the first login and the copies.
- `Encode` writes equal plans as equal bytes, `Hash` is the SHA-256 of them. A plan holds no line numbers, so a comment in the file changes nothing. It holds what the file says in clear text, and `stash:<app>/<name>` where a value lies in the Stash.
- `Decode` takes only the very bytes `Encode` writes, up to 4 MiB, and answers `ErrPlan` without a reason. A field that is new in `Plan` or below is `omitzero`: a plan that was stored before keeps its bytes and its hash (`testdata/plan.stored`).
- `Check` says whether a machine may run a plan, whoever sends it: digests, limits, names, paths and targets once more.
- `Plan.Wishes` is what the owner has to say yes to. `all-shared` is the wish for all shared folders at once, `shared-folder` for one. It is worked out from the plan, so it cannot disagree with it.
- `Connect` are the services of other apps this one talks to, each a wish (`other-app`) and a change that is `more`.
- `Line` is what became of a line of the file that is not simply used: `refused`, `asks`, `dropped` or `said`, with file, line, column, path, a code and the name it is about. There is no sentence in it. `Detail` is text of the file, cleaned and cut to 200 characters, never the value of a variable, except in a question about a folder.
- `other-app-missing` comes from there too: it is said, and refuses nothing.
- `no-image` comes from `internal/serverapps`, which asks the registry: an image or tag that does not exist. It stands at the first line of the file.
- `place-kept` comes from there as well: an image keeps something at a place the file does not name (`Service.Keeps`), and Popcan gives it a folder. It is said, and when the registry does not answer it is not: the machine looks into the image itself.
- `Plan.Ways` is what the app reaches of Popcan at `PopcanHost`, one entry of the table `ways` in `ways.go` for each service. A plan that uses none gets nothing of it.
- `OneSignIn` and `Settings` are the sign-in with Popcan and the first settings of the app, as steps. A kept plan never has `Use`: `WithSignIn` makes the plan for the containers, so the hash does not depend on the server. `SignInFaults` are the rules both keep, for the reader and for `Check`, and `RecipeWords` the words that the sign-in of the pack has to keep for their steps. The first sign-in and another way of it are `more` in `Diff`, a variable of `Set` weighs like any, a change of the steps in an app that sends a secret of the file like a variable, a program that is new or started in another way like another command, and the rest is `same`.
- `Messages` and `Mail` say how the app is set up to write to Popcan, each a list of `Sending`. A kept plan never has `Opens`: `WithWays` makes the plan for the containers, so neither the hash nor the place of the app depends on them. `Step.Unless` is allowed in `do` of a `Sending` alone.
- `Parts` are all parts of the app with their services, also those that are off, whose services are in no other place of the plan. `PartsLacking` names the ones that are on without any of what they need: such a plan is shown and never applied.
- `Pages` are the pages beside the main one. `PageKey` is the one name of a page, `app` or `app/service`, and `PageOf` the way back.
- `SecretWords` are the secrets whose values the steps send. No report, log or error may show one.
- `HiddenApp` names an app Popcan runs for itself. `PopcansOwn` names are refused for every other app.
- `Unanswered` are the names of the variables the owner still has to give a value for. There is no plan before.
- `placeholder` asks too: a value of the file that is only an example. An empty answer under its name is an answer. `sample-value`, `address-here` are said, `address-elsewhere` and `hidden-character` refuse.

## Fields that need a word

| Field                                                        | Meaning                                                                                                    |
| ------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------- |
| `Service.Command`, `Service.Entrypoint`                      | `null` is the one of the image, and so is an empty command; an empty entrypoint is none, as Docker has it  |
| `Text`                                                       | A string in JSON, or a list of parts when a secret is in it                                                |
| `Part.Address`                                               | The address at which the app itself opens, `whole` or only its `host`. The runtime writes it (`run.Slot`)  |
| `Part.Given`                                                 | The name of a value Popcan gives, as `PopcanS3Key`. It is handled as a secret (`run.Slot.Given`)           |
| `Plan.First`                                                 | `signup`: whoever signs up first owns the app. `none`: it has no accounts. Never beside `Admin`            |
| `Plan.Wanted`                                                | Folders inside shared ones that have to be there                                                           |
| `Setting.At`, `Setting.With`                                 | The service whose page is asked, empty for the main one, and parts that have to be on                      |
| `Web.Secure`                                                 | The page works only over https or at localhost                                                             |
| `Web.Unforwarded`                                            | The app refuses the heads of a proxy; `forwarded: false` in the file                                       |
| `Limits.Reserved`                                            | What the file reserves, only where the limit was made from it. `Plan.Memory` counts with it                |
| `Limits.Soft`                                                | Where the kernel takes memory back (`memory.high`). No line of a file sets it                              |
| `Plan.Storage`                                               | Files that can go into buckets. `Set` holds once `Use` is true                                             |
| `Service.Names`                                              | More names in the app's network                                                                            |
| `Folder.User`                                                | The owner by the file. Empty: the user of the image of the service `From`                                  |
| `Folder.Name`, `Mount.Name`                                  | A path below the app's own folder, or below the shared ones, never with `..`. `.` is the whole             |
| `Limits.MemoryAndSwap`                                       | Always equal to `Memory`: no swap                                                                          |
| `Limits.MemoryFrom`                                          | `limit` and `hint` come from the file, `default` is 2 GiB                                                  |
| `Limits.MilliCPU`, `SharedMemory`, `OpenFiles`, `Mount.Size` | 0 is what the engine does by itself                                                                        |
| `Health`                                                     | `null` is the check of the image as it is; without `Test` it is that check with other times; `Off` is none |
| `Order`                                                      | Every service after those it needs                                                                         |
| `Port`                                                       | A port that exists inside. None is opened on the machine                                                   |

## Folders may hold links

A path here never climbs, but a folder is written by the app, and the app may leave a link in it. When `data` is mounted and `data/sub` is mounted too, now or in the next version of the file, `data/sub` can be a link to the folder of another app. Whoever makes, mounts, measures or copies a folder has to walk to it without following links.

## Differences

`Diff` compares two plans by meaning. Each `Change` is `same`, `less`, `more` or `risk`, and `NeedsOwner` is true when one is `more` or `risk`. More is: another source of an image, a new service from one, a new shared folder or write instead of read, a connection to another app, a larger limit, a protection taken away, the internet, the page outside, the app's own sign-in, a path without sign-in, or another page behind either of these two. A service that comes with a part that was off is `more` too, wherever its image is from; the part itself, a page and a folder inside a shared one are `same`. A changed variable is named without its value. The one `risk` is `database-version`: another main version of a database Popcan knows by its image (`DatabaseKind`) and that has data of its own.

Once the plan that runs has a password, a shared folder, a folder of its own or a connection to another app, whatever steers the program is `more` too: its command, entrypoint and working folder, variables, configs, mounts, health test, extra hosts, names, and a new service even from the same source. Without that, whoever may write a file could have the app hand over what is in it. Losing the last of these is `more` too, or two changes in a row would do the same. The tag, the user and the port of the page stay `same`: the program is still the one of that source.
