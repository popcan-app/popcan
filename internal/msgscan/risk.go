package msgscan

import (
	"net/url"
	"strings"
)

// What a link may do that only the owner decides about.
const (
	RiskReset   = "reset"
	RiskPayment = "payment"
	RiskDevice  = "device"
	RiskEmail   = "email"
)

type risk struct {
	name  string
	path  []string
	words []string
}

var risks = []risk{
	{
		RiskReset,
		[]string{"reset", "password", "passwd", "forgot", "recover", "unlock"},
		[]string{
			"reset", "password", "forgot", "recover", "unlock your", "парол", "восстанов", "сброс", "passwort", "kennwort", "zurücksetzen",
			"mot de passe", "réinitialis", "contraseña", "restablec", "senha", "redefin", "reimposta", "hasł", "wachtwoord", "lösenord", "adgangskode", "passord", "şifre", "heslo", "密码", "密碼", "パスワード", "비밀번호",
		},
	},
	{
		RiskPayment,
		[]string{"payment", "/pay", "checkout", "invoice", "transfer", "withdraw", "purchase"},
		[]string{
			"payment", "pay now", "invoice", "purchase", "money transfer", "bank transfer", "withdraw", "payout", "checkout", "оплат", "платеж", "платёж", "перевод средств", "вывод средств", "покупк",
			"zahlung", "bezahl", "überweisung", "rechnung", "paiement", "facture", "virement", "pago", "factura", "transferencia", "pagamento", "fatura", "transferência", "fattura", "bonifico", "płatnoś", "przelew", "faktura", "betaling", "ödeme", "platb", "付款", "支付", "支払", "결제",
		},
	},
	{
		RiskDevice,
		[]string{"device", "trust", "new-login", "new-signin", "approve"},
		[]string{
			"new device", "this device", "unknown device", "your device", "unrecognized", "unrecognised", "new browser", "new location", "new sign-in", "new login", "new log-in", "new sign in", "trust", "approve", "authorize", "authorise",
			"новое устройство", "нового устройства", "новом устройстве", "неизвестн", "новый вход", "neues gerät", "neuen gerät", "neue anmeldung", "nouvel appareil", "nouvelle connexion", "nuevo dispositivo", "nuevo inicio", "novo dispositivo", "novo acesso", "nuovo dispositivo", "nuovo accesso", //nolint:misspell // words of other languages
			"nowe urządzenie", "nowego urządzenia", "nowe logowanie", "nieuw apparaat", "ny enhet", "ny enhed", "yeni cihaz", "nové zařízení", "新设备", "新裝置", "新しい端末", "新しいデバイス", "새 기기", //nolint:misspell // words of other languages
		},
	},
	{
		RiskEmail,
		[]string{"change-email", "change_email", "email-change", "email_change", "changeemail", "new-email", "new_email", "newemail", "update-email", "update_email"},
		[]string{
			"new email", "new e-mail", "change your email", "change your e-mail", "change of email", "change email", "email change", "changed your email", "changing your email", "update your email", "updated your email", "email address change", "change the email", "changed the email", "to change your",
			"новый адрес", "новую почту", "новый email", "новый e-mail", "смен", "измен", "neue e-mail", "neuen e-mail", "e-mail-adresse ändern", "geändert", "änderung", "nouvelle adresse", "changement", "modifi", "nuevo correo", "nueva dirección", "cambi", "novo e-mail", "novo email", "alterar", "nuovo indirizzo", "nuova e-mail", "modifica",
			"nowy adres", "zmian", "nieuw e-mail", "wijzig", "ny e-post", "ændr", "endre", "ändra", "yeni e-posta", "değiştir", "změn", "新邮箱", "更改", "變更", "変更", "변경", //nolint:misspell // words of other languages
		},
	},
}

// Risk names what the owner has to agree to before a link of this message is opened, or nothing. It says so too often
// rather than too seldom.
func Risk(text string, l Link) string {
	where := ""
	if u, err := url.Parse(l.URL); err == nil {
		where = strings.ToLower(u.Path + "?" + u.RawQuery + "#" + u.Fragment)
	}
	low := strings.ToLower(text)
	for _, r := range risks {
		if r.name == RiskReset && l.Kind == LinkReset || containsAny(where, r.path) || containsAny(low, r.words) {
			return r.name
		}
	}
	return ""
}
