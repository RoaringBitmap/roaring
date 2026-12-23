package roaring

import "github.com/RoaringBitmap/roaring/v2/internal"

func init() {
	internal.ValidateSerialized = func(buf []byte) (size, containers int, err error) {
		hdr, err := parseAndValidateBuffer(buf)
		return hdr.consumed, hdr.size, err
	}
	internal.OrSerialized = func(rb any, buf []byte) {
		withValidatedBuffer(rb, buf, (*roaringArray).orFromValidatedBuffer)
	}
	internal.AndSerialized = func(rb any, buf []byte) {
		withValidatedBuffer(rb, buf, (*roaringArray).andFromValidatedBuffer)
	}
	internal.AndNotSerialized = func(rb any, buf []byte) {
		withValidatedBuffer(rb, buf, (*roaringArray).andNotFromValidatedBuffer)
	}
	internal.XorSerialized = func(rb any, buf []byte) {
		withValidatedBuffer(rb, buf, (*roaringArray).xorFromValidatedBuffer)
	}
}

func withValidatedBuffer(rb any, buf []byte, op func(ra *roaringArray, buf []byte, hdr parsedBufferHeader)) {
	hdr, err := parseBufferHeader(buf)
	if err != nil {
		panic(err) // the buffer was not validated, or it was modified since
	}
	op(&rb.(*Bitmap).highlowcontainer, buf, hdr)
}
