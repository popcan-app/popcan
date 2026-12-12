package barcode

import (
	"cmp"
	"errors"
	"image"
	"math"
	"slices"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/aztec"
	"github.com/makiuchi-d/gozxing/datamatrix"
	multiqr "github.com/makiuchi-d/gozxing/multi/qrcode"
	"github.com/makiuchi-d/gozxing/oned"
	"github.com/makiuchi-d/gozxing/qrcode"
	qrdecoder "github.com/makiuchi-d/gozxing/qrcode/decoder"
	"golang.org/x/image/draw"
)

const (
	MaxScanSide   = 8192
	MaxScanPixels = 40_000_000
	MaxFound      = 32
	scanSide      = 1600
	perReader     = 6
)

var ErrImage = errors.New("barcode: image too large or empty")

type Bounds struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

type Found struct {
	Format  Format `json:"format"`
	Text    string `json:"text"`
	Version int    `json:"version,omitempty"`
	ECLevel string `json:"ecLevel,omitempty"`
	Bounds  Bounds `json:"bounds"`
}

var zxingFormats = map[gozxing.BarcodeFormat]Format{
	gozxing.BarcodeFormat_QR_CODE:     QR,
	gozxing.BarcodeFormat_AZTEC:       Aztec,
	gozxing.BarcodeFormat_DATA_MATRIX: DataMatrix,
	gozxing.BarcodeFormat_PDF_417:     PDF417,
	gozxing.BarcodeFormat_EAN_8:       EAN8,
	gozxing.BarcodeFormat_EAN_13:      EAN13,
	gozxing.BarcodeFormat_UPC_A:       UPCA,
	gozxing.BarcodeFormat_UPC_E:       UPCE,
	gozxing.BarcodeFormat_CODE_39:     Code39,
	gozxing.BarcodeFormat_CODE_93:     Code93,
	gozxing.BarcodeFormat_CODE_128:    Code128,
	gozxing.BarcodeFormat_ITF:         ITF,
	gozxing.BarcodeFormat_CODABAR:     Codabar,
}

func Scan(img image.Image) ([]Found, error) {
	if img == nil {
		return nil, ErrImage
	}
	r := img.Bounds()
	if r.Empty() || r.Dx() > MaxScanSide || r.Dy() > MaxScanSide || r.Dx()*r.Dy() > MaxScanPixels {
		return nil, ErrImage
	}
	gray, f := grayscale(img)
	var found []Found
	for _, invert := range []bool{false, true} {
		if invert && len(found) > 0 {
			break
		}
		found = append(found, scanGray(gray, invert, f, r)...)
	}
	return merge(dropInside(found)), nil
}

func twoD(f Format) bool { return f == QR || f == Aztec || f == DataMatrix || f == PDF417 }

func dropInside(found []Found) []Found {
	return slices.DeleteFunc(found, func(c Found) bool {
		if twoD(c.Format) {
			return false
		}
		cx, cy := c.Bounds.X+c.Bounds.W/2, c.Bounds.Y+c.Bounds.H/2
		return slices.ContainsFunc(found, func(o Found) bool {
			b := o.Bounds
			return twoD(o.Format) && cx >= b.X && cx < b.X+b.W && cy >= b.Y && cy < b.Y+b.H
		})
	})
}

func grayscale(img image.Image) (*image.Gray, float64) {
	r := img.Bounds()
	f := 1.0
	if side := max(r.Dx(), r.Dy()); side > scanSide {
		f = float64(scanSide) / float64(side)
	}
	dst := image.NewGray(image.Rect(0, 0, max(1, int(float64(r.Dx())*f)), max(1, int(float64(r.Dy())*f))))
	if f == 1 {
		draw.Draw(dst, dst.Bounds(), img, r.Min, draw.Src)
	} else {
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, r, draw.Src, nil)
	}
	return dst, f
}

func scanGray(gray *image.Gray, invert bool, f float64, frame image.Rectangle) []Found {
	toImage := func(p gozxing.ResultPoint) (float64, float64) {
		return float64(frame.Min.X) + p.GetX()/f, float64(frame.Min.Y) + p.GetY()/f
	}
	hints := map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true}
	base := image.NewGray(gray.Bounds())
	copy(base.Pix, gray.Pix)
	var out []Found
	for _, res := range decodeMulti(gray, invert, hints) {
		out = append(out, convert(res, toImage, frame))
		blank(base, res, invert)
	}
	work := image.NewGray(gray.Bounds())
	for _, reader := range readers(len(out) == 0, hints) {
		copy(work.Pix, base.Pix)
		for range perReader {
			res := decodeOne(reader, work, invert, hints)
			if res == nil {
				break
			}
			c := convert(res, toImage, frame)
			out = append(out, c)
			if twoD(c.Format) {
				blank(base, res, invert)
			}
			if len(out) >= MaxFound || !blank(work, res, invert) {
				break
			}
		}
		if len(out) >= MaxFound {
			break
		}
	}
	return out
}

func bitmap(gray *image.Gray, invert bool) *gozxing.BinaryBitmap {
	lum := gozxing.NewLuminanceSourceFromImage(gray)
	if invert {
		lum = gozxing.NewInvertedLuminanceSource(lum)
	}
	bmp, err := gozxing.NewBinaryBitmap(gozxing.NewHybridBinarizer(lum))
	if err != nil {
		return nil
	}
	return bmp
}

func decodeMulti(gray *image.Gray, invert bool, hints map[gozxing.DecodeHintType]any) (out []*gozxing.Result) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	bmp := bitmap(gray, invert)
	if bmp == nil {
		return nil
	}
	rs, err := multiqr.NewQRCodeMultiReader().DecodeMultiple(bmp, hints)
	if err != nil {
		return nil
	}
	return rs
}

func decodeOne(reader gozxing.Reader, gray *image.Gray, invert bool, hints map[gozxing.DecodeHintType]any) (out *gozxing.Result) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	bmp := bitmap(gray, invert)
	if bmp == nil {
		return nil
	}
	res, err := reader.Decode(bmp, hints)
	if err != nil {
		return nil
	}
	return res
}

func readers(withQR bool, hints map[gozxing.DecodeHintType]any) []gozxing.Reader {
	list := []gozxing.Reader{
		datamatrix.NewDataMatrixReader(),
		aztec.NewAztecReader(),
		oned.NewMultiFormatUPCEANReader(hints),
		oned.NewCode128Reader(),
		oned.NewCode39Reader(),
		oned.NewCode93Reader(),
		oned.NewITFReader(),
		oned.NewCodaBarReader(),
	}
	if withQR {
		list = append([]gozxing.Reader{qrcode.NewQRCodeReader()}, list...)
	}
	return list
}

func pointsRect(res *gozxing.Result) (image.Rectangle, bool) {
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range res.GetResultPoints() {
		if p == nil {
			continue
		}
		minX, minY = math.Min(minX, p.GetX()), math.Min(minY, p.GetY())
		maxX, maxY = math.Max(maxX, p.GetX()), math.Max(maxY, p.GetY())
	}
	if math.IsInf(minX, 0) || math.IsNaN(minX+minY+maxX+maxY) {
		return image.Rectangle{}, false
	}
	return image.Rect(int(minX), int(minY), int(math.Ceil(maxX)), int(math.Ceil(maxY))), true
}

func blank(gray *image.Gray, res *gozxing.Result, invert bool) bool {
	r, ok := pointsRect(res)
	if !ok {
		return false
	}
	padX, padY := max(8, r.Dx()/4), max(8, r.Dy()/4)
	if r.Dy() < r.Dx()/8 {
		padY = max(16, r.Dx()/3)
	}
	r = image.Rect(r.Min.X-padX, r.Min.Y-padY, r.Max.X+padX, r.Max.Y+padY).Intersect(gray.Bounds())
	if r.Empty() {
		return false
	}
	fill := uint8(0xff)
	if invert {
		fill = 0
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := gray.Pix[y*gray.Stride+r.Min.X : y*gray.Stride+r.Max.X]
		for i := range row {
			row[i] = fill
		}
	}
	return true
}

func convert(res *gozxing.Result, toImage func(gozxing.ResultPoint) (float64, float64), frame image.Rectangle) Found {
	c := Found{Format: zxingFormats[res.GetBarcodeFormat()], Text: res.GetText()}
	if c.Format == "" {
		c.Format = Format(res.GetBarcodeFormat().String())
	}
	if c.Format == EAN13 && len(c.Text) == 13 && c.Text[0] == '0' {
		c.Format, c.Text = UPCA, c.Text[1:]
	}
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range res.GetResultPoints() {
		if p == nil {
			continue
		}
		x, y := toImage(p)
		minX, minY, maxX, maxY = math.Min(minX, x), math.Min(minY, y), math.Max(maxX, x), math.Max(maxY, y)
	}
	if !math.IsInf(minX, 0) && !math.IsNaN(minX+minY+maxX+maxY) {
		c.Bounds = Bounds{int(minX), int(minY), max(1, int(math.Ceil(maxX-minX))), max(1, int(math.Ceil(maxY-minY)))}
	}
	if ec, ok := res.GetResultMetadata()[gozxing.ResultMetadataType_ERROR_CORRECTION_LEVEL].(string); ok && (c.Format == QR || c.Format == Aztec) {
		c.ECLevel = ec
	}
	if c.Format == QR {
		c.Version = qrVersion(c.ECLevel, len(res.GetRawBytes()))
		c.Bounds = finderToEdges(c.Bounds, c.Version)
	}
	if !twoD(c.Format) {
		c.Bounds = lineToBox(c.Bounds, frame)
	}
	return c
}

func lineToBox(b Bounds, frame image.Rectangle) Bounds {
	r := image.Rect(b.X, b.Y, b.X+b.W, b.Y+b.H)
	if b.W >= b.H {
		pad := b.W / 3
		r.Min.Y, r.Max.Y = r.Min.Y-pad, r.Max.Y+pad
	} else {
		pad := b.H / 3
		r.Min.X, r.Max.X = r.Min.X-pad, r.Max.X+pad
	}
	r = r.Intersect(frame)
	if r.Empty() {
		return b
	}
	return Bounds{r.Min.X, r.Min.Y, r.Dx(), r.Dy()}
}

func qrVersion(ecLevel string, dataCodewords int) int {
	level, err := qrdecoder.ErrorCorrectionLevel_ValueOf(ecLevel)
	if err != nil || dataCodewords == 0 {
		return 0
	}
	for n := 1; n <= MaxQRVersion; n++ {
		v, err := qrdecoder.Version_GetVersionForNumber(n)
		if err != nil {
			return 0
		}
		if v.GetTotalCodewords()-v.GetECBlocksForLevel(level).GetTotalECCodewords() == dataCodewords {
			return n
		}
	}
	return 0
}

func finderToEdges(b Bounds, version int) Bounds {
	if version == 0 {
		return b
	}
	span := float64(17 + 4*version - 7)
	px, py := int(math.Round(3.5*float64(b.W)/span)), int(math.Round(3.5*float64(b.H)/span))
	return Bounds{b.X - px, b.Y - py, b.W + 2*px, b.H + 2*py}
}

func merge(found []Found) []Found {
	out := []Found{}
	for _, c := range found {
		if slices.ContainsFunc(out, func(o Found) bool { return o.Format == c.Format && o.Text == c.Text && near(o.Bounds, c.Bounds) }) {
			continue
		}
		out = append(out, c)
		if len(out) == MaxFound {
			break
		}
	}
	slices.SortStableFunc(out, func(a, b Found) int {
		return cmp.Or(cmp.Compare(a.Bounds.Y, b.Bounds.Y), cmp.Compare(a.Bounds.X, b.Bounds.X), cmp.Compare(a.Format, b.Format), cmp.Compare(a.Text, b.Text))
	})
	return out
}

func near(a, b Bounds) bool {
	ax, ay := a.X+a.W/2, a.Y+a.H/2
	bx, by := b.X+b.W/2, b.Y+b.H/2
	tol := max(a.W, a.H, b.W, b.H, 16)
	return abs(ax-bx) <= tol && abs(ay-by) <= tol
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
