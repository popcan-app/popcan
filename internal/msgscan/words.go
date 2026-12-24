package msgscan

import (
	"slices"
	"strings"
)

func set(words string) map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsSeq(words) {
		out[w] = true
	}
	return out
}

var (
	codeNouns = set(`code codes otp pin passcode password token tan mtan 2fa
		код кода коду кодом пароль пароля kod kodu kodem kodą kodunuz kodunuzu kodun kodunu koda kodas koodi koodin
		kode koden kodeks código codigo códigos codice codici contraseña senha passwort kennwort wachtwoord
		kód kódu kódja kódom κωδικός κωδικο κωδικό رمز رمزك الرمز קוד הקוד कोड ओटीपी`)
	codeEndings = []string{"code", "kode", "kod", "koodi", "код"}
	otherCodes  = set(`barcode qrcode postcode zipcode promocode vouchercode couponcode gutscheincode rabattcode aktionscode
		discountcode giftcode areacode sourcecode quellcode unicode geocode encode decode kortingscode actiecode rabattkod
		rabattkode kampanjkod postkod streckkod strekkode стрихкод штрихкод промокод`)
	codeKinds = set(`zip postal post promo promotional promotion discount coupon voucher gift area country bar qr product
		source error status sort swift dress tracking booking reservation order invoice reference referral invite
		почтовый товарный rabatowy indirim posta pocztowy`)
	codeKindsAfter = set(`postal promo promotionnel descuento desconto sconto fiscale barras barre fiscal swift
		города товара заказа скидки rabatowy pocztowy réduction pedido commande reserva réservation prenotazione`)
	codeParts = []string{"验证码", "驗證碼", "校验码", "确认码", "動態密碼", "动态密码", "動態碼", "认证码", "認證碼", "コード", "パスワード", "暗証番号", "인증번호", "인증", "코드", "비밀번호", "รหัส"}

	actWords = set(`verify verification verifying confirm login signin sign-in log-in one-time authentication authenticate
		подтвердить подтвердите подтверждения подтверждение войти вход входа
		bestätigen bestätigung anmelden anmeldung verifizieren einloggen
		confirmer confirmez connexion connecter vérifier vérification
		confirmar confirme confirma verificar verificación verificação iniciar entrar
		confermare conferma accedere accesso verificare
		potwierdź potwierdzić zalogować logowania doğrulama doğrulayın giriş
		bevestigen inloggen aanmelden bekräfta logga bekræft bekreft`)
	carryWords = set(`use enter type with using input введите используйте eingeben mit verwenden nutzen geben sie
		utilisez saisissez entrez avec use usa introduce ingresa escribe con digite insira com inserisci usa
		wpisz użyj podaj girin kullanın gebruik voer met ange använd med brug indtast bruk skriv`)
	linkWords = set(`is are was ist lautet est es è é e это jest to är er on yra je η είναι هو 是 为 為 は です`)

	numberLabels = set(`order orders invoice receipt tracking parcel package shipment delivery booking reservation ticket ref
		reference case ending ends card visa mastercard amex account acct iban user customer client member contract policy
		digits flight room gate apartment total amount sum paid balance call phone tel telephone text sms
		confirmation article item sku model year postcode zip stop fax extension ext table seat train bus
		заказ заказа заказу заказом заказе счёт счет счёта счета счету чек чека посылка посылки накладная накладной трек
		бронь брони бронирование бронирования билет билета карта карты карте картой карту оканчивающейся оканчивающаяся
		договор договора договору клиент клиента рейс рейса тел телефон телефону звоните сумма сумму итого баланс обращение обращения заявка заявки индекс № n°
		bestellung bestellnummer auftrag auftragsnummer rechnung rechnungsnummer sendung sendungsnummer paket karte kreditkarte
		endziffern endend endet kundennummer kunde konto kontonummer buchung buchungsnummer ticketnummer vertragsnummer betrag summe telefon
		commande facture colis carte terminant finissant réservation billet compte client dossier montant téléphone
		pedido factura fatura envío envio paquete encomenda tarjeta cartão terminada terminado termina final cuenta conta reserva billete importe valor teléfono telefone
		ordine fattura spedizione pacco carta terminante prenotazione biglietto conto cliente importo telefono
		zamówienie zamówienia faktura faktury przesyłka przesyłki karta kończąca konto rezerwacja kwota
		sipariş siparişiniz fatura kargo kart kartınız biten hesap rezervasyon tutar
		bestelling bestelnummer factuur pakket pas eindigend rekening boeking bedrag
		beställning ordernummer kort slutar bokning ordre pakke kortet`)
	labelParts  = []string{"订单", "訂單", "单号", "單號", "尾号", "尾號", "卡号", "金额", "金額", "注文", "伝票", "末尾", "予約", "주문", "송장", "카드", "끝자리", "금액", "电话", "電話", "전화"}
	labelLinks  = set(`number numbers no nr num id in on of the at n nº номер на в für auf en por su nummer número numero numéro numer numarası numaranız 号 號 番号 번호`)
	currencies  = set(`usd eur gbp rub uah kzt pln czk sek nok dkk chf try jpy cny krw inr brl mxn cad aud rs inr р руб рублей рубля рубль грн тенге тг zł zl kr kč tl lei ft euro euros dollars dollar pounds yen won`)
	units       = set(`minutes minute min mins hours hour days day seconds sec points miles km kg pcs people users items words минут минуты мин часов часа дней баллов бонусов minuten stunden tage punkte minutos horas días puntos puntos minuti ore giorni punti jours heures points minut godzin dakika saat gün puan`)
	moneyParts  = []string{"円", "元", "원", "块", "塊", "分", "秒", "天", "日", "年", "月", "분", "일", "년"}
	targetWords = set(`to until till bis до`)
	offerWords  = set(`off discount coupon promo promotion checkout sale voucher скидка скидку скидки скидкой rabatt gutschein remise réduction descuento desconto sconto zniżka indirim korting`)
	shortenings = set(`no nr ref rs tel num ext art str acct тел руб ул д стр г n nº`)
)

func isCode(w string, prev, next string) bool {
	if otherCodes[w] || codeKinds[prev] || codeKindsAfter[next] || strings.HasPrefix(next, "promo") {
		return false
	}
	return codeNouns[w] || containsPart(w, codeParts) ||
		slices.ContainsFunc(codeEndings, func(e string) bool { return strings.HasSuffix(w, e) })
}

func isLabel(w string) bool { return numberLabels[w] || otherCodes[w] || containsPart(w, labelParts) }

func containsPart(w string, parts []string) bool {
	return w != "" && w[0] >= 0x80 && containsAny(w, parts)
}
