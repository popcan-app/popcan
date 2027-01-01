package packfile

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
)

// rule is what one field may be. Parse holds a file against it and Schema tells editors the same.
type rule struct {
	about string
	need  bool
	// max counts characters of a text and entries of a list.
	max  int
	form *regexp.Regexp
	// say is the sentence after a value that does not fit.
	say   string
	oneOf []string
	keys  *regexp.Regexp
	// zero lets a number be 0.
	zero bool
	// most is the highest number, 0 for none.
	most int64
	link bool
}

const (
	maxName     = 40
	maxText     = 140
	maxNews     = 200
	maxSentence = 200
	maxAuthors  = 10
	maxTried    = 3
	maxLink     = 200
	maxKey      = 80
	maxSteps    = 5
	maxGoesWith = 4
	maxSimilar  = 4
	maxMadeBy   = 12
	maxMega     = 1_000_000
)

var (
	versionForm  = regexp.MustCompile(`^(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})$`)
	loginForm    = regexp.MustCompile(`^[A-Za-z0-9](-?[A-Za-z0-9]){0,38}$`)
	dayForm      = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	sumForm      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	packageForm  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)
	languageForm = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)
	refForm      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}#[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	licenceForm  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 .+()-]*$`)
	purposeForm  = regexp.MustCompile(`^[a-z]{2,20}$`)
	wordForm     = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} .+/&'-]*$`)
	reachForm    = regexp.MustCompile(`^(own|internet|outside|(shared|app):.+)$`)
	pictureForm  = regexp.MustCompile(`^https://raw\.githubusercontent\.com/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+/[0-9a-f]{40}/[A-Za-z0-9._%/-]+$`)
	serviceForm  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)
	idForm       = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)
)

const (
	sayDay  = "Write a day as 2026-12-30."
	sayRef  = "Write the skill and the name with # between them, such as com-greenleaf-example#promos."
	sayLink = "Write a full address that begins with https:// and has no name or password in it."
	sayWord = "Use letters, digits and spaces."
)

// Purposes are the words for server.purpose in the order of the shop.
var Purposes = []string{"photos", "films", "files", "documents", "audiobooks", "music", "shares", "recipes", "notes", "news", "bookmarks", "passwords"}

var headerRules = map[string]rule{
	"format":            {need: true, about: "the form of this file, always 1. The tool writes it."},
	"version":           {need: true, about: "a whole number, one higher with every change of the pack."},
	"name":              {need: true, max: maxName, about: "what people call it, at most 40 characters."},
	"text":              {need: true, max: maxText, about: "what it does, in one sentence of at most 140 characters."},
	"news":              {max: maxNews, about: "what is new in this version, in one sentence. Needed from version 2 on."},
	"authors":           {need: true, max: maxAuthors, about: "the people who wrote it, one to ten."},
	"authors[].github":  {form: loginForm, say: "Write the login alone, without @ and without the address.", about: "the GitHub login. Needed in Community."},
	"authors[].name":    {max: 60, about: "the name to show."},
	"popcan":            {need: true, form: versionForm, say: "Write three numbers, such as 1.4.0.", about: "the oldest Popcan that can run it, such as 1.4.0."},
	"licence":           {max: 60, form: licenceForm, say: "Write its short name, such as MIT.", about: "the licence of the pack. Without it nobody is told that they may pass it on. Not in Community, where the repository's holds."},
	"from":              {max: 20, about: "code and pictures that somebody else made."},
	"from[].address":    {need: true, max: maxLink, link: true, say: sayLink, about: "where it comes from."},
	"from[].licence":    {need: true, max: 60, form: licenceForm, say: "Write its short name, such as MIT.", about: "the licence it is under there."},
	"from[].what":       {need: true, max: maxSentence, about: "what of the pack it is."},
	"app":               {about: "the phone app this pack is for."},
	"app.package":       {need: true, max: 255, form: packageForm, say: "Write the package of the app, such as com.greenleaf.example.", about: "the package of the app."},
	"app.signers":       {need: true, max: 8, about: "the SHA-256 of each certificate the app may be signed with. The tool writes them."},
	"app.signers[]":     {need: true, form: sumForm, say: "Write 64 digits and letters from a to f, without colons.", about: "one SHA-256."},
	"app.from":          {need: true, about: "the lowest version code of the app it works with."},
	"app.tried":         {need: true, max: maxTried, about: "the versions of the app its takes were recorded with, the newest first. The tool writes them."},
	"app.tried[]":       {about: "one version of the app."},
	"app.tried[].code":  {need: true, about: "the version code of the app."},
	"app.tried[].on":    {need: true, form: dayForm, say: sayDay, about: "the day of sharing."},
	"steps":             {max: maxSteps, about: "what the owner does first, in this order. At most five sentences."},
	"steps[]":           {need: true, max: maxSentence, about: "one sentence."},
	"know":              {max: maxSteps, about: "what is good to know before choosing it. At most five sentences."},
	"know[]":            {need: true, max: maxSentence, about: "one sentence."},
	"goes_with":         {max: maxGoesWith, keys: idForm, say: "Write the folder of the other pack.", about: "other packs it goes well with, at most four. It installs none of them."},
	"goes_with.*":       {need: true, max: maxSentence, about: "why, in one sentence."},
	"similar":           {max: maxSimilar, keys: idForm, say: "Write the folder of the other pack.", about: "other packs that do the same job, at most four. Popcan shows each beside the other, also when only one of them names it."},
	"similar.*":         {need: true, max: maxText, about: "how this app differs from that one, in one sentence of at most 140 characters that names both and is fair to both."},
	"server":            {about: "the app on the server this pack sets up."},
	"server.purpose":    {need: true, form: purposeForm, say: "Write one of " + strings.Join(Purposes, ", ") + ".", about: "what somebody looks for: " + strings.Join(Purposes[:len(Purposes)-1], ", ") + " or " + Purposes[len(Purposes)-1] + "."},
	"server.words":      {max: 12, about: "words that find it."},
	"server.words[]":    {need: true, max: 40, form: wordForm, say: sayWord, about: "one word."},
	"server.replaces":   {max: 12, about: "services it can stand in for."},
	"server.replaces[]": {need: true, max: 40, form: wordForm, say: sayWord, about: "one service."},
	"server.download":   {need: true, max: compose.MaxServices, keys: serviceForm, say: "Write the name of a service of compose.yaml.", about: "what the image of each service takes on the line, in whole MB of 1,000,000 bytes, rounded up. Services with one image: the number at the first, 0 at the others."},
	"server.download.*": {zero: true, most: maxMega, about: "whole MB."},
	"server.disk":       {need: true, most: maxMega, about: "what it needs on the disk to begin with, in whole MB."},
	"server.processors": {need: true, max: 2, about: "the processors it was tested on, amd64 and arm64."},
	"server.does":       {max: 4, about: "what happens with it, at most four sentences."},
	"server.does[]":     {need: true, max: maxSentence, about: "one sentence."},
	"server.phones":     {max: maxSentence, about: "how it is used on a phone."},
	"server.made_by":    {need: true, max: maxMadeBy, about: "the programs it is made of and who makes them, one to twelve."},
	"server.reach":      {max: 20, keys: reachForm, say: "Use own, internet, outside, shared:<folder> or app:<name>.", about: "what the app does with what it can reach."},
	"server.reach.*":    {need: true, max: maxSentence, about: "one sentence."},
	"server.pictures":   {max: 3, about: "pictures of the app, at most three."},
	"server.person":     {about: "true when somebody has to do something before this version, so it never comes by itself."},
	"setup":             {about: "what happens after adding."},
	"setup.ready":       {form: refForm, say: sayRef, about: "a function that says whether the app is signed in. It only reads."},
	"setup.first":       {form: refForm, say: sayRef, about: "a function to run once after adding. It may not pay, send or delete."},
	"setup.home":        {max: 8, about: "widgets to offer for Home."},
	"setup.home[]":      {need: true, form: refForm, say: sayRef, about: "one widget."},
	"broken":            {about: "set by the keeper when the pack no longer works. Then it is not offered."},
	"broken.since":      {need: true, form: dayForm, say: sayDay, about: "since when."},
	"broken.why":        {need: true, max: maxSentence, about: "why, in one sentence."},

	"app.tried[].version":  {need: true, max: 60, about: "the version as the app shows it, in quotes when it is only a number."},
	"app.tried[].language": {need: true, form: languageForm, say: "Write it as en or pt-BR.", about: "the language of the app at the time."},
	"server.processors[]":  {need: true, oneOf: []string{"amd64", "arm64"}, say: "Write amd64 or arm64.", about: "one processor."},

	"server.made_by[].name":    {need: true, max: maxName, about: "the name of the program."},
	"server.made_by[].service": {max: 63, form: serviceForm, say: "Write the name of a service of compose.yaml.", about: "the service it runs in. Leave it out when that is the name in small letters."},
	"server.made_by[].site":    {max: maxLink, link: true, say: sayLink, about: "the page of the program."},
	"server.made_by[].code":    {need: true, max: maxLink, link: true, say: sayLink, about: "where its source code is."},
	"server.made_by[].maker":   {need: true, max: 80, about: "who makes it."},
	"server.made_by[].licence": {need: true, max: 40, form: licenceForm, say: "Write its short name, such as AGPL-3.0.", about: "the licence of the program itself."},

	"server.pictures[].address": {need: true, max: 400, form: pictureForm, say: "Write the address of a file on raw.githubusercontent.com with the whole commit in it, so that it never changes.", about: "where the picture is, at one commit."},
	"server.pictures[].sha256":  {need: true, form: sumForm, say: "Write 64 digits and letters from a to f.", about: "the SHA-256 of the file."},
	"server.pictures[].width":   {need: true, about: "its width in pixels."},
	"server.pictures[].height":  {need: true, about: "its height in pixels."},
}

var withdrawnRules = map[string]rule{
	"":              {max: 1000, about: "what was taken back."},
	"[].pack":       {need: true, form: idForm, say: "Write the name of the folder of the pack.", about: "the folder of the pack."},
	"[].versions":   {need: true, max: 200, about: "the versions that are taken back."},
	"[].versions[]": {need: true, about: "one version."},
	"[].why":        {need: true, max: maxSentence, about: "why, in one sentence. Everybody who has it reads this."},
	"[].on":         {need: true, form: dayForm, say: sayDay, about: "the day."},
}

func link(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && strings.Contains(u.Hostname(), ".") && u.User == nil && u.Port() == "" &&
		!strings.ContainsFunc(s, func(c rune) bool { return c <= ' ' || c > '~' || strings.ContainsRune("\"'<>\\`", c) })
}
