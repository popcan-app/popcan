package local

// Ship makes image and list those of this release until the answer is called.
func Ship(image string, list []byte) func() {
	oldImage, old := Image, shippedList
	l, err := ParseList(list)
	if err != nil {
		panic(err)
	}
	Image, shippedList = image, func() (*List, error) { return l, nil }
	return func() { Image, shippedList = oldImage, old }
}

// Spare sets how much must stay free until the answer is called.
func Spare(n int64) func() {
	old := spareRoom
	spareRoom = n
	return func() { spareRoom = old }
}
