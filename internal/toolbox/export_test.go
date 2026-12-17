package toolbox

var Lines = lines

func ParseURI(s string) error {
	_, err := parseURI(s)
	return err
}

func Framed(text string) string { return framed(frameFile, text) }
