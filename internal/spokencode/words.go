package spokencode

import "strings"

type language struct {
	digits map[string]byte
	many   map[string]byte
	times  map[string]int
	number map[string]bool
	and    map[string]bool
	ending []string
}

func (l language) isNumber(w string) bool {
	if l.number[w] {
		return true
	}
	for _, e := range l.ending {
		if strings.HasSuffix(w, e) {
			return true
		}
	}
	return false
}

func table(lines string) map[string]byte {
	out := map[string]byte{}
	for line := range strings.Lines(lines) {
		f := strings.Fields(line)
		for i := 1; i < len(f); i++ {
			out[f[i]] = f[0][0]
		}
	}
	return out
}

func set(words string) map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsSeq(words) {
		out[w] = true
	}
	return out
}

var languages = map[string]language{
	"en": {
		digits: table(`0 zero oh o nought naught
			1 one
			2 two
			3 three
			4 four
			5 five fife
			6 six
			7 seven
			8 eight
			9 nine niner`),
		many: table(`0 zeros zeroes ohs
			1 ones
			2 twos
			3 threes
			4 fours
			5 fives
			6 sixes
			7 sevens
			8 eights
			9 nines`),
		times:  map[string]int{"double": 2, "triple": 3, "treble": 3},
		number: set(`ten eleven twelve twenty thirty forty fifty sixty seventy eighty ninety hundred thousand million`),
		and:    set(`and`),
		ending: []string{"teen"},
	},
	"de": {
		digits: table(`0 null
			1 eins
			2 zwei zwo
			3 drei
			4 vier
			5 fünf
			6 sechs
			7 sieben
			8 acht
			9 neun`),
		many:   table(`0 nullen`),
		times:  map[string]int{"doppel": 2, "doppelt": 2, "doppelte": 2, "dreifach": 3},
		number: set(`elf zwölf tausend million`),
		and:    set(`und`),
		ending: []string{"zehn", "zig", "dreißig", "dreissig", "hundert", "tausend"},
	},
	"es": {
		digits: table(`0 cero
			1 uno una un
			2 dos
			3 tres
			4 cuatro
			5 cinco
			6 seis
			7 siete
			8 ocho
			9 nueve`),
		many:  table(`0 ceros`),
		times: map[string]int{"doble": 2, "triple": 3},
		number: set(`diez once doce trece catorce quince veinte treinta cuarenta cincuenta sesenta setenta ochenta noventa
			cien ciento mil millón dieciséis diecisiete dieciocho diecinueve veintiuno veintiún veintidós veintitrés
			veinticuatro veinticinco veintiséis veintisiete veintiocho veintinueve`),
		and:    set(`y`),
		ending: []string{"cientos"},
	},
	"fr": {
		digits: table(`0 zéro
			1 un une
			2 deux
			3 trois
			4 quatre
			5 cinq
			6 six
			7 sept
			8 huit
			9 neuf`),
		many:   table(`0 zéros`),
		times:  map[string]int{"double": 2, "triple": 3},
		number: set(`dix onze douze treize quatorze quinze seize vingt vingts trente quarante cinquante soixante septante huitante octante nonante cent cents mille million`), //nolint:misspell // words of other languages
		and:    set(`et`),
	},
	"pl": {
		digits: table(`0 zero
			1 jeden jedna jedno
			2 dwa dwie
			3 trzy
			4 cztery
			5 pięć
			6 sześć
			7 siedem
			8 osiem
			9 dziewięć`),
		many:   table(`0 zera`),
		times:  map[string]int{"podwójne": 2, "podwójna": 2, "podwójny": 2, "potrójne": 3, "potrójna": 3},
		number: set(`dziesięć sto dwieście trzysta czterysta tysiąc milion`), //nolint:misspell // words of other languages
		and:    set(`i`),
		ending: []string{"naście", "dzieścia", "dzieści", "dziesiąt", "set"},
	},
	"ru": {
		digits: table(`0 ноль нуль
			1 один одна одно единица
			2 два две двойка
			3 три тройка
			4 четыре четверка
			5 пять пятерка
			6 шесть шестерка
			7 семь семерка
			8 восемь восьмерка
			9 девять девятка`),
		many: table(`0 ноля нуля
			1 единицы
			2 двойки
			3 тройки
			4 четверки
			5 пятерки
			6 шестерки
			7 семерки
			8 восьмерки
			9 девятки`),
		times:  map[string]int{"дважды": 2, "трижды": 3},
		number: set(`десять сорок девяносто сто двести триста четыреста тысяча тысяч миллион`),
		ending: []string{"дцать", "десят", "сот"},
	},
	"uk": {
		digits: table(`0 нуль ноль
			1 один одна одне одиниця
			2 два дві двійка
			3 три трійка
			4 чотири четвірка
			5 пять пятірка
			6 шість шістка
			7 сім сімка
			8 вісім вісімка
			9 девять девятка`),
		many: table(`0 нулі
			1 одиниці
			2 двійки
			3 трійки
			4 четвірки
			5 пятірки
			6 шістки
			7 сімки
			8 вісімки
			9 девятки`),
		times:  map[string]int{"двічі": 2, "тричі": 3},
		number: set(`десять сорок девяносто сто двісті триста чотириста тисяча тисяч мільйон`),
		ending: []string{"дцять", "десят", "сот"},
	},
}
