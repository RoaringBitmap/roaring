// +build amd64,!appengine

//go:build amd64 && !appengine

#include "textflag.h"

// AVX2 run counting for array containers (see arrayruns_amd64.go).
//
// A run break is a value that doesn't continue the run of the previous one,
// i.e. s[i] != s[i-1]+1. Each vector of 16 values s[i:i+16] is loaded with,
// by an unaligned load one value back, the previous ones s[i-1:i+15] (both
// addressed by the same offset DX, as the values are at 2(SI)). Their unsigned
// saturating difference t = VPSUBUSW(s[i], s[i-1]) is:
//   - 1 for run continuations, counted by VPCMPEQW into 16-bit lane counters
//     (the all-ones mask is subtracted, i.e. +1 per continuation);
//   - 0 if s[i] <= s[i-1], i.e. the content is not sorted and deduplicated.
//     A running VPMINUW of t catches it (the caller then panics, as the scalar
//     version does).
// The main loop processes 4 vectors at a time into independent counters, so
// that it isn't bound by the latency of a single counter, and reduces their 4
// differences by VPMINUW pairwise before the running minimum. Every CHUNK
// vectors the lane counters are summed (VPSADBW, as together they grow by at
// most CHUNK per chunk and fit in their low bytes) and the minimum is checked,
// so that counting can stop early once the number of runs exceeds limit.
// Remaining values, which don't fill a vector, are counted by one more vector
// ending at the last value, which overlaps the counted ones: its continuation
// mask is shifted to drop them.

#define CHUNK $32

// func _arrayRunBreaksAVX2(s []uint16, limit int) int
TEXT ·_arrayRunBreaksAVX2(SB), NOSPLIT, $0-40
	MOVQ s_base+0(FP), SI // previous values, the values are at 2(SI)
	MOVQ s_len+8(FP), BX
	MOVQ limit+24(FP), R8
	XORQ AX, AX           // breaks
	DECQ BX               // values to check: s[1:]
	MOVQ BX, CX
	SHRQ $4, CX           // full vectors
	JZ   done
	XORQ DX, DX           // offset of the next vector
	MOVL $1, R9
	MOVQ R9, X15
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
	VPXOR   Y8, Y8, Y8      // continuation counters
	CMPQ    R9, $4
	JLT     loop1
	VPXOR   Y9, Y9, Y9      // more counters for 4 vectors at a time
	VPXOR   Y10, Y10, Y10
	VPXOR   Y11, Y11, Y11

loop4:
	VMOVDQU  2(SI)(DX*1), Y0
	VMOVDQU  34(SI)(DX*1), Y1
	VMOVDQU  66(SI)(DX*1), Y2
	VMOVDQU  98(SI)(DX*1), Y3
	VPSUBUSW (SI)(DX*1), Y0, Y0
	VPSUBUSW 32(SI)(DX*1), Y1, Y1
	VPSUBUSW 64(SI)(DX*1), Y2, Y2
	VPSUBUSW 96(SI)(DX*1), Y3, Y3
	VPCMPEQW Y15, Y0, Y4
	VPCMPEQW Y15, Y1, Y5
	VPCMPEQW Y15, Y2, Y6
	VPCMPEQW Y15, Y3, Y7
	VPSUBW   Y4, Y8, Y8
	VPSUBW   Y5, Y9, Y9
	VPSUBW   Y6, Y10, Y10
	VPSUBW   Y7, Y11, Y11
	VPMINUW  Y1, Y0, Y0
	VPMINUW  Y3, Y2, Y2
	VPMINUW  Y2, Y0, Y0
	VPMINUW  Y0, Y14, Y14
	ADDQ     $128, DX
	SUBQ     $4, R9
	CMPQ     R9, $4
	JGE      loop4
	VPADDW   Y9, Y8, Y8
	VPADDW   Y11, Y10, Y10
	VPADDW   Y10, Y8, Y8
	TESTQ    R9, R9
	JZ       sum

loop1:
	VMOVDQU  2(SI)(DX*1), Y0
	VPSUBUSW (SI)(DX*1), Y0, Y0
	VPCMPEQW Y15, Y0, Y4
	VPSUBW   Y4, Y8, Y8
	VPMINUW  Y0, Y14, Y14
	ADDQ     $32, DX
	DECQ     R9
	JNZ      loop1

sum:
	// a zero difference means the content is not sorted and deduplicated
	VPCMPEQW Y13, Y14, Y3
	VPTEST   Y3, Y3
	JNZ      unsorted

	VPSADBW      Y13, Y8, Y8
	VEXTRACTI128 $1, Y8, X3
	VPADDQ       X3, X8, X8
	VPSHUFD      $0x4e, X8, X3
	VPADDQ       X3, X8, X8
	MOVQ         X8, R11
	ADDQ         R10, AX
	SUBQ         R11, AX    // breaks += values - continuations
	LEAQ         1(AX), R11
	CMPQ         R11, R8
	JGT          done       // runs > limit
	TESTQ        CX, CX
	JNZ          chunk

	MOVQ      BX, R10
	ANDQ      $15, R10      // remaining values
	JZ        done
	LEAQ      -32(BX)(BX*1), DX // offset of the last vector: s[len(s)-16:]
	VMOVDQU   2(SI)(DX*1), Y0
	VPSUBUSW  (SI)(DX*1), Y0, Y0
	VPCMPEQW  Y13, Y0, Y3   // the counted values were checked already
	VPTEST    Y3, Y3
	JNZ       unsorted
	VPCMPEQW  Y15, Y0, Y4
	VPMOVMSKB Y4, R11       // 2 bits per value
	MOVL      $16, CX
	SUBL      R10, CX
	SHLL      $1, CX
	SHRL      CX, R11       // drop the counted values
	POPCNTL   R11, R11
	SHRL      $1, R11
	ADDQ      R10, AX
	SUBQ      R11, AX

done:
	VZEROUPPER
	MOVQ AX, ret+32(FP)
	RET

unsorted:
	VZEROUPPER
	MOVQ $-1, ret+32(FP)
	RET
