// +build amd64,!appengine

//go:build amd64 && !appengine

#include "textflag.h"

// AVX-512 run counting for array containers (see arrayruns_amd64.go and the
// AVX2 version in arrayruns_avx2_amd64.s, which uses the same algorithm).
// With 32 values per vector the VPCMPEQW continuation mask goes to an opmask
// register and is counted by POPCNT right away, so no lane counters are needed.
// The minimum difference is checked every CHUNK vectors, when counting may stop
// early once the number of runs exceeds limit.

#define CHUNK $16

// func _arrayRunBreaksAVX512(s []uint16, limit int) int
TEXT ·_arrayRunBreaksAVX512(SB), NOSPLIT, $0-40
	MOVQ s_base+0(FP), SI // previous values
	MOVQ s_len+8(FP), CX
	MOVQ limit+24(FP), R8
	XORQ AX, AX           // breaks
	DECQ CX
	SHRQ $5, CX           // vectors to process
	JZ   done
	LEAQ 2(SI), DI        // values
	MOVL $1, DX
	VPBROADCASTW DX, Z15             // continuation difference
	VPTERNLOGD   $0xff, Z14, Z14, Z14 // minimum difference

chunk:
	MOVQ    CHUNK, R9
	CMPQ    CX, R9
	CMOVQLT CX, R9          // vectors in this chunk
	SUBQ    R9, CX
	MOVQ    R9, R10
	SHLQ    $5, R10         // values in this chunk
	XORQ    R12, R12        // continuations

loop:
	VMOVDQU16 (DI), Z0
	VMOVDQU16 (SI), Z1
	VPSUBUSW  Z1, Z0, Z2
	VPCMPEQW  Z15, Z2, K1
	KMOVD     K1, R11
	POPCNTL   R11, R11
	ADDQ      R11, R12
	VPMINUW   Z2, Z14, Z14
	ADDQ      $64, DI
	ADDQ      $64, SI
	DECQ      R9
	JNZ       loop

	// a zero difference means the content is not sorted and deduplicated
	VPTESTNMW Z14, Z14, K2
	KORTESTD  K2, K2
	JNZ       unsorted

	ADDQ  R10, AX
	SUBQ  R12, AX           // breaks += values - continuations
	LEAQ  1(AX), R11
	CMPQ  R11, R8
	JGT   done              // runs > limit
	TESTQ CX, CX
	JNZ   chunk

done:
	VZEROUPPER
	MOVQ AX, ret+32(FP)
	RET

unsorted:
	VZEROUPPER
	MOVQ $-1, ret+32(FP)
	RET
