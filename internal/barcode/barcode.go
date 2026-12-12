package barcode

import (
	"errors"
	"image"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	bb "github.com/boombuler/barcode"
	"github.com/boombuler/barcode/aztec"
	"github.com/boombuler/barcode/codabar"
	"github.com/boombuler/barcode/code128"
	"github.com/boombuler/barcode/code39"
	"github.com/boombuler/barcode/code93"
	"github.com/boombuler/barcode/datamatrix"
	"github.com/boombuler/barcode/ean"
	"github.com/boombuler/barcode/pdf417"
	"github.com/boombuler/barcode/twooffive"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/oned"
	"github.com/makiuchi-d/gozxing/qrcode"
)

type Format string

const (
	QR         Format = "qr"
	Aztec      Format = "aztec"
	PDF417     Format = "pdf417"
	DataMatrix Format = "datamatrix"
	Code128    Format = "code128"
	Code39     Format = "code39"
	Code93     Format = "code93"
	EAN13      Format = "ean13"
	EAN8       Format = "ean8"
	UPCA       Format = "upca"
	UPCE       Format = "upce"
	ITF        Format = "itf"
	Codabar    Format = "codabar"
)

var Formats = []Format{QR, Aztec, PDF417, DataMatrix, Code128, Code39, Code93, EAN13, EAN8, UPCA, UPCE, ITF, Codabar}

var ECLevels = []string{"L", "M", "Q", "H"}

const (
	MaxModules    = 177
	MaxBars       = 1024
	MaxBarWidth   = 8
	MaxText2D     = 3000
	MaxTextLinear = 80
	MaxQRVersion  = 40
)

var (
	ErrFormat   = errors.New("unknown format")
	ErrEmpty    = errors.New("empty text")
	ErrCharset  = errors.New("character not allowed")
	ErrLength   = errors.New("wrong length")
	ErrCheck    = errors.New("wrong check digit")
	ErrOption   = errors.New("invalid option")
	ErrTooLarge = errors.New("the text does not fit")
)

type Error struct {
	Format Format
	Err    error
	Hint   string
}

func (e *Error) Error() string {
	s := "barcode: " + string(e.Format) + ": " + e.Err.Error()
	if e.Hint != "" {
		s += " (" + e.Hint + ")"
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

type Options struct {
	ECLevel string `json:"ecLevel,omitempty"`
	Version int    `json:"version,omitempty"`
}

type Code struct {
	Format  Format   `json:"format"`
	Modules []string `json:"modules,omitempty"`
	Bars    []int    `json:"bars,omitempty"`
	Version int      `json:"version,omitempty"`
	ECLevel string   `json:"ecLevel,omitempty"`
}

func (c Code) Kind() string {
	if c.Bars != nil {
		return "barcode"
	}
	return "qr"
}

func (c Code) Matrix() [][]bool {
	out := make([][]bool, len(c.Modules))
	for y, row := range c.Modules {
		out[y] = make([]bool, len(row))
		for x := range len(row) {
			out[y][x] = row[x] == '1'
		}
	}
	return out
}

func Linear(f Format) bool {
	switch f {
	case QR, Aztec, PDF417, DataMatrix:
		return false
	}
	return true
}

func Encode(format Format, text string, opts Options) (Code, error) {
	fail := func(err error, hint string) (Code, error) {
		return Code{}, &Error{Format: format, Err: err, Hint: hint}
	}
	if !slices.Contains(Formats, format) {
		return fail(ErrFormat, "")
	}
	if text == "" {
		return fail(ErrEmpty, "")
	}
	if format != QR && (opts.ECLevel != "" || opts.Version != 0) {
		return fail(ErrOption, "ecLevel and version apply to qr only")
	}
	if Linear(format) {
		if len(text) > MaxTextLinear {
			return fail(ErrLength, "at most 80 characters")
		}
		text, err := checkLinear(format, text)
		if err != nil {
			return Code{}, err
		}
		return encodeLinear(format, text)
	}
	if len(text) > MaxText2D {
		return fail(ErrTooLarge, "at most 3000 bytes")
	}
	if !utf8.ValidString(text) {
		return fail(ErrCharset, "UTF-8 text")
	}
	if format != QR && !printable(text, true) {
		return fail(ErrCharset, "printable ASCII")
	}
	switch format {
	case QR:
		return encodeQR(text, opts)
	case Aztec:
		bc, err := aztec.Encode([]byte(text), 23, 0)
		if err != nil {
			return fail(ErrTooLarge, "")
		}
		return matrix(format, bc)
	case PDF417:
		bc, err := pdf417.Encode(text, 2)
		if err != nil {
			return fail(ErrTooLarge, "")
		}
		return matrix(format, bc)
	default:
		bc, err := datamatrix.Encode(text)
		if err != nil {
			return fail(ErrTooLarge, "")
		}
		return matrix(format, bc)
	}
}

func printable(s string, newline bool) bool {
	for i := range len(s) {
		c := s[i]
		if (c < 0x20 || c > 0x7e) && (!newline || c != '\n') {
			return false
		}
	}
	return true
}

func encodeQR(text string, opts Options) (Code, error) {
	fail := func(err error, hint string) (Code, error) { return Code{}, &Error{Format: QR, Err: err, Hint: hint} }
	level := opts.ECLevel
	if level == "" {
		level = "M"
	}
	if !slices.Contains(ECLevels, level) {
		return fail(ErrOption, "ecLevel is L, M, Q or H")
	}
	if opts.Version < 0 || opts.Version > MaxQRVersion {
		return fail(ErrOption, "version is 1 to 40, or 0 for the smallest that fits")
	}
	hints := map[gozxing.EncodeHintType]any{
		gozxing.EncodeHintType_MARGIN:           0,
		gozxing.EncodeHintType_ERROR_CORRECTION: level,
	}
	if !printable(text, false) {
		hints[gozxing.EncodeHintType_CHARACTER_SET] = "UTF-8"
	}
	if opts.Version > 0 {
		hints[gozxing.EncodeHintType_QR_VERSION] = opts.Version
	}
	bm, err := encodeZXing(qrcode.NewQRCodeWriter(), text, gozxing.BarcodeFormat_QR_CODE, hints)
	if err != nil {
		return fail(ErrTooLarge, "")
	}
	side := bm.GetWidth()
	rows := make([]string, side)
	var b strings.Builder
	for y := range side {
		b.Reset()
		for x := range side {
			b.WriteByte(bit(bm.Get(x, y)))
		}
		rows[y] = b.String()
	}
	return Code{Format: QR, Modules: rows, Version: (side - 17) / 4, ECLevel: level}, nil
}

func encodeZXing(w gozxing.Writer, text string, f gozxing.BarcodeFormat, hints map[gozxing.EncodeHintType]any) (bm *gozxing.BitMatrix, err error) {
	defer func() {
		if recover() != nil {
			bm, err = nil, ErrTooLarge
		}
	}()
	return w.Encode(text, f, 0, 0, hints)
}

func bit(dark bool) byte {
	if dark {
		return '1'
	}
	return '0'
}

func dark(img image.Image, x, y int) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return r+g+b < 3*0x8000
}

func matrix(format Format, bc bb.Barcode) (Code, error) {
	r := bc.Bounds()
	if r.Dx() <= 0 || r.Dy() <= 0 || r.Dx() > MaxModules || r.Dy() > MaxModules {
		return Code{}, &Error{Format: format, Err: ErrTooLarge, Hint: "more than 177 modules a side"}
	}
	rows := make([]string, r.Dy())
	var b strings.Builder
	for y := range r.Dy() {
		b.Reset()
		for x := range r.Dx() {
			b.WriteByte(bit(dark(bc, r.Min.X+x, r.Min.Y+y)))
		}
		rows[y] = b.String()
	}
	return Code{Format: format, Modules: rows}, nil
}

const (
	digits       = "0123456789"
	code39Chars  = digits + "ABCDEFGHIJKLMNOPQRSTUVWXYZ-. $/+%"
	codabarChars = digits + "-$:/.+"
	codabarGuard = "ABCD"
	minCodabar   = 2
	minITF       = 6
)

func only(s, set string) bool {
	for i := range len(s) {
		if !strings.ContainsRune(set, rune(s[i])) {
			return false
		}
	}
	return true
}

func checkLinear(format Format, text string) (string, error) {
	fail := func(err error, hint string) (string, error) { return "", &Error{Format: format, Err: err, Hint: hint} }
	switch format {
	case Code128, Code93:
		if !printable(text, false) {
			return fail(ErrCharset, "printable ASCII")
		}
	case Code39:
		if !only(text, code39Chars) {
			return fail(ErrCharset, "digits, capital letters, space and -.$/+%")
		}
	case Codabar:
		guarded := len(text) >= 2 && strings.ContainsRune(codabarGuard, rune(text[0])) && strings.ContainsRune(codabarGuard, rune(text[len(text)-1]))
		payload := text
		if guarded {
			payload = text[1 : len(text)-1]
		}
		if !only(payload, codabarChars) {
			return fail(ErrCharset, "digits and -$:/.+, optionally between A-D guards")
		}
		if len(payload) < minCodabar {
			return fail(ErrLength, "at least 2 characters")
		}
		if guarded {
			return text, nil
		}
		return "A" + text + "A", nil
	case ITF:
		if !only(text, digits) {
			return fail(ErrCharset, "digits")
		}
		if len(text)%2 != 0 || len(text) < minITF {
			return fail(ErrLength, "an even number of digits, at least 6")
		}
	case EAN13, EAN8, UPCA, UPCE:
		return checkGTIN(format, text)
	}
	return text, nil
}

var gtinLengths = map[Format][2]int{EAN13: {12, 13}, EAN8: {7, 8}, UPCA: {11, 12}, UPCE: {7, 8}}

func checkGTIN(format Format, text string) (string, error) {
	n := gtinLengths[format]
	if !only(text, digits) {
		return "", &Error{Format: format, Err: ErrCharset, Hint: "digits"}
	}
	if len(text) != n[0] && len(text) != n[1] {
		return "", &Error{Format: format, Err: ErrLength, Hint: lengthHint(n)}
	}
	if format == UPCE && text[0] != '0' && text[0] != '1' {
		return "", &Error{Format: format, Err: ErrCharset, Hint: "the number system digit is 0 or 1"}
	}
	body := text[:n[0]]
	payload := body
	if format == UPCE {
		payload = upceToUPCA(body)
	}
	check := checkDigit(payload)
	if len(text) == n[1] && text[n[0]] != check {
		return "", &Error{Format: format, Err: ErrCheck}
	}
	return body + string(check), nil
}

func lengthHint(n [2]int) string {
	return strconv.Itoa(n[0]) + " digits, or " + strconv.Itoa(n[1]) + " with the check digit"
}

func checkDigit(payload string) byte {
	sum := 0
	for i := range len(payload) {
		d := int(payload[len(payload)-1-i] - '0')
		if i%2 == 0 {
			d *= 3
		}
		sum += d
	}
	return byte('0' + (10-sum%10)%10)
}

func upceToUPCA(upce string) string {
	sys, d := upce[:1], upce[1:7]
	var mfr, item string
	switch last := d[5]; last {
	case '0', '1', '2':
		mfr, item = d[0:2]+string(last)+"00", "00"+d[2:5]
	case '3':
		mfr, item = d[0:3]+"00", "000"+d[3:5]
	case '4':
		mfr, item = d[0:4]+"0", "0000"+d[4:5]
	default:
		mfr, item = d[0:5], "0000"+string(last)
	}
	return sys + mfr + item
}

func encodeLinear(format Format, text string) (Code, error) {
	var (
		bc  bb.Barcode
		err error
	)
	switch format {
	case Code128:
		bc, err = code128.Encode(text)
	case Code39:
		bc, err = code39.Encode(text, false, false)
	case Code93:
		bc, err = code93.Encode(text, true, true)
	case Codabar:
		bc, err = codabar.Encode(text)
	case ITF:
		bc, err = twooffive.Encode(text, true)
	case EAN13, EAN8:
		bc, err = ean.Encode(text)
	case UPCA:
		bc, err = ean.Encode("0" + text)
	case UPCE:
		return upce(text)
	}
	if err != nil {
		return Code{}, &Error{Format: format, Err: ErrCharset}
	}
	mods := make([]bool, bc.Bounds().Dx())
	for x := range mods {
		mods[x] = dark(bc, bc.Bounds().Min.X+x, bc.Bounds().Min.Y)
	}
	return bars(format, mods)
}

func upce(text string) (Code, error) {
	bm, err := encodeZXing(oned.NewUPCEWriter(), text, gozxing.BarcodeFormat_UPC_E, map[gozxing.EncodeHintType]any{gozxing.EncodeHintType_MARGIN: 0})
	if err != nil {
		return Code{}, &Error{Format: UPCE, Err: ErrCharset}
	}
	mods := make([]bool, bm.GetWidth())
	for x := range mods {
		mods[x] = bm.Get(x, 0)
	}
	return bars(UPCE, mods)
}

func bars(format Format, mods []bool) (Code, error) {
	start := slices.Index(mods, true)
	end := len(mods)
	for end > 0 && !mods[end-1] {
		end--
	}
	if start < 0 {
		return Code{}, &Error{Format: format, Err: ErrCharset}
	}
	var out []int
	run, cur := 0, true
	for _, m := range mods[start:end] {
		if m == cur {
			run++
			continue
		}
		out = append(out, run)
		run, cur = 1, m
	}
	out = append(out, run)
	if len(out) > MaxBars || slices.Max(out) > MaxBarWidth {
		return Code{}, &Error{Format: format, Err: ErrTooLarge, Hint: "more than 1024 bars"}
	}
	return Code{Format: format, Bars: out}, nil
}
