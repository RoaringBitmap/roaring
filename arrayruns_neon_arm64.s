// +build arm64,!appengine

//go:build arm64 && !appengine

#include "textflag.h"

// Counts run breaks (s[i] != s[i-1]+1), 8 values at a time. UQSUB(s[i], s[i-1])
// is 1 for a continuation and 0 if s is not sorted and deduplicated (the
// running minimum catches it). Four counters hide latency; the limit is
// checked every CHUNK vectors.

#define CHUNK $32

// Hand-encoded: the Go assembler knows UQSUB and UMINV only since Go 1.27.
// UQSUB Vd.8H, Vn.8H, Vm.8H
#define UQSUB_8H(d, n, m) WORD $(0x6E602C00 | (m<<16) | (n<<5) | d)
// UMINV Hd, Vn.8H
#define UMINV_8H(d, n) WORD $(0x6E71A800 | (n<<5) | d)

// func _arrayRunBreaksNEON(s []uint16, limit int) int
TEXT ·_arrayRunBreaksNEON(SB), NOSPLIT, $0-40
	MOVD s_base+0(FP), R0  // previous values
	MOVD s_len+8(FP), R2
	MOVD limit+24(FP), R3
	MOVD $0, R4            // breaks
	SUB  $1, R2, R2
	LSR  $3, R2, R2        // vectors to process
	CBZ  R2, done
	ADD  $2, R0, R1        // values
	MOVD $1, R5
	VDUP R5, V31.H8        // continuation difference
	VMOVI $255, V30.B16    // minimum difference

chunk:
	MOVD CHUNK, R6
	CMP  R6, R2
	CSEL LT, R2, R6, R6    // vectors in this chunk
	SUB  R6, R2, R2
	LSL  $3, R6, R7        // values in this chunk
	VEOR V24.B16, V24.B16, V24.B16 // continuation counters
	CMP  $4, R6
	BLT  loop1
	VEOR V25.B16, V25.B16, V25.B16
	VEOR V26.B16, V26.B16, V26.B16
	VEOR V27.B16, V27.B16, V27.B16

loop4:
	VLD1.P 64(R1), [V0.H8, V1.H8, V2.H8, V3.H8]
	VLD1.P 64(R0), [V4.H8, V5.H8, V6.H8, V7.H8]
	UQSUB_8H(0, 0, 4)
	UQSUB_8H(1, 1, 5)
	UQSUB_8H(2, 2, 6)
	UQSUB_8H(3, 3, 7)
	VCMEQ V31.H8, V0.H8, V4.H8
	VCMEQ V31.H8, V1.H8, V5.H8
	VCMEQ V31.H8, V2.H8, V6.H8
	VCMEQ V31.H8, V3.H8, V7.H8
	VSUB  V4.H8, V24.H8, V24.H8
	VSUB  V5.H8, V25.H8, V25.H8
	VSUB  V6.H8, V26.H8, V26.H8
	VSUB  V7.H8, V27.H8, V27.H8
	VUMIN V1.H8, V0.H8, V0.H8
	VUMIN V3.H8, V2.H8, V2.H8
	VUMIN V2.H8, V0.H8, V0.H8
	VUMIN V0.H8, V30.H8, V30.H8
	SUB   $4, R6, R6
	CMP   $4, R6
	BGE   loop4
	VADD  V25.H8, V24.H8, V24.H8
	VADD  V27.H8, V26.H8, V26.H8
	VADD  V26.H8, V24.H8, V24.H8
	CBZ   R6, sum

loop1:
	VLD1.P 16(R1), [V0.H8]
	VLD1.P 16(R0), [V4.H8]
	UQSUB_8H(0, 0, 4)
	VCMEQ V31.H8, V0.H8, V4.H8
	VSUB  V4.H8, V24.H8, V24.H8
	VUMIN V0.H8, V30.H8, V30.H8
	SUBS  $1, R6, R6
	BNE   loop1

sum:
	// a zero difference means the content is not sorted and deduplicated
	UMINV_8H(3, 30)
	VMOV   V3.H[0], R8
	CBZ    R8, unsorted

	VUADDLV V24.H8, V28
	VMOV  V28.S[0], R8
	ADD   R7, R4, R4
	SUB   R8, R4, R4       // breaks += values - continuations
	ADD   $1, R4, R9
	CMP   R3, R9
	BGT   done             // runs > limit
	CBNZ  R2, chunk

done:
	MOVD R4, ret+32(FP)
	RET

unsorted:
	MOVD $-1, R4
	MOVD R4, ret+32(FP)
	RET
