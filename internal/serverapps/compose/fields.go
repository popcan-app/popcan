package compose

import (
	"regexp"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Use is what Popcan does with a field.
type Use string

const (
	Used    Use = "used"
	Dropped Use = "dropped"
	Refused Use = "refused"
)

// Form is what stands behind the name of a field.
type Form string

const (
	AText    Form = "text"
	ANumber  Form = "number"
	ASize    Form = "size"
	ASpan    Form = "span"
	AFlag    Form = "flag"
	OneOf    Form = "one-of"
	AList    Form = "list"
	AMap     Form = "map"
	AnyShape Form = "any"
)

// Field is one name a compose file may have. "*" in a path is a name the owner chooses, "[]" an item of a list.
type Field struct {
	Path   string
	Form   Form
	Values []string
	Use    Use
	// Code says why a field is not used, in place of Says.
	Code spec.Code
	Says string
	// Example is the YAML behind the name, on one line.
	Example string
}

var fieldWord = regexp.MustCompile(`[a-z0-9]+|\*$`)

// Key names the text of the field for the panel: services.*.volumes[].tmpfs.size is servicesVolumesTmpfsSize, and
// services.* is servicesOne.
func (f Field) Key() string {
	var b strings.Builder
	for i, word := range fieldWord.FindAllString(f.Path, -1) {
		if word == "*" {
			word = "one"
		}
		if i > 0 {
			word = strings.ToUpper(word[:1]) + word[1:]
		}
		b.WriteString(word)
	}
	return b.String()
}

func takes(path, says, example string) Field {
	return Field{Path: path, Form: AText, Use: Used, Says: says, Example: example}
}

func (f Field) as(form Form) Field { f.Form = form; return f }

func (f Field) of(values ...string) Field {
	f.Form, f.Values = OneOf, values
	return f
}

func gone(use Use, path string, code spec.Code, form Form, example string) Field {
	return Field{Path: path, Form: form, Use: use, Code: code, Example: example}
}

// Fields is every field the reader knows, each before those in it. The help of the editor, the guide of the panel and the
// guide of agents are made from it, and a test holds it against the reader.
func Fields() []Field {
	const s = "services.*."
	return []Field{
		takes("name", "The name of the app: small letters, digits and dashes. It is part of its address.", "notes"),
		gone(Dropped, "version", spec.OldLine, AText, `"3.8"`),
		takes("services", "The programs of the app, each in a container of its own.", "{web: {image: example.org/notes:1.4}}").as(AMap),
		takes("services.*", "One program. The others reach it under this name.", "{image: example.org/notes:1.4}").as(AMap),
		takes(s+"image", "The image to run, with a version instead of latest.", "example.org/notes:1.4"),
		takes(s+"command", "What the container runs in place of the command of the image.", `["serve", "--port", "8080"]`).as(AList),
		takes(s+"entrypoint", "The program the command is given to, in place of the one of the image.", `["/bin/app"]`).as(AList),
		takes(s+"environment", "Variables for the program. A password is written as its name, such as $DB_PASSWORD.", "{LOG_LEVEL: info}").as(AMap),
		takes(s+"env_file", "Files below ./files with more variables, a NAME=value on each line. Those in environment come first.", `["./files/app.env"]`).as(AList),
		takes(s+"env_file[].path", "The file below ./files.", "./files/app.env"),
		takes(s+"env_file[].required", "false lets the app go on without the file.", "true").as(AFlag),
		takes(s+"env_file[].format", "raw takes every value as it stands, with quotes and $.", "raw").of("raw"),
		takes(s+"volumes", "Folders and files the program sees: ./data is the app's own folder, ./files/... are files beside this one, /DATA/... is a shared folder.", `["./data:/data"]`).as(AList),
		takes(s+"volumes[].type", "bind for a path, volume for a name, tmpfs for memory.", "bind").of("bind", "volume", "tmpfs"),
		takes(s+"volumes[].source", "The folder or file on the server.", "./data"),
		takes(s+"volumes[].target", "Where the program sees it.", "/data"),
		takes(s+"volumes[].read_only", "The program can read it and not change it.", "true").as(AFlag),
		gone(Dropped, s+"volumes[].consistency", spec.MountOption, AText, "cached"),
		takes(s+"volumes[].bind", "More about a path.", "{create_host_path: true}").as(AMap),
		takes(s+"volumes[].bind.create_host_path", "Popcan always makes a folder that is missing.", "true").as(AFlag),
		gone(Refused, s+"volumes[].bind.propagation", spec.Propagation, AText, "shared"),
		gone(Dropped, s+"volumes[].bind.selinux", spec.MountOption, AText, "z"),
		takes(s+"volumes[].volume", "More about a named folder.", "{nocopy: true}").as(AMap),
		gone(Dropped, s+"volumes[].volume.nocopy", spec.MountOption, AFlag, "true"),
		takes(s+"volumes[].tmpfs", "More about a folder in memory.", "{size: 64m}").as(AMap),
		takes(s+"volumes[].tmpfs.size", "The most the folder in memory may hold.", "64m").as(ASize),
		gone(Dropped, s+"volumes[].tmpfs.mode", spec.MountOption, ANumber, "755"),
		takes(s+"tmpfs", "Folders in memory. They are empty after every start.", `["/tmp:size=64m"]`).as(AList),
		takes(s+"configs", "Short texts from configs at the top of the file, and where the program sees them.", "[{source: settings, target: /etc/app.conf}]").as(AList),
		takes(s+"configs[].source", "The name of the text in configs.", "settings"),
		takes(s+"configs[].target", "The file the program sees.", "/etc/app.conf"),
		gone(Dropped, s+"configs[].uid", spec.MountOption, AText, `"1000"`),
		gone(Dropped, s+"configs[].gid", spec.MountOption, AText, `"1000"`),
		gone(Dropped, s+"configs[].mode", spec.MountOption, ANumber, "0444"),
		takes(s+"ports", "Ports inside the app, to choose its page from. Popcan opens none of them.", `["8080"]`).as(AList),
		takes(s+"ports[].target", "The port inside the container.", "8080").as(ANumber),
		takes(s+"ports[].published", "Read and not opened: the page has an address of its own.", `"8080"`),
		takes(s+"ports[].protocol", "tcp or udp.", "tcp").of("tcp", "udp"),
		gone(Dropped, s+"ports[].mode", spec.PortClosed, AText, "host"),
		gone(Dropped, s+"ports[].host_ip", spec.PortClosed, AText, "127.0.0.1"),
		gone(Dropped, s+"ports[].name", spec.PortClosed, AText, "page"),
		gone(Dropped, s+"ports[].app_protocol", spec.PortClosed, AText, "http"),
		takes(s+"expose", "More ports inside the app.", `["9000"]`).as(AList),
		takes(s+"restart", "What happens when the program ends. Without this line it stays off.", "unless-stopped").of("no", "always", "unless-stopped", "on-failure"),
		takes(s+"container_name", "One more name the others reach it under.", "notes-web"),
		takes(s+"hostname", "One more name the others reach it under.", "notes"),
		takes(s+"network_mode", "Only bridge: every app has a network of its own.", "bridge").of("bridge"),
		takes(s+"networks", "Left out, since all programs of an app share one network. The names in it are kept.", "[default]").as(AMap),
		takes(s+"networks.*", "One network of the file.", "{aliases: [notes-db]}").as(AMap),
		takes(s+"networks.*.aliases", "More names the others reach it under.", "[notes-db]").as(AList),
		gone(Refused, s+"networks.*.ipv4_address", spec.OtherNetwork, AText, "10.0.0.2"),
		gone(Refused, s+"networks.*.ipv6_address", spec.OtherNetwork, AText, `"fd00::2"`),
		gone(Dropped, s+"networks.*.priority", spec.OneNetwork, ANumber, "1"),
		takes(s+"depends_on", "The programs that start before this one.", "{db: {condition: service_healthy}}").as(AMap),
		takes(s+"depends_on.*", "One program that starts first.", "{condition: service_healthy}").as(AMap),
		takes(s+"depends_on.*.condition", "What it waits for: a start, a good check, or an end without an error.", "service_healthy").of("service_started", "service_healthy", "service_completed_successfully"),
		takes(s+"depends_on.*.required", "false lets this one start without it.", "true").as(AFlag),
		takes(s+"depends_on.*.restart", "Starts this one again after the other was.", "true").as(AFlag),
		takes(s+"healthcheck", "How to find out that the program works.", `{test: ["CMD", "curl", "-f", "http://localhost:8080"]}`).as(AMap),
		takes(s+"healthcheck.test", "The command that ends without an error while all is well.", `["CMD", "curl", "-f", "http://localhost:8080"]`).as(AList),
		takes(s+"healthcheck.interval", "The time between two checks.", "30s").as(ASpan),
		takes(s+"healthcheck.timeout", "How long one check may take.", "5s").as(ASpan),
		takes(s+"healthcheck.start_period", "How long after a start a failed check does not count.", "60s").as(ASpan),
		takes(s+"healthcheck.start_interval", "The time between checks during the start.", "5s").as(ASpan),
		takes(s+"healthcheck.retries", "How many checks in a row have to fail.", "3").as(ANumber),
		takes(s+"healthcheck.disable", "Turns off the check of the image.", "true").as(AFlag),
		takes(s+"deploy", "Holds the limits of the program.", "{resources: {limits: {memory: 512M}}}").as(AMap),
		takes(s+"deploy.resources", "Holds the limits of the program.", "{limits: {memory: 512M}}").as(AMap),
		takes(s+"deploy.resources.limits", "The most the program may take.", "{memory: 512M}").as(AMap),
		takes(s+"deploy.resources.limits.memory", "The most memory. A program that needs more is ended.", "512M").as(ASize),
		takes(s+"deploy.resources.limits.cpus", "How many processor cores it may keep busy.", `"1.5"`).as(ANumber),
		takes(s+"deploy.resources.limits.pids", "How many processes it may have.", "200").as(ANumber),
		takes(s+"deploy.resources.reservations", "What the program needs at least.", "{memory: 256M}").as(AMap),
		takes(s+"deploy.resources.reservations.memory", "Memory it needs. Without a limit Popcan allows twice that, and 2 GB at least.", "256M").as(ASize),
		gone(Dropped, s+"deploy.resources.reservations.cpus", spec.OwnRules, ANumber, `"0.5"`),
		gone(Refused, s+"deploy.resources.reservations.devices", spec.Graphics, AList, "[{driver: nvidia}]"),
		takes(s+"mem_limit", "The most memory. A program that needs more is ended.", "512m").as(ASize),
		takes(s+"mem_reservation", "Memory it needs. Without a limit Popcan allows twice that, and 2 GB at least.", "256m").as(ASize),
		gone(Dropped, s+"memswap_limit", spec.SwapFixed, ASize, "1g"),
		takes(s+"cpus", "How many processor cores it may keep busy.", `"1.5"`).as(ANumber),
		takes(s+"pids_limit", "How many processes it may have.", "200").as(ANumber),
		takes(s+"shm_size", "Memory that programs in the container share. Databases may need more.", "128m").as(ASize),
		takes(s+"ulimits", "How many files it may have open.", "{nofile: 4096}").as(AMap),
		takes(s+"ulimits.nofile", "How many files it may have open.", "{soft: 1024, hard: 4096}").as(AMap),
		takes(s+"ulimits.nofile.soft", "What it begins with.", "1024").as(ANumber),
		takes(s+"ulimits.nofile.hard", "The most it may ask for.", "4096").as(ANumber),
		takes(s+"stop_grace_period", "How long it may take to end before it is made to.", "30s").as(ASpan),
		takes(s+"stop_signal", "The signal that tells it to end.", "SIGTERM"),
		takes(s+"init", "Adds a small first process that cleans up after the others.", "true").as(AFlag),
		takes(s+"tty", "Gives the program a terminal.", "true").as(AFlag),
		takes(s+"stdin_open", "Keeps the input of the program open.", "true").as(AFlag),
		takes(s+"read_only", "The program can write only to its volumes.", "true").as(AFlag),
		takes(s+"working_dir", "The folder the program starts in.", "/app"),
		takes(s+"cap_drop", "Rights the program gives up.", "[ALL]").as(AList),
		takes(s+"user", "The user inside the container, by name or number.", `"1000:1000"`),
		takes(s+"group_add", "More groups of that user.", `["1000"]`).as(AList),
		takes(s+"extra_hosts", "Names for addresses the program should find.", `["nas:192.168.1.5"]`).as(AList),
		takes(s+"security_opt", "Only no-new-privileges is used.", `["no-new-privileges:true"]`).as(AList),
		gone(Dropped, s+"cpu_shares", spec.OwnRules, ANumber, "512"),
		gone(Dropped, s+"logging", spec.OwnRules, AMap, "{driver: json-file}"),
		takes(s+"profiles", "The one part of x-popcan.parts the program belongs to. Under a name that is no part it never starts.", "[extra]").as(AList),
		gone(Dropped, s+"labels", spec.OwnRules, AMap, "{com.example.team: home}"),
		gone(Refused, s+"cap_add", spec.KernelRight, AList, "[NET_ADMIN]"),
		gone(Refused, s+"privileged", spec.FullRights, AFlag, "true"),
		gone(Refused, s+"devices", spec.Device, AList, `["/dev/dri:/dev/dri"]`),
		gone(Refused, s+"gpus", spec.Graphics, AnyShape, "all"),
		gone(Refused, s+"runtime", spec.Graphics, AText, "nvidia"),
		gone(Refused, s+"pid", spec.MachinePart, AText, "host"),
		gone(Refused, s+"ipc", spec.MachinePart, AText, "host"),
		gone(Refused, s+"uts", spec.MachinePart, AText, "host"),
		gone(Refused, s+"userns_mode", spec.MachinePart, AText, "host"),
		gone(Refused, s+"cgroup", spec.MachinePart, AText, "host"),
		gone(Refused, s+"cgroup_parent", spec.MachinePart, AText, "system.slice"),
		gone(Refused, s+"sysctls", spec.MachinePart, AMap, "{net.core.somaxconn: 1024}"),
		gone(Refused, s+"build", spec.NotSupported, AnyShape, "."),
		gone(Refused, s+"develop", spec.NotSupported, AMap, "{watch: []}"),
		gone(Refused, s+"extends", spec.NotSupported, AMap, "{service: base}"),
		takes(s+"secrets", "Files from secrets at the top of the file. The program finds them in /run/secrets.", "[db_password]").as(AList),
		takes(s+"secrets[].source", "The name of the file in secrets.", "db_password"),
		takes(s+"secrets[].target", "The file the program sees, below /run/secrets when it does not begin with a slash.", "db_password"),
		gone(Dropped, s+"secrets[].uid", spec.MountOption, AText, `"1000"`),
		gone(Dropped, s+"secrets[].gid", spec.MountOption, AText, `"1000"`),
		gone(Dropped, s+"secrets[].mode", spec.MountOption, ANumber, "0444"),

		takes("volumes", "Named folders of the app.", "{data: {}}").as(AMap),
		takes("volumes.*", "One named folder. It is kept in the app's own folder.", "{}").as(AMap),
		takes("volumes.*.driver", "Only local.", "local").of("local"),
		gone(Refused, "volumes.*.driver_opts", spec.VolumeDriver, AMap, "{type: nfs}"),
		gone(Refused, "volumes.*.external", spec.VolumeDriver, AFlag, "true"),
		gone(Dropped, "volumes.*.name", spec.OwnRules, AText, "notes-data"),
		gone(Dropped, "volumes.*.labels", spec.OwnRules, AMap, "{com.example.team: home}"),
		takes("volumes.*.x-popcan", "What Popcan alone reads about the folder.", "{folder: Photos}").as(AMap),
		takes("volumes.*.x-popcan.folder", "Makes it one of the folders that apps share.", "Photos"),
		takes("networks", "Left out, since all programs of an app share one network.", "{default: {}}").as(AMap),
		takes("networks.*", "One network of the file.", "{driver: bridge}").as(AMap),
		takes("networks.*.driver", "Only bridge.", "bridge").of("bridge"),
		takes("networks.*.name", "Read and not used.", "notes"),
		gone(Dropped, "networks.*.internal", spec.OneNetwork, AFlag, "true"),
		takes("networks.*.labels", "Read and not used.", "{com.example.team: home}").as(AMap),
		gone(Refused, "networks.*.external", spec.OtherNetwork, AFlag, "true"),
		gone(Refused, "networks.*.ipam", spec.OtherNetwork, AMap, "{driver: default}"),
		takes("configs", "Short texts a program sees as files. Longer ones belong into files/ beside this file.", `{settings: {content: "level = 3"}}`).as(AMap),
		takes("configs.*", "One text.", `{content: "level = 3"}`).as(AMap),
		takes("configs.*.content", "What stands in the file. $NAME gets a value as in environment.", `"level = 3"`),
		gone(Dropped, "configs.*.name", spec.OwnRules, AText, "settings"),
		takes("configs.*.file", "A file below ./files in place of content.", "./files/app.conf"),
		gone(Refused, "configs.*.environment", spec.NotSupported, AText, "SETTINGS"),
		gone(Refused, "configs.*.external", spec.NotSupported, AFlag, "true"),
		takes("secrets", "Files with a password. Write $DB_PASSWORD in the file and name it in fill, so that the password is not in git.", "{db_password: {file: ./files/db_password.txt}}").as(AMap),
		takes("secrets.*", "One file.", "{file: ./files/db_password.txt}").as(AMap),
		takes("secrets.*.file", "The file below ./files.", "./files/db_password.txt"),
		gone(Dropped, "secrets.*.name", spec.OwnRules, AText, "db_password"),
		gone(Refused, "secrets.*.environment", spec.NotSupported, AText, "DB_PASSWORD"),
		gone(Refused, "secrets.*.external", spec.NotSupported, AFlag, "true"),
		gone(Refused, "include", spec.NotSupported, AList, "[other.yaml]"),
		gone(Dropped, "x-casaos", spec.OtherBlock, AMap, "{title: {en_us: Notes}}"),

		takes("x-popcan", "What Popcan alone reads.", "{version: 1, web: {service: web, port: 8080}}").as(AMap),
		takes("x-popcan.version", "The form of this block, always 1.", "1").of("1"),
		takes("x-popcan.web", "The page of the app.", "{service: web, port: 8080}").as(AMap),
		takes("x-popcan.web.service", "The program that has the page.", "web"),
		takes("x-popcan.web.port", "The port of the page inside the container.", "8080").as(ANumber),
		takes("x-popcan.web.title", "What this page is, needed in an app with pages.", "Search sources"),
		takes("x-popcan.web.name", "The first part of its address, in place of the name of the app.", "my-notes"),
		takes("x-popcan.web.host", "The host name the app wants to be asked for, when it takes no other.", "localhost"),
		takes("x-popcan.web.outside", "Opens the page to the internet. Popcan asks the owner first.", "true").as(AFlag),
		takes("x-popcan.web.signin", "popcan keeps strangers out before the app sees them, app leaves that to the app. Popcan asks the owner first.", "popcan").of("popcan", "app"),
		takes("x-popcan.web.open", "Paths anybody can reach without a sign-in. Popcan asks the owner first.", `["/share"]`).as(AList),
		takes("x-popcan.web.secure", "The app works only at an https address.", "true").as(AFlag),
		takes("x-popcan.web.forwarded", "false is for an app that refuses the X-Forwarded heads of a proxy.", "false").as(AFlag),
		gone(Refused, "x-popcan.web.embed", spec.Later, AFlag, "true"),
		takes("x-popcan.pages", "More pages, by the program that has each, 12 at most. Only with first: none.", "{db: {port: 8081, title: Tables}}").as(AMap),
		takes("x-popcan.pages.*", "One more page, with an address of its own behind the same sign-in.", "{port: 8081, title: Tables}").as(AMap),
		takes("x-popcan.pages.*.port", "Its port inside the container.", "8081").as(ANumber),
		takes("x-popcan.pages.*.title", "What the page is, in a word or two.", "Tables"),
		takes("x-popcan.pages.*.host", "The host name the program wants to be asked for, when it takes no other.", "localhost"),
		takes("x-popcan.parts", "What the owner can switch on and off, 8 at most. A program belongs to one by its profiles.",
			"{extra: {name: Find people, text: Finds faces in your pictures., default: true}}").as(AMap),
		takes("x-popcan.parts.*", "One part. $PopcanPart_ and this name stand for true or false.", "{name: Find people, text: Finds faces in your pictures.}").as(AMap),
		takes("x-popcan.parts.*.name", "What the owner reads at the switch.", "Find people"),
		takes("x-popcan.parts.*.text", "One sentence: what you gain, and what it costs.", "Finds faces in your pictures."),
		takes("x-popcan.parts.*.default", "Whether it is on at the first installation. Off when left out.", "true").as(AFlag),
		takes("x-popcan.parts.*.needs", "Other parts of which at least one has to be on.", "[other]").as(AList),
		takes("x-popcan.parts.*.use", "The owner's choice, which Popcan writes into compose.override.yaml. It cannot stand in compose.yaml.", "true").as(AFlag),
		takes("x-popcan.folders", "Folders inside a shared one that a program wants to find. Popcan makes those that are missing.", "[/DATA/Media/Films]").as(AList),
		takes("x-popcan.secrets", "Passwords of the app. They are kept in the Stash and never in a file.", "{DB_PASSWORD: {make: password}}").as(AMap),
		takes("x-popcan.secrets.*", "One password. $DB_PASSWORD stands for it in the file.", "{make: password}").as(AMap),
		takes("x-popcan.secrets.*.make", "Popcan makes it: a password people can type, or a key of 64 hex digits.", "password").of("password", "key"),
		takes("x-popcan.secrets.*.ask", "Popcan asks the owner for it with these words.", `"Password of your mail server"`),
		takes("x-popcan.admin", "The first account the app makes, so that Popcan can show it to the owner.", "{login: admin, password: stash:notes/DB_PASSWORD}").as(AMap),
		takes("x-popcan.admin.login", "The name of that account.", "admin"),
		takes("x-popcan.admin.password", "Its password, as stash:, the app, a slash and the name in secrets.", "stash:notes/DB_PASSWORD"),
		takes("x-popcan.first", "signup says that whoever signs up first owns the app, none that it has no accounts and Popcan's sign-in is the only one.", "signup").of("signup", "none"),
		takes("x-popcan.fill", "Files below ./files in which $NAME gets a value, as in environment. Every other $ stays as it is.", `["./files/app.conf"]`).as(AList),
		takes("x-popcan.takes", "The app's own folder where it picks up new files. Files of the phone can be sent there.", "data"),
		takes("x-popcan.start", "Files below ./files that are copied into the app's own folder while nothing is there. The app can change the copy.", "[{from: ./files/app.conf, to: ./data/app.conf}]").as(AList),
		takes("x-popcan.start[].from", "A file below ./files, or a folder of them.", "./files/app.conf"),
		takes("x-popcan.start[].to", "The place in a folder of the app that a program sees.", "./data/app.conf"),
		takes("x-popcan.copies", "How the data of the app is backed up.", "{when: daily}").as(AMap),
		takes("x-popcan.copies.when", "daily, weekly, off, or five fields as in cron.", "daily"),
		takes("x-popcan.copies.keep", "How many backups stay.", "{daily: 7, weekly: 4, monthly: 6}").as(AMap),
		takes("x-popcan.copies.keep.daily", "How many of the last days.", "7").as(ANumber),
		takes("x-popcan.copies.keep.weekly", "How many of the last weeks.", "4").as(ANumber),
		takes("x-popcan.copies.keep.monthly", "How many of the last months.", "6").as(ANumber),
		takes("x-popcan.copies.before_update", "Makes a backup before every update.", "true").as(AFlag),
		takes("x-popcan.copies.places", "The backup places it goes to.", "[disk]").as(AList),
		takes("x-popcan.copies.databases", "Databases that are written out for a backup, so that the app can go on.", "[{service: web, kind: postgres}]").as(AList),
		takes("x-popcan.copies.databases[].service", "The program that is the database.", "web"),
		takes("x-popcan.copies.databases[].kind", "Which database it is.", "postgres").of(databases...),
		takes("x-popcan.copies.folders", "Which folders go into a backup.", "{data: include}").as(AMap),
		takes("x-popcan.copies.folders.*", "include takes the folder, skip leaves it out, ask asks the owner.", "include").of("include", "ask", "skip"),
		takes("x-popcan.copies.stop", "Programs that stand still during a backup.", "[web]").as(AList),
		takes("x-popcan.network", "What the app may reach.", "{exit: direct}").as(AMap),
		takes("x-popcan.network.exit", "direct is the internet through the server, none is no internet.", "none").of("direct", "none"),
		gone(Refused, "x-popcan.network.home", spec.Later, AFlag, "true"),
		takes("x-popcan.connect", "Programs of other apps this one may reach. Popcan asks the owner first.", "[{from: web, app: wiki, service: db}]").as(AList),
		takes("x-popcan.connect[].from", "The program of this app that reaches out.", "web"),
		takes("x-popcan.connect[].app", "The other app.", "wiki"),
		takes("x-popcan.connect[].service", "The program of the other app. It is found as db.wiki.internal.", "db"),
		takes("x-popcan.storage", "Files the app can keep in a bucket (S3) instead of a folder. The owner chooses, and until then they stay in the folder.", "{files: {ask: Notes and pictures, set: {web: {S3_ENDPOINT: $PopcanS3Address, S3_BUCKET: $PopcanBucket_files}}}}").as(AMap),
		takes("x-popcan.storage.*", "One bucket of the app, 4 at most. $PopcanBucket_ and this name stand for the name of the bucket.", "{ask: Notes and pictures}").as(AMap),
		takes("x-popcan.storage.*.ask", "Which files these are, in words for the owner.", "Notes and pictures"),
		takes("x-popcan.storage.*.set", "Variables a program gets over those of environment once the files go into the bucket.", "{web: {S3_BUCKET: $PopcanBucket_files}}").as(AMap),
		takes("x-popcan.storage.*.set.*", "The variables of one program.", "{S3_BUCKET: $PopcanBucket_files}").as(AMap),
		takes("x-popcan.storage.*.needed", "The app cannot do without the bucket, so the owner has to choose a storage.", "false").as(AFlag),
		takes("x-popcan.storage.*.browser", "The browser of the visitor fetches the files from the storage itself. Such files stay in the folder for now.", "false").as(AFlag),
		takes("x-popcan.storage.*.use", "The owner's choice, which Popcan writes into compose.override.yaml: true is the bucket.", "false").as(AFlag),
		gone(Refused, "x-popcan.api", spec.Later, AMap, "{path: /api}"),
		gone(Refused, "x-popcan.embed", spec.Later, AFlag, "true"),
		takes("x-popcan-pack", "What a pack adds to the file of its app when it is installed.", "{title: Notes}").as(AMap),
		takes("x-popcan-pack.title", "The name people read.", "Notes"),
		takes("x-popcan-pack.setup", "What Popcan does in the app after the start.",
			"{settings: [{name: language, says: The language of the page, do: [{method: PUT, path: /language, body: en}], check: {path: /language, has: [en]}}]}").as(AMap),
		takes("x-popcan-pack.setup.signin", "How everybody the owner lets in gets an account of their own in the app.",
			`{way: oidc, back: [/back], form: /login, round: [{method: GET, path: /in, status: 302, leads: to}, {popcan: "{to}"}, {method: GET, path: "{backpath}", status: 302}], who: {method: GET, path: /me, status: 200, keep: {who: 'id=(\w+)'}}}`).as(AnyShape),
		takes("x-popcan-pack.setup.settings", "First settings Popcan makes once, each a list of requests to a page of the app.",
			"[{name: language, says: The language of the page, do: [{method: PUT, path: /language, body: en}], check: {path: /language, has: [en]}}]").as(AnyShape),
		takes("x-popcan-pack.setup.messages", "How Popcan has the app write its messages to Popcan. A list for an app of several programs.",
			"{do: [{path: /notes, body: 'to=http://{messages}'}], check: {path: /notes, has: ['{messages}']}}").as(AnyShape),
		takes("x-popcan-pack.setup.mail", "How Popcan has the app send its mail to Popcan. A list for an app of several programs.",
			"{do: [{path: /mail, body: 'host=popcan.internal&port=9003'}], check: {path: /mail, has: [popcan.internal]}}").as(AnyShape),
	}
}
