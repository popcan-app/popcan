# barcode

QR codes and barcodes: `Encode` draws one, `Scan` reads every code in an image. Pure functions, no I/O, safe for concurrent use.

## Encode

`Encode(format, text, Options{ECLevel, Version})` returns a `Code` in the shapes of the label kit's widget schema (`WidgetCodeDef`, `code-matrix.ts`):

- 2D formats (`qr`, `aztec`, `pdf417`, `datamatrix`; `Kind()` is `qr`) give `modules`: rows of `0` and `1`, all the same length, at most 177 a side (`MaxModules`). `Matrix()` gives the same as booleans.
- Linear formats (`code128`, `code39`, `code93`, `ean13`, `ean8`, `upca`, `upce`, `itf`, `codabar`; `Kind()` is `barcode`) give `bars`: widths in modules, bar first, alternating bar and space, starting and ending with a bar, at most 1024 entries (`MaxBars`), each 1 to 8 (`MaxBarWidth`). Quiet zones are not included.
- `qr` takes `ecLevel` `L`, `M`, `Q` or `H` (default `M`) and `version` 1 to 40 (0: the smallest that fits); the result names both. Text that is not printable ASCII is encoded as UTF-8 with an ECI header. Other formats refuse these options.
- Text: 2D formats take at most 3000 bytes; `aztec`, `pdf417` and `datamatrix` printable ASCII and newlines only, `qr` any UTF-8. Linear formats take at most 80 characters: `code128` and `code93` printable ASCII, `code39` digits, capitals, space and `-.$/+%`, `itf` an even number of digits, at least 6, `codabar` at least 2 of digits and `-$:/.+` (wrapped in `A…A` unless the text brings its own `A`–`D` guards); the minimums are what the readers accept, so every code `Encode` draws scans back. `ean13`, `ean8`, `upca` and `upce` take their digits with or without the check digit (12/13, 7/8, 11/12, 7/8); a wrong check digit is refused, a missing one is added. `upce` starts with number system 0 or 1. `upca` is drawn as the EAN-13 with a leading 0, which is the same symbol.
- A refusal is a `*Error` with the format, a sentinel (`ErrFormat`, `ErrEmpty`, `ErrCharset`, `ErrLength`, `ErrCheck`, `ErrOption`, `ErrTooLarge`) and a hint for the caller; it never carries the text (SEC-3).
- `pdf417` comes out as wide as the encoder's column choice makes it, so only short text fits the 177-module cap.

Libraries: `github.com/boombuler/barcode` (MIT) draws every format but `qr` and `upce`, which `github.com/makiuchi-d/gozxing` (Apache-2.0) writes, because only it fixes a QR version and only it writes UPC-E.

## Scan

`Scan(img)` reads untrusted images (SEC-2) with gozxing and returns up to 32 codes (`MaxFound`), each with `format`, `text`, `bounds` in pixels of the image and, for `qr`, `version` and `ecLevel` (`aztec` reports `ecLevel` as the percentage of error correction words, for example `47%`; other formats have none).

- Images over 8192 px a side or 40 megapixels and empty images are refused (`ErrImage`); larger frames are scaled to 1600 px on the longest side before decoding, and bounds are given back in the original pixels.
- Several QR codes are read at once; for every other reader a found code is blanked and the reader runs again, up to 6 times, so several codes of one format are found too. When nothing is found the inverted image is tried (light codes on dark).
- 2D codes are blanked before the linear readers run, and a linear code whose centre lies inside a 2D code is dropped, because module patterns can decode as a valid EAN-8 or ITF.
- Bounds of a linear code are the scan line padded to a third of its width (or height, read rotated) on each side, within the image, since the readers report only the line's two ends.
- The QR version comes from the count of data codewords for the reported error correction level, which is unique for each version.
- An EAN-13 that starts with 0 is reported as the `upca` it is. Codabar text comes without its start and stop characters.
- `pdf417` is not read: gozxing has no PDF417 reader.
- A panicking decoder counts as nothing found (SEC-10). Output order is by position, then format and text.

`FuzzScan` and `FuzzEncode` are the fuzz targets.
