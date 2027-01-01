package places

import (
	"cmp"
	"net"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

// Wrong is ErrInvalid with the field it is about, by its name in JSON.
type Wrong struct{ Field string }

func (w *Wrong) Error() string { return ErrInvalid.Error() + ": " + w.Field }
func (w *Wrong) Unwrap() error { return ErrInvalid }

func wrong(field string) error { return &Wrong{field} }

const (
	maxName   = 60
	maxFolder = 200
	maxSecret = 256
	maxGrant  = 8 << 10

	defaultRegion = "us-east-1"
)

var (
	userForm    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)
	regionForm  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,39}$`)
	diskForm    = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	machineForm = regexp.MustCompile(`^m_[a-z2-7]{16}$`)
	bucketForm  = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	amazonForm  = regexp.MustCompile(`^s3(?:[.-]([a-z]{2}(?:-[a-z]+)+-[0-9]+)|\.dualstack\.([a-z]{2}(?:-[a-z]+)+-[0-9]+))?\.amazonaws\.com(\.cn)?$`)
)

// tidy brings what was typed into its one form and drops what does not belong to the kind.
func (p *Place) tidy() error {
	q := Place{ID: p.ID, Kind: p.Kind, Server: p.Server, Name: strings.TrimSpace(p.Name)}
	if n := utf8.RuneCountInString(q.Name); n == 0 || n > maxName || !printable(q.Name) {
		return wrong("name")
	}
	switch p.Kind {
	case KindDisk:
		if q.Disk = p.Disk; !diskForm.MatchString(q.Disk) {
			return wrong("disk")
		}
	case KindSFTP:
		if err := p.tidySFTP(&q); err != nil {
			return err
		}
	case KindS3:
		if err := p.tidyS3(&q); err != nil {
			return err
		}
	case KindGoogle, KindDropbox, KindOneDrive:
		q.Client, q.ClientSecret, q.Grant = strings.TrimSpace(p.Client), p.ClientSecret, p.Grant
		q.Account, q.AccountName = p.Account, p.AccountName
	case KindWebDAV:
		if err := p.tidyWebDAV(&q); err != nil {
			return err
		}
	case KindMachine:
		if q.Machine = p.Machine; !machineForm.MatchString(q.Machine) {
			return wrong("machine")
		}
	default:
		return wrong("kind")
	}
	*p = q
	return nil
}

func (p *Place) tidySFTP(q *Place) error {
	var ok bool
	if q.Host, ok = host(p.Host); !ok {
		return wrong("host")
	}
	if q.Port = p.Port; q.Port == 0 {
		q.Port = 22
	}
	if q.Port < 1 || q.Port > 65535 {
		return wrong("port")
	}
	if q.User = strings.TrimSpace(p.User); !userForm.MatchString(q.User) {
		return wrong("user")
	}
	typed := strings.TrimSpace(p.Folder)
	rest, err := folder(typed)
	if err != nil || strings.HasPrefix(typed, "/") && rest == "" || strings.HasPrefix(rest, "~") {
		return wrong("folder")
	}
	if q.Folder = rest; strings.HasPrefix(typed, "/") {
		q.Folder = "/" + rest
	}
	k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(p.HostKey))
	if err != nil || len(p.HostKey) > maxHostKey {
		return wrong("hostKey")
	}
	if _, signed := k.(*ssh.Certificate); signed {
		return wrong("hostKey")
	}
	q.HostKey = line(k)
	if q.ByKey = p.ByKey; q.ByKey {
		q.Key = p.Key
	} else {
		q.Password = p.Password
	}
	return nil
}

func (p *Place) tidyWebDAV(q *Place) error {
	var ok bool
	if q.Address, ok = page(p.Address); !ok {
		return wrong("address")
	}
	if q.User = strings.TrimSpace(p.User); q.User == "" || len(q.User) > maxSecret || strings.Contains(q.User, ":") || !printable(q.User) {
		return wrong("user")
	}
	var err error
	if q.Folder, err = folder(p.Folder); err != nil {
		return wrong("folder")
	}
	q.Password = p.Password
	return nil
}

func (p *Place) tidyS3(q *Place) error {
	var err error
	if q.Address, q.Region, err = S3Address(p.Address, p.Region); err != nil {
		return err
	}
	if q.Bucket = strings.TrimSpace(p.Bucket); !bucketForm.MatchString(q.Bucket) || strings.Contains(q.Bucket, "..") {
		return wrong("bucket")
	}
	if _, err := netip.ParseAddr(q.Bucket); err == nil {
		return wrong("bucket")
	}
	if q.Folder, err = folder(p.Folder); err != nil {
		return wrong("folder")
	}
	q.AccessKey, q.Secret = strings.TrimSpace(p.AccessKey), p.Secret
	return nil
}

// amazon gives every name of Amazon's one form, so that the same bucket is not taken for two places.
func (p *Place) amazon() error {
	u, err := url.Parse(p.Address)
	if err != nil {
		return wrong("address")
	}
	h := u.Hostname()
	if !strings.HasSuffix(h, ".amazonaws.com") && !strings.HasSuffix(h, ".amazonaws.com.cn") {
		return nil
	}
	m := amazonForm.FindStringSubmatch(h)
	if m == nil || u.Scheme != "https" || u.Port() != "" {
		return wrong("address")
	}
	named := m[1] + m[2]
	p.Region = strings.ToLower(p.Region)
	if named == "" && p.Region == "" || named != "" && p.Region != "" && named != p.Region {
		return wrong("region")
	}
	if named != "" {
		p.Region = named
	}
	if strings.HasPrefix(p.Region, "cn-") != (m[3] != "") {
		return wrong("region")
	}
	h = amazonHost(p.Region, "")
	if !amazonForm.MatchString(h) {
		return wrong("region")
	}
	p.Address = "https://" + h
	return nil
}

// S3Address gives the address and region of a storage their one form, so that they can be compared. Its error is a Wrong.
func S3Address(at, region string) (string, string, error) {
	p, ok := Place{Region: strings.TrimSpace(region)}, false
	if p.Address, ok = address(at); !ok {
		return "", "", wrong("address")
	}
	if p.Region != "" && !regionForm.MatchString(p.Region) {
		return "", "", wrong("region")
	}
	if err := p.amazon(); err != nil {
		return "", "", err
	}
	return p.Address, cmp.Or(p.Region, defaultRegion), nil
}

func amazonHost(region, between string) string {
	h := "s3." + between + region + ".amazonaws.com"
	if strings.HasPrefix(region, "cn-") {
		h += ".cn"
	}
	return h
}

// secrets checks them after those of an earlier version were filled in.
func (p Place) secrets() error {
	switch p.Kind {
	case KindSFTP:
		if p.ByKey {
			if _, err := publicLine(p.Key); err != nil {
				return wrong("byKey")
			}
			return nil
		}
		if s := p.Password.Open(); s == "" || len(s) > maxSecret || !printable(s) {
			return wrong("password")
		}
	case KindS3:
		if !iniSafe(p.AccessKey) {
			return wrong("accessKey")
		}
		if !iniSafe(p.Secret.Open()) {
			return wrong("secret")
		}
	case KindWebDAV:
		if s := p.Password.Open(); s == "" || len(s) > maxSecret || !printable(s) {
			return wrong("password")
		}
	case KindGoogle, KindDropbox, KindOneDrive:
		if s := p.ClientSecret.Open(); len(p.Client) > maxSecret || !printable(p.Client) || len(s) > maxSecret || !printable(s) {
			return wrong("client")
		}
		if s := p.Grant.Open(); s == "" || len(s) > maxGrant || !printable(s) || p.Account == "" || len(p.Account) > maxSecret ||
			!printable(p.Account) || len(p.AccountName) > maxSecret || !printable(p.AccountName) {
			return wrong("signIn")
		}
	}
	return nil
}

// iniSafe holds a value to what the credentials file carries unchanged: no quotes, comments, escapes or references.
func iniSafe(s string) bool {
	return s != "" && len(s) <= maxSecret && !strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune("\"'`;#%\\", r) })
}

func (p Place) allowed(allow func(netip.Addr) bool) error {
	h, field := p.Host, "host"
	if p.Kind.Cloud() || p.Kind == KindMachine {
		return nil
	}
	if p.Kind == KindS3 || p.Kind == KindWebDAV {
		u, err := url.Parse(p.Address)
		if err != nil {
			return wrong("address")
		}
		h, field = u.Hostname(), "address"
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		h = "127.0.0.1"
	}
	if a, err := netip.ParseAddr(h); err == nil && !allow(a) {
		return wrong(field)
	}
	return nil
}

// target is where the secrets of a place go.
func (p Place) target() string {
	return strings.Join([]string{p.Address, p.Host, strconv.Itoa(p.Port), p.User, p.HostKey, p.AccessKey, p.Client, p.Account}, "\n")
}

// spot tells places apart by where they are, whoever signs in.
func (p Place) spot() string {
	return strings.Join([]string{string(p.Kind), p.Address, p.Bucket, p.Host, strconv.Itoa(p.Port), p.User, p.Folder, p.Client, p.Account, p.Machine, p.Disk}, "\n")
}

func printable(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

// folder is a relative path without its slashes at both ends; empty is allowed.
func folder(s string) (string, error) {
	s = strings.Trim(strings.TrimSpace(s), "/")
	if s == "" {
		return "", nil
	}
	if len(s) > maxFolder || !utf8.ValidString(s) || path.Clean(s) != s {
		return "", ErrInvalid
	}
	for part := range strings.SplitSeq(s, "/") {
		if part == ".." || part == "." || part[0] == '-' || strings.TrimSpace(part) != part {
			return "", ErrInvalid
		}
	}
	if strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && !strings.ContainsRune("/ ._-+@~", r)
	}) {
		return "", ErrInvalid
	}
	return s, nil
}

func host(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if a, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")); err == nil {
		return a.String(), a.Zone() == ""
	}
	if s == "" || len(s) > 253 {
		return "", false
	}
	for label := range strings.SplitSeq(s, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' ||
			strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
			return "", false
		}
	}
	return s, true
}

// address is https://host or http://host with the port when it is not the usual one.
func address(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.User != nil || strings.Trim(u.Path, "/") != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", false
	}
	h, ok := host(u.Hostname())
	if !ok {
		return "", false
	}
	port := u.Port()
	if n, err := strconv.Atoi(port); port != "" && (err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port) {
		return "", false
	}
	if port == "" || port == usual(u.Scheme) {
		if strings.Contains(h, ":") {
			h = "[" + h + "]"
		}
		return u.Scheme + "://" + h, true
	}
	return u.Scheme + "://" + net.JoinHostPort(h, port), true
}

// page is an address that may have a path.
func page(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	at := strings.Trim(u.Path, "/")
	u.Path, u.RawPath = "", ""
	base, ok := address(u.String())
	if !ok || at == "" {
		return base, ok
	}
	if len(at) > maxFolder || path.Clean("/"+at) != "/"+at || !printable(at) {
		return "", false
	}
	return base + (&url.URL{Path: "/" + at}).EscapedPath(), true
}

func usual(scheme string) string {
	if scheme == "http" {
		return "80"
	}
	return "443"
}
