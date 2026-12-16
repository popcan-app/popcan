package widgetdef

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	// Found anywhere, also with spaces, dots or digits for letters in between.
	secretStems = []string{
		"password", "passwd", "passcode", "passphrase", "passkey", "passwort", "kennwort", "wachtwoord", "contrasena", "contrassenha", "motdepasse", "parolachiave",
		"losenord", "adgangskode", "salasana", "jelszo", "sifre", "geheimzahl", "пароль", "пароля", "паролю", "паролем", "пинкод", "кодизсмс", "кодизсообщения", "кодизsms", "кодподтвержд",
		"securitycode", "onetimecode", "verificationcode", "smscode", "codefromsms", "logincode", "recoveryphrase", "seedphrase", "recoverycode", "privatekey", "secretkey", "cardnumber",
		"creditcardnumber", "номеркарты", "numerkarty", "kartennummer", "numerodetarjeta", "numerodecarte", "cislokarty", "twofactorcode", "authenticationcode", "authenticatorcode", "codigodeseguridad", "kodweryfikacyjny", "密码", "密碼", "パスワード", "비밀번호",
	}
	// Found as whole words only.
	secretWords = []string{"pin", "pins", "pincode", "cvv", "cvv2", "cvc", "cvc2", "otp", "totp", "2fa", "mfa", "pwd", "iban", "ssn", "haslo", "hasla", "haslem", "heslo", "hesla", "parola", "parole", "senha", "clave", "пин", "пинкод", "sifra", "lozinka"}
	lookAlikes  = strings.NewReplacer("а", "a", "е", "e", "о", "o", "р", "p", "с", "c", "у", "y", "х", "x", "і", "i", "ѕ", "s", "ԁ", "d", "ԝ", "w", "ο", "o", "α", "a", "ρ", "p", "ѡ", "w", "ı", "i")
	leet        = strings.NewReplacer("0", "o", "1", "i", "3", "e", "4", "a", "5", "s", "7", "t", "@", "a", "$", "s", "!", "i")
	wordRe      = regexp.MustCompile(`[\p{L}\p{N}]+`)
)

func plainWords(s string) string {
	s = strings.ToLower(norm.NFKD.String(s))
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return strings.ReplaceAll(norm.NFC.String(s), "ł", "l")
}

// AsksForSecret tells whether words ask the owner for a password, a PIN, a card number or a one-time code.
func AsksForSecret(s string) bool {
	plain := plainWords(s)
	for _, v := range []string{plain, lookAlikes.Replace(plain), leet.Replace(plain), leet.Replace(lookAlikes.Replace(plain))} {
		words := wordRe.FindAllString(v, -1)
		joined := strings.Join(words, "")
		if slices.ContainsFunc(secretStems, func(w string) bool { return strings.Contains(joined, plainWords(w)) }) {
			return true
		}
		if slices.ContainsFunc(words, func(w string) bool { return slices.Contains(secretWords, w) }) {
			return true
		}
	}
	return false
}
