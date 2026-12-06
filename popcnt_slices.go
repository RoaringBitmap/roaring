package roaring

import "math/bits"

func popcntSliceGo(s []uint64) uint64 {
	cnt := uint64(0)
	for _, x := range s {
		cnt += uint64(bits.OnesCount64(x))
	}
	return cnt
}

func popcntMaskSliceGo(s, m []uint64) uint64 {
	cnt := uint64(0)
	for i := range s {
		cnt += uint64(bits.OnesCount64(s[i] &^ m[i]))
	}
	return cnt
}

func popcntAndSliceGo(s, m []uint64) uint64 {
	cnt := uint64(0)
	for i := range s {
		cnt += uint64(bits.OnesCount64(s[i] & m[i]))
	}
	return cnt
}

func popcntOrSliceGo(s, m []uint64) uint64 {
	cnt := uint64(0)
	for i := range s {
		cnt += uint64(bits.OnesCount64(s[i] | m[i]))
	}
	return cnt
}

func popcntXorSliceGo(s, m []uint64) uint64 {
	cnt := uint64(0)
	for i := range s {
		cnt += uint64(bits.OnesCount64(s[i] ^ m[i]))
	}
	return cnt
}

// popcntRunStartsGo returns the number of run starts (set bits whose preceding
// bit is clear) in s[1:], where s[0] only provides the carry into s[1].
// Blocks of 8 zero words are skipped: OR-ing 8 words is cheaper than
// counting them and, unlike a per-word check, adds no unpredictable branch.
func popcntRunStartsGo(s []uint64) uint64 {
	if len(s) < 2 {
		return 0
	}
	cnt := uint64(0)
	carry := s[0] >> 63 // highest bit of the previous word
	i := 1
	for ; i+8 <= len(s); i += 8 {
		b := s[i : i+8 : i+8]
		if b[0]|b[1]|b[2]|b[3]|b[4]|b[5]|b[6]|b[7] == 0 {
			carry = 0
			continue
		}
		for _, x := range b {
			cnt += uint64(bits.OnesCount64(x &^ (x<<1 | carry)))
			carry = x >> 63
		}
	}
	for _, x := range s[i:] {
		cnt += uint64(bits.OnesCount64(x &^ (x<<1 | carry)))
		carry = x >> 63
	}
	return cnt
}
