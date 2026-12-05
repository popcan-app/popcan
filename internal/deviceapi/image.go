package deviceapi

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
)

const maxPixels = 8192 * 8192

func ToJPEG(data []byte, quality int) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixels {
		return nil, ErrProtocol
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrProtocol
	}
	if quality < 1 || quality > 100 {
		quality = 75
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, ErrProtocol
	}
	return buf.Bytes(), nil
}

func PNGSize(data []byte) (image.Point, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixels {
		return image.Point{}, ErrProtocol
	}
	return image.Point{X: cfg.Width, Y: cfg.Height}, nil
}
