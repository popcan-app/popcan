package people

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	noName      = "person"
	maxLogin    = 20
	shortestTop = 3
)

// kept are names an app or Popcan itself may use for somebody else.
var kept = []string{noName, "owner", "admin", "administrator", "root", "guest", "system", "popcan"}

var latin = strings.NewReplacer(
	"а", "a", "б", "b", "в", "v", "г", "g", "д", "d", "е", "e", "ё", "yo", "ж", "zh", "з", "z", "и", "i", "й", "y", "к", "k", "л", "l", "м", "m", "н", "n", "о", "o",
	"п", "p", "р", "r", "с", "s", "т", "t", "у", "u", "ф", "f", "х", "kh", "ц", "ts", "ч", "ch", "ш", "sh", "щ", "shch", "ъ", "", "ы", "y", "ь", "", "э", "e", "ю", "yu", "я", "ya",
	"є", "ye", "і", "i", "ї", "yi", "ґ", "g", "ў", "u", "ђ", "dj", "ј", "j", "љ", "lj", "њ", "nj", "ћ", "c", "џ", "dz",
	"ß", "ss", "æ", "ae", "œ", "oe", "ø", "o", "đ", "d", "ð", "d", "þ", "th", "ł", "l", "ı", "i",
)

// loginFrom is the first word of a name that is long enough, in small Latin letters.
func loginFrom(name string) string {
	words := strings.FieldsFunc(latin.Replace(norm.NFC.String(strings.ToLower(name))), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	})
	for i, w := range words {
		words[i] = strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, norm.NFD.String(w))
	}
	all := strings.Join(words, "")
	if i := slices.IndexFunc(words, func(w string) bool { return len(w) >= shortestTop && w[0] >= 'a' }); i >= 0 {
		all = words[i]
	}
	all = strings.TrimLeft(all, "0123456789")
	if all == "" {
		return noName
	}
	return all[:min(len(all), maxLogin)]
}

// giveLogin gives a person a login that nobody ever had.
func giveLogin(ctx context.Context, q *db.Queries, id, name string) (string, error) {
	base := loginFrom(name)
	for n := 1; ; n++ {
		login := base
		if n > 1 {
			login += strconv.Itoa(n)
		}
		if slices.Contains(kept, login) {
			continue
		}
		if took, err := q.PersonNameTake(ctx, login); err != nil {
			return "", err
		} else if took == 0 {
			continue
		}
		_, err := q.PersonLastingLoginSet(ctx, db.PersonLastingLoginSetParams{Login: login, ID: id})
		return login, err
	}
}

// LoginOf is the lasting login of a person: a name to show and for new accounts in apps, never a proof of who somebody is.
func (p *People) LoginOf(ctx context.Context, id string) (string, error) {
	who, err := p.d.Q.PersonGet(ctx, id)
	if err != nil || who.Login != "" {
		return who.Login, missing(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	err = p.d.Store.Tx(ctx, func(q *db.Queries) error {
		if who, err = q.PersonGet(ctx, id); err != nil || who.Login != "" {
			return missing(err)
		}
		who.Login, err = giveLogin(ctx, q, id, who.Name)
		return err
	})
	return who.Login, err
}
