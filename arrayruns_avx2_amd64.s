// +build amd64,!appengine

//go:build amd64 && !appengine

#include "textflag.h"

// AVX2 run counting for array containers (see arrayruns_amd64.go).
//
// A run break is a value that doesn't continue the run of the previous one,
// i.e. s[i] != s[i-1]+1. Each iteration loads 16 values s[i:i+16] and, with an
// unaligned load one value back, the previous ones s[i-1:i+15]. Their unsigned
// saturating difference t = VPSUBUSW(s[i], s[i-1]) is:
//   - 1 for run continuations, counted by VPCMPEQW into 16-bit lane counters
//     (the all-ones mask is subtracted, i.e. +1 per continuation);
//   - 0 if s[i] <= s[i-1], i.e. the content is not sorted and deduplicated.
//     A running VPMINUW of t catches it (the caller then panics, as the scalar
//     version does).
// Every CHUNK vectors the lane counters are summed (VPSADBW, as they fit in
// their low bytes) and the minimum is checked, so that counting can stop early
// once the number of runs exceeds limit.

#define CHUNK $32

// func _arrayRunBreaksAVX2(s []uint16, limit int) int
TEXT ·_arrayRunBreaksAVX2(SB), NOSPLIT, $0-40
	MOVQ s_base+0(FP), SI // previous values
	MOVQ s_len+8(FP), CX
	MOVQ limit+24(FP), R8
	XORQ AX, AX           // breaks
	DECQ CX
	SHRQ $4, CX           // vectors to process
	JZ   done
	LEAQ 2(SI), DI        // values
	MOVL $1, DX
	MOVQ DX, X15
	VPBROADCASTW X15, Y15   // continuation difference
	VPCMPEQW Y14, Y14, Y14  // minimum difference
	VPXOR    Y13, Y13, Y13  // zero

chunk:
	MOVQ    CHUNK, R9
	CMPQ    CX, R9
	CMOVQLT CX, R9          // vectors in this chunk
	SUBQ    R9, CX
	MOVQ    R9, R10
	SHLQ    $4, R10         // values in this chunk
	VPXOR   Y12, Y12, Y12   // continuation counters

loop:
	VMOVDQU  (DI), Y0
	VMOVDQU  (SI), Y1
	VPSUBUSW Y1, Y0, Y2
	VPCMPEQW Y15, Y2, Y3
	VPSUBW   Y3, Y12, Y12
	VPMINUW  Y2, Y14, Y14
	ADDQ     $32, DI
	ADDQ     $32, SI
	DECQ     R9
	JNZ      loop

	// a zero difference means the content is not sorted and deduplicated
	VPCMPEQW Y13, Y14, Y3
	VPTEST   Y3, Y3
	JNZ      unsorted

	VPSADBW      Y13, Y12, Y12
	VEXTRACTI128 $1, Y12, X3
	VPADDQ       X3, X12, X12
	VPSHUFD      $0x4e, X12, X3
	VPADDQ       X3, X12, X12
	MOVQ         X12, R11
	ADDQ         R10, AX
	SUBQ         R11, AX    // breaks += values - continuations
	LEAQ         1(AX), R11
	CMPQ         R11, R8
	JGT          done       // runs > limit
	TESTQ        CX, CX
	JNZ          chunk

done:
	VZEROUPPER
	MOVQ AX, ret+32(FP)
	RET

unsorted:
	VZEROUPPER
	MOVQ $-1, ret+32(FP)
	RET
