package msgscan

import (
	"strings"
	"testing"
)

func TestCodeInRealisticMessages(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, in, want string }{
		{"shipping order", "Your order 48213912 is shipping today. Track it in the app.", ""},
		{"spinning class", "Spinning class 4821 moved to Friday", ""},
		{"shopping card", "Shopping at Greenleaf: card ending 4242 was used", ""},
		{"password changed", "Your password was changed. Order 48213 is on its way.", ""},
		{"confirm an order", "Please confirm your order 48213 at the desk", ""},
		{"order number line", "Thanks for shopping!\nPlease log in to follow it.\n\nOrder number\n48213912\n", ""},
		{"card in a login notice", "New login to your account. Card ending in 4242 is safe.", ""},
		{"masked card", "Code sent to the app. Card **** 4242", ""},
		{"glued mask", "Enter the code from the app to pay with *4242", ""},
		{"amount", "Enter the code from the app to pay 4500 USD", ""},
		{"amount with a symbol", "Confirm the payment of 4500 € in the app", ""},
		{"amount before", "Confirm the payment of $ 4500 in the app", ""},
		{"zip code", "Your zip code 94107 is not served", ""},
		{"promo", "Use code SAVE2026 at checkout for 20% off", ""},
		{"promo digits", "Use promo code 48213 today", ""},
		{"discount after", "Use code 4821 and get a discount", ""},
		{"tracking code", "Tracking code 48213912", ""},
		{"date", "Your code expires on 2026-12-24", ""},
		{"minutes", "Your code expires in 1440 minutes", ""},
		{"url path", "Verify your email: https://shop.example/verify/482913", ""},
		{"url without scheme", "Verify at shop.example/v/482913 now", ""},
		{"invoice id", "Confirm INV-48213 please, or enter INV-48213", ""},
		{"support line", "Never share your code. Call 555 0142", ""},
		{"ref", "We sent a code to the app. Ref. 48213", ""},

		{"order beside a code", "Your order 48213912 needs a check. Your code is 739204.", "739204"},
		{"code for an order", "Your code for order 48213 is 5512", "5512"},
		{"code for a card", "Your code for the card ending 4242 is 739204", "739204"},
		{"code before an amount", "739204 is your code to pay 4500 USD with card *4242", "739204"},
		{"label then code", "Order number: 48213912\nVerification code: 739204\nTotal: 4500", "739204"},
		{"code to confirm an order", "The code to confirm your order: 5512", "5512"},
		{"order then code", "Thanks for your order. 739204 is your code.", "739204"},
		{"own line", "Confirm your email address\n\nHi Alex, type this number in the window you came from.\n\n739204\n\nIt expires in 10 minutes.", "739204"},
		{"code after a sentence", "Here is your code. Enter 739204 in the app.", "739204"},
		{"autofill line", "Your Shop code is 739204.\n\n@shop.example #739204", "739204"},
		{"bold", "Your code is *739204*", "739204"},
		{"colon after", "739204: your sign-in code", "739204"},
		{"a code like a year", "Your code is 2048", "2048"},
		{"short prefix", "FB-48213 is your confirmation code", "48213"},
		{"six digit code", "Your 6-digit code is 739204. It expires in 10 minutes.", "739204"},
		{"sender first", "[Greenleaf] 739204 is your one-time password", "739204"},
		{"code and a minute count", "OTP 5512 10 min", "5512"},
		{"order above an alphanumeric code", "Order XK2291PQ\nYour code: A7K9QX", "A7K9QX"},

		{"long mail", "Your Greenleaf sign-in code\nHi Alex,\n\nSomebody asked to sign in to your Greenleaf account from a new device. If that was you, type this code in the app:\n\n739 204\n\nIt works for 10 minutes.\n\nGreenleaf Ltd, 1234 Main Street, Springfield 94107\nOrder 48213912", "739 204"},
		{"confirm a phone number", "The code to confirm your phone number: 739204", "739204"},
		{"use a number to verify", "Use 739204 to verify your Greenleaf account.", "739204"},
		{"address in the footer", "Confirm your email in the app.\n\nGreenleaf Ltd, 1234 Main Street, Springfield 94107", ""},
		{"flight", "Log in to check in for flight LX 4821, booking 48213", ""},
		{"stop line", "We sent the code by mail. Text STOP to 48213", ""},
		{"customer number", "Log in with your customer number 48213", ""},

		{"payment code at the end", "OTP for txn of INR 4500 on card ending 4242 is 739204", "739204"},
		{"payment code after a price", "Your one-time PIN for payment of EUR 45.00 to Greenleaf with card *4242 is 7392", "7392"},
		{"long sentence", "Here is the code you need to sign in to your Greenleaf account from a new device in Springfield: 739204", "739204"},
		{"spaced stars", "Your code is ** 7392 **", "7392"},
		{"ellipsis", "Your code is... 739204", "739204"},
		{"where it was sent", "We sent a code to 5550142", ""},
		{"until when", "Your code is valid until 1430", ""},
		{"user number", "New password for user 48213912", ""},

		{"ru order", "Заказ 48213 готов. Промокод 7777 на следующий заказ", ""},
		{"ru card", "Вход в приложение. Карта *4242, баланс 4500 р", ""},
		{"ru amount", "Покупка 4500 ₽, подтвердите в приложении", ""},
		{"ru encoded word", "Кодекс 4821 обновлён", ""},
		{"ru code", "Код подтверждения: 4821. Никому его не говорите.", "4821"},
		{"ru code first", "4821 — ваш код для входа", "4821"},
		{"ru order and code", "Заказ № 48213, код получения 5512", "5512"},
		{"ru enter", "Введите 4821, чтобы войти", "4821"},
		{"ru payment", "Код 739204 для оплаты 4500 руб. картой *4242", "739204"},

		{"de order", "Ihre Bestellung 48213 wurde versandt. Jetzt anmelden.", ""},
		{"de card", "Zahlung mit Karte mit Endziffern 4242 bestätigen", ""},
		{"de voucher", "Gutscheincode 48213 einlösen", ""},
		{"de code", "Ihr Bestätigungscode lautet 739204", "739204"},
		{"de code first", "739 204 ist Ihr Sicherheitscode", "739 204"},
		{"fr order", "Votre commande 48213 est expédiée. Connexion requise.", ""},
		{"fr postal", "Code postal 75011 non desservi", ""},
		{"fr code", "Votre code de vérification est 739204 (commande 48213)", "739204"},
		{"es card", "Confirme el pago con la tarjeta terminada en 4242", ""},
		{"es discount", "Código de descuento 48213", ""},
		{"es code", "Tu código de verificación es 739204", "739204"},
		{"it code", "Il tuo codice di verifica è 739204 per l'ordine 48213", "739204"},
		{"pt code", "Seu código é 739204. Pedido 48213.", "739204"},
		{"pl code", "Kod weryfikacyjny: 739204, zamówienie 48213", "739204"},
		{"tr code", "Doğrulama kodunuz 739204", "739204"},
		{"tr order", "Siparişiniz 48213 kargoya verildi, giriş yapın", ""},
		{"nl code", "Je verificatiecode is 739204", "739204"},
		{"sv code", "Din engångskod är 739204", "739204"},
		{"fi code", "Vahvistuskoodi: 739204", "739204"},
		{"zh order", "您的订单48213912已发货", ""},
		{"zh code", "【Greenleaf】您的验证码是739204，5分钟内有效", "739204"},
		{"zh code and card", "验证码739204，用于尾号4242的卡", "739204"},
		{"ja code", "認証コード：739204", "739204"},
		{"ja order", "ご注文番号 48213912 を確認しました", ""},
		{"ko code", "인증번호 [739204]를 입력하세요", "739204"},
		{"ar code", "رمز التحقق 739204", "739204"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := Code(c.in); got != c.want {
				t.Errorf("Code(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestCodeOfAHostileText(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"code ", "1234 ", "order 1234 ", "+1 ", "a@", "*", "验证码1234", "\xff\n", "- 1-", "code:\n1234\n"} {
		if got := Code(strings.Repeat(s, 40000/len(s))); len(got) > 10 {
			t.Errorf("%q gives %d bytes", s, len(got))
		}
	}
}

func TestSuspect(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, want string }{
		{"Order 48213. Your code is 739204.", "739204"},
		{"Log in to see booking 48213", "48213"},
		{"The code is in the app, ticket Q7Z8X9Y1", "Q7Z8X9Y1"},
		{"Your order 48213 is shipping today", ""},
		{"Your code is in the app", ""},
		{"Your code: #739204", "739204"},
		{"Your booking code: 482139", "482139"},
		{"The code went to a@b.example, or to a@b.co", ""},
		{"Your code_739-204", "739 204"},
		{"Your code expires on 2026-12-24", ""},
	} {
		if got := Suspect(c.in); got != c.want {
			t.Errorf("Suspect(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCut(t *testing.T) {
	t.Parallel()
	for _, in := range []string{"a 739204 b", "a 739-204 b", "a 739 204 b", "a 739\u00a0204 b"} {
		if got := Cut(in, "739 204", "<code 6>"); got != "a <code 6> b" {
			t.Errorf("%q: %q", in, got)
		}
	}
	if got := Cut("73920", "739204", "x"); got != "73920" {
		t.Error(got)
	}
}
