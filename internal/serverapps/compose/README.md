# compose

A strict reader of compose files for server apps: `Read(files, vars)` answers a `spec.Plan` and what became of the lines that are not simply used. It is pure.

- **Every line is used, dropped with a reason or refused.** A line nobody has decided about is refused as `unknown-line`, so a new feature of compose lets nothing in by itself.
- One refused line, and the plan is empty. So it is while `spec.Unanswered` names a variable without a value.
- Every answer has the line and column in `compose.yaml` or `compose.override.yaml`, and a code of `spec`. There are no sentences here.
- The same files give the same plan and the same lines in the same order.

`testdata/cases` holds one file per rule with what comes out of it; `go test ./internal/serverapps/compose -update` writes the answers again.

## Rules worth knowing

- **Network:** each app has one of its own. `networks`, `network_mode: bridge` and published ports are dropped, `container_name`, `hostname` and aliases become names in it. The network of the machine and of another container are refused. A name for `host-gateway` is dropped as `host-gateway`: the app starts and does not reach the machine.
- **Rights:** `privileged`, `devices`, `cap_add`, graphics cards, `pid`, `ipc`, `sysctls` and the like are refused. So is the socket of an engine, by any path.
- **Folders:** `/DATA/AppData/<app>/x`, `./x` and a named volume are the app's own folder `x`; two of these forms for one name are refused. A name that begins with the folder `.popcan` is refused: what only the image declares lies there. `/DATA/AppData/<other>/x` is an own folder `<other>/x`, never the one of the other app. Everything else below `/DATA` is a shared folder and asks; `/DATA` itself is all of them at once and asks as `all-shared`. `/etc/localtime` and `/etc/timezone` are dropped and `TZ` is set. Any other path of the machine is refused, and so is `..`.
- **Memory:** the limit of the file; else twice its reservation, 2 GiB at least; else 2 GiB, since hardly any file names one and a database dies below it. When Popcan asks whether an app fits, a limit made from a reservation counts as the reservation, 512 MiB at least, and a guessed one as 512 MiB (`Plan.Memory`); the limit of all apps together keeps the machine and the phone safe. Swap is never added.
- **Variables:** `$NAME`, `${NAME}`, `${NAME-x}`, `${NAME:-x}` and `$$`, with `AppID`, `TZ`, `PUID`, `PGID` and the names under `x-popcan.secrets`. An unknown one without a default asks as `unknown-variable` with its name, and `Vars.Answers` takes what the owner gave. Until then a refusal that the value could still mend is held back, every other one is there at once. An answer is text and never looked up again, it goes through every rule, and it stands in the plan in clear text: a password belongs under `x-popcan.secrets`. It replaces neither one of the four names nor a secret. A line that is refused, dropped or said shows the variable, a question about a folder shows the folder. A secret may stand in `environment`, `command`, `entrypoint`, `healthcheck.test` and the content of a config, and nowhere else. An app can name only its own.
- **The app's own address:** `$PopcanAddress` is scheme, host and port without a slash at the end, `$PopcanHost` the host alone. They may stand where a secret may, and an app without a page cannot use them (`no-page`); elsewhere they are refused as `address-elsewhere`. In `compose.yaml` the address is also found by one rule: a variable whose name has `URL`, `ORIGIN` or `DOMAIN` in it and whose whole value is an http address of `localhost`, `127.0.0.1`, `0.0.0.0` or `<IP>` at the port of the page, the published one or, in the service of the page, the inner one. What follows the port stays. Another `<IP>` in such a variable becomes the host. `address-here` names the variable. A name with `INTERNAL` in it is left alone, since the app then means itself.
- **Values to replace:** a variable of `compose.yaml` with `<...>` in it asks as `placeholder` with its name, and the answer takes the place of the whole value, also an empty one. `Name <mail@example.com>` is no such value. One like `changeme` stays and is said as `sample-value`. What the owner gave and what stands in the override is taken as it is: that is how a file keeps `http://localhost:3000`.
- **Characters nobody sees** (`textcap.Hidden`) are refused as `hidden-character`, also in a comment. In the block `x-casaos` they are left out first: `Visible` does that, and whoever keeps a file keeps what it answers, so a file from a catalogue may have another checksum afterwards.
- **Profiles:** a service under `profiles` is left out, as docker compose does, and dropped as `only-on-request` with its name. Nothing else it says is looked at, no value is asked for it, and it cannot refuse the app. The override counts too. A service that needs it, or an app with no other service, is refused.
- **Restart** is what the file says, and no is what it says without the line. The service of the page then gets the line `no-restart`.
- **`env_file`** names files below `./files` that are read here: `NAME=value`, notes with `#`, `export`, quotes over several lines, and `format: raw`. Their variables stand below those of `environment`, the later file comes first, and they go through the same rules as if they stood in `compose.yaml`, with their own file and line. `required: false` drops a file that is not there. The file is part of the plan like any own file in use.
- **`file` of `configs` and `secrets`** is a file below `./files`, mounted read-only. A secret goes to `/run/secrets/<name>`. A file with a value that looks like a password, or a secret into which `fill` puts none, is said as `looks-secret`. Every other path is refused as `outside-files`.
- **Override:** maps are joined, lists are added up, volumes and ports are replaced by target, `command`, `entrypoint` and `healthcheck.test` as a whole. `!reset` and `!override` work, only there.
- **`x-popcan`:** unknown fields are refused, known ones of later versions are refused as `later`. `connect` is a list of `{from, app, service}`: a service of this file and one of another app, which it reaches as `<service>.<app>.internal`. `first: signup` says that whoever signs up first owns the app, never beside `admin`. `takes` is the folder the app takes new files from, as in `./consume`: one of its own folders that a service mounts and may write to, not its whole data and not the folder of a database. `web.secure: true` is a page that needs https, `web.forwarded: false` an app that refuses the heads of a proxy.
- **What belongs to Popcan:** no app is called `popcan` or begins with `popcan-`, and no answer or secret begins with `Popcan`. No service, name or address may be `popcan.internal`. Such a name without a value is `not-given`, never a question.
- **`x-popcan.storage`** (`storage.go`): slots of files that can go into a bucket. `set` is read in any case and put over `environment` only with `use: true`, before the plan gets its hash. `use` is the owner's choice; `SetStorage` writes it into the override and leaves the rest as it is. `browser: true` with `use` is refused as `later`.
- **`x-casaos`:** title, icon and page are read, the rest is not looked at. The page of `x-popcan` comes first.
- **`Tips`** are the words a CasaOS file has for whoever installs it, as plain text of a stranger. They are no part of the plan. English comes first, else the first language there is; 2000 characters at most.
- **Numbers** in `environment` are taken as they are written. `022` stays `022`, while docker compose makes 18 of it; `number-as-text` says so.
- **Whole numbers elsewhere** have to be written plainly: `010` as a port is refused, because docker compose reads 8. One limit written in two places with two values is refused.
- **Labels** are dropped; the port in one of Traefik and the name and icon of Homepage become suggestions.

## Limits

256 KiB a file, depth 20, 20000 nodes and 1 MiB of text with every alias counted as often as it is used, a plan of 4 MiB, 40 services, 500 entries in a list, keys of 256 bytes, 1000 answers. A second document, a key that stands twice and unknown tags are refused.

## The YAML library

`go.yaml.in/yaml/v3` (MIT and Apache-2.0), kept by the YAML organisation: it gives the nodes with their lines and leaves aliases as they are, so this package counts them itself. Its texts of errors are not passed on.

## The CasaOS catalogue

`make network` reads the 183 files of [CasaOS-AppStore](https://github.com/IceWhaleTech/CasaOS-AppStore) (Apache-2.0) at the commit in `network_test.go`. Each is fetched there and compared with its checksum in `testdata/catalogue.txt`; none is stored here. 132 have to be accepted, 3 of them after an answer; the ten variables with an address, the nine with a sample value and the 45 files with words are named there; and what is accepted has to say the same as `docker compose config` where that program is installed. The other 51 want the network or a part of the machine, a graphics card, a folder outside `/DATA`, or have a name that cannot be an address.
