// +build amd64,!appengine

//go:build amd64 && !appengine

#include "textflag.h"

// AVX-512 run counting for array containers (see arrayruns_amd64.go and the
// AVX2 version in arrayruns_avx2_amd64.s, which uses the same algorithm).
// With 32 values per vector the VPCMPEQW continuation mask goes to an opmask
// register and is counted by POPCNT right away, so no lane counters are needed.
// The main loop processes 4 vectors at a time, summing their counts pairwise
// and reducing their differences by VPMINUW pairwise before the running
// minimum. The minimum is checked every CHUNK vectors, when counting may stop
// early once the number of runs exceeds limit. Remaining values, which don't
// fill a vector, are counted by one more vector ending at the last value, which
// overlaps the counted ones: its continuation mask is shifted to drop them.

#define CHUNK $16

// func _arrayRunBreaksAVX512(s []uint16, limit int) int
TEXT ·_arrayRunBreaksAVX512(SB), NOSPLIT, $0-40
	MOVQ s_base+0(FP), SI // previous values, the values are at 2(SI)
	MOVQ s_len+8(FP), BX
	MOVQ limit+24(FP), R8
	XORQ AX, AX           // breaks
	DECQ BX               // values to check: s[1:]
	MOVQ BX, CX
	SHRQ $5, CX           // full vectors
	JZ   done
	XORQ DX, DX           // offset of the next vector
	MOVL $1, R9
	VPBROADCASTW R9, Z15               // continuation difference
	VPTERNLOGD   $0xff, Z14, Z14, Z14 // minimum difference

chunk:
	MOVQ    CHUNK, R9
	CMPQ    CX, R9
	CMOVQLT CX, R9          // vectors in this chunk
	SUBQ    R9, CX
	MOVQ    R9, R10
	SHLQ    $5, R10         // values in this chunk
	XORQ    R12, R12        // continuations
	CMPQ    R9, $4
	JLT     loop1

loop4:
	VMOVDQU16 2(SI)(DX*1), Z0
	VMOVDQU16 66(SI)(DX*1), Z1
	VMOVDQU16 130(SI)(DX*1), Z2
	VMOVDQU16 194(SI)(DX*1), Z3
	VPSUBUSW  (SI)(DX*1), Z0, Z0
	VPSUBUSW  64(SI)(DX*1), Z1, Z1
	VPSUBUSW  128(SI)(DX*1), Z2, Z2
	VPSUBUSW  192(SI)(DX*1), Z3, Z3
	VPCMPEQW  Z15, Z0, K1
	VPCMPEQW  Z15, Z1, K2
	VPCMPEQW  Z15, Z2, K3
	VPCMPEQW  Z15, Z3, K4
	KMOVD     K1, R11
	KMOVD     K2, R13
	KMOVD     K3, R14
	KMOVD     K4, R15
	POPCNTL   R11, R11
	POPCNTL   R13, R13
	POPCNTL   R14, R14
	POPCNTL   R15, R15
	ADDQ      R11, R12
	ADDQ      R13, R14
	ADDQ      R15, R12
	ADDQ      R14, R12
	VPMINUW   Z1, Z0, Z0
	VPMINUW   Z3, Z2, Z2
	VPMINUW   Z2, Z0, Z0
	VPMINUW   Z0, Z14, Z14
	ADDQ      $256, DX
	SUBQ      $4, R9
	CMPQ      R9, $4
	JGE       loop4
	TESTQ     R9, R9
	JZ        sum

loop1:
	VMOVDQU16 2(SI)(DX*1), Z0
	VPSUBUSW  (SI)(DX*1), Z0, Z0
	VPCMPEQW  Z15, Z0, K1
	KMOVD     K1, R11
	POPCNTL   R11, R11
	ADDQ      R11, R12
	VPMINUW   Z0, Z14, Z14
	ADDQ      $64, DX
	DECQ      R9
	JNZ       loop1

sum:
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

	MOVQ      BX, R10
	ANDQ      $31, R10      // remaining values
	JZ        done
	LEAQ      -64(BX)(BX*1), DX // offset of the last vector: s[len(s)-32:]
	VMOVDQU16 2(SI)(DX*1), Z0
	VPSUBUSW  (SI)(DX*1), Z0, Z0
	VPTESTNMW Z0, Z0, K2    // the counted values were checked already
	KORTESTD  K2, K2
	JNZ       unsorted
	VPCMPEQW  Z15, Z0, K1
	KMOVD     K1, R11
	MOVL      $32, CX
	SUBL      R10, CX
	SHRL      CX, R11       // drop the counted values
	POPCNTL   R11, R11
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
