package native

// __rt_utf8_decode reads one code point from [rdi, rsi). Invalid input
// produces U+FFFD with width one, matching Go's utf8.DecodeRune.
// Returns the code point in rax and byte width in rdx.
func (s *EmitState) emitRuntimeUTF8() {
	s.addRuntimeFunc("__rt_utf8_decode", 2)
	emitXorRegReg(&s.Code, RCX, RCX)
	emitMovzxRaxMem8BaseIdx(&s.Code, RDI, RCX)
	emitMovRegImm32(&s.Code, RDX, 1)
	emitCmpRegImm32(&s.Code, RAX, 0x80)
	ascii := emitJccRel32(&s.Code, 0x82)
	var invalid []int
	emitCmpRegImm32(&s.Code, RAX, 0xc2)
	invalid = append(invalid, emitJccRel32(&s.Code, 0x82))
	emitCmpRegImm32(&s.Code, RAX, 0xf4)
	invalid = append(invalid, emitJccRel32(&s.Code, 0x87))

	// Select width and payload mask from the leading byte.
	emitMovRegImm32(&s.Code, RDX, 2)
	emitMovRegImm32(&s.Code, R8, 0x1f)
	emitCmpRegImm32(&s.Code, RAX, 0xe0)
	two := emitJccRel32(&s.Code, 0x82)
	emitMovRegImm32(&s.Code, RDX, 3)
	emitMovRegImm32(&s.Code, R8, 0x0f)
	emitCmpRegImm32(&s.Code, RAX, 0xf0)
	three := emitJccRel32(&s.Code, 0x82)
	emitMovRegImm32(&s.Code, RDX, 4)
	emitMovRegImm32(&s.Code, R8, 0x07)
	patchRel32(&s.Code, two, len(s.Code))
	patchRel32(&s.Code, three, len(s.Code))
	emitMovRegReg(&s.Code, R9, RDI)
	emitAddRegReg(&s.Code, R9, RDX)
	emitCmpRegReg(&s.Code, R9, RSI)
	invalid = append(invalid, emitJccRel32(&s.Code, 0x87))
	s.Code = append(s.Code, 0x49, 0x21, 0xc0) // and r8, rax
	emitMovRegImm32(&s.Code, RCX, 1)
	loop := len(s.Code)
	emitMovzxRaxMem8BaseIdx(&s.Code, RDI, RCX)
	emitCmpRegImm32(&s.Code, RAX, 0x80)
	invalid = append(invalid, emitJccRel32(&s.Code, 0x82))
	emitCmpRegImm32(&s.Code, RAX, 0xbf)
	invalid = append(invalid, emitJccRel32(&s.Code, 0x87))
	emitSubRegImm32(&s.Code, RAX, 0x80)
	s.Code = append(s.Code, 0x49, 0xc1, 0xe0, 6) // shl r8, 6
	emitAddRegReg(&s.Code, R8, RAX)
	emitAddRegImm32(&s.Code, RCX, 1)
	emitCmpRegReg(&s.Code, RCX, RDX)
	back := emitJccRel32(&s.Code, 0x82)
	patchRel32(&s.Code, back, loop)
	// Reject overlong encodings, surrogates and values beyond Unicode.
	emitMovRegReg(&s.Code, RAX, R8)
	emitCmpRegImm32(&s.Code, RDX, 2)
	validTwo := emitJccRel32(&s.Code, 0x84)
	emitCmpRegImm32(&s.Code, RAX, 0x800)
	invalid = append(invalid, emitJccRel32(&s.Code, 0x82))
	emitCmpRegImm32(&s.Code, RAX, 0xd800)
	belowSurrogate := emitJccRel32(&s.Code, 0x82)
	emitCmpRegImm32(&s.Code, RAX, 0xdfff)
	invalid = append(invalid, emitJccRel32(&s.Code, 0x86))
	patchRel32(&s.Code, belowSurrogate, len(s.Code))
	emitCmpRegImm32(&s.Code, RDX, 3)
	validThree := emitJccRel32(&s.Code, 0x84)
	emitCmpRegImm32(&s.Code, RAX, 0x10000)
	invalid = append(invalid, emitJccRel32(&s.Code, 0x82))
	emitCmpRegImm32(&s.Code, RAX, 0x10ffff)
	invalid = append(invalid, emitJccRel32(&s.Code, 0x87))
	patchRel32(&s.Code, validTwo, len(s.Code))
	patchRel32(&s.Code, validThree, len(s.Code))
	patchRel32(&s.Code, ascii, len(s.Code))
	emitRet(&s.Code)
	for _, jump := range invalid {
		patchRel32(&s.Code, jump, len(s.Code))
	}
	emitMovRegImm32(&s.Code, RAX, 0xfffd)
	emitMovRegImm32(&s.Code, RDX, 1)
	emitRet(&s.Code)

	// __rt_string_rune(header, index) returns a code point (or -1), the
	// clamped byte offset in rdx, and the number of code points scanned in rcx.
	// Passing a negative index scans the entire string to compute its length.
	s.addRuntimeFunc("__rt_string_rune", 2)
	for _, reg := range []int{R12, R13, R14, R15} {
		emitPushReg(&s.Code, reg)
	}
	emitMovRegMemBaseDisp(&s.Code, R12, RDI, 0)
	emitMovRegMemBaseDisp(&s.Code, R13, RDI, 8)
	emitAddRegReg(&s.Code, R13, R12)
	emitMovRegReg(&s.Code, R14, RSI)
	emitXorRegReg(&s.Code, R15, R15)
	emitPushReg(&s.Code, R12) // original data address
	scan := len(s.Code)
	emitCmpRegReg(&s.Code, R12, R13)
	end := emitJccRel32(&s.Code, 0x83)
	emitMovRegReg(&s.Code, RDI, R12)
	emitMovRegReg(&s.Code, RSI, R13)
	s.emitCallNamed("__rt_utf8_decode")
	emitCmpRegReg(&s.Code, R15, R14)
	found := emitJccRel32(&s.Code, 0x84)
	emitAddRegReg(&s.Code, R12, RDX)
	emitAddRegImm32(&s.Code, R15, 1)
	jump := emitJmpRel32(&s.Code, 0)
	patchRel32(&s.Code, jump, scan)
	patchRel32(&s.Code, end, len(s.Code))
	emitMovRegImm32(&s.Code, RAX, -1)
	patchRel32(&s.Code, found, len(s.Code))
	emitPopReg(&s.Code, RDX)
	emitSubRegReg(&s.Code, R12, RDX)
	emitMovRegReg(&s.Code, RDX, R12)
	emitMovRegReg(&s.Code, RCX, R15)
	for _, reg := range []int{R15, R14, R13, R12} {
		emitPopReg(&s.Code, reg)
	}
	emitRet(&s.Code)

	// __rt_utf8_encode(codepoint, buffer) writes at most four bytes and
	// returns their count. Invalid scalars become U+FFFD, as in the VM.
	s.addRuntimeFunc("__rt_utf8_encode", 2)
	emitCmpRegImm32(&s.Code, RDI, 0x10ffff)
	invalidScalar := emitJccRel32(&s.Code, 0x87)
	emitCmpRegImm32(&s.Code, RDI, 0xd800)
	validScalar := emitJccRel32(&s.Code, 0x82)
	emitCmpRegImm32(&s.Code, RDI, 0xdfff)
	validScalar2 := emitJccRel32(&s.Code, 0x87)
	patchRel32(&s.Code, invalidScalar, len(s.Code))
	emitMovRegImm32(&s.Code, RDI, 0xfffd)
	patchRel32(&s.Code, validScalar, len(s.Code))
	patchRel32(&s.Code, validScalar2, len(s.Code))
	for width, limit := range []int{0x80, 0x800, 0x10000, 0x110000} {
		emitCmpRegImm32(&s.Code, RDI, int32(limit))
		next := emitJccRel32(&s.Code, 0x83)
		for i := 0; i <= width; i++ {
			emitMovRegReg(&s.Code, RAX, RDI)
			if shift := (width - i) * 6; shift != 0 {
				s.Code = append(s.Code, 0x48, 0xc1, 0xe8, byte(shift)) // shr rax, shift
			}
			prefix := 0
			if i > 0 {
				s.Code = append(s.Code, 0x48, 0x83, 0xe0, 0x3f) // and rax, 63
				prefix = 0x80
			} else {
				prefix = []int{0, 0xc0, 0xe0, 0xf0}[width]
			}
			emitAddRegImm32(&s.Code, RAX, int32(prefix))
			emitMovMemReg8BaseDisp(&s.Code, RSI, i, RAX)
		}
		emitMovRegImm32(&s.Code, RAX, int32(width+1))
		emitRet(&s.Code)
		patchRel32(&s.Code, next, len(s.Code))
	}
	emitRet(&s.Code)
}

// Normalize a byte range to UTF-8 as string([]rune(input)) does in the VM.
func (s *EmitState) emitRuntimeUTF8Normalize() {
	s.addRuntimeFunc("__rt_utf8_normalize", 2) // rdi=start, rsi=end; rax=string
	for _, reg := range []int{R12, R13, R14, R15} {
		emitPushReg(&s.Code, reg)
	}
	emitMovRegReg(&s.Code, R12, RDI)
	emitMovRegReg(&s.Code, R13, RSI)
	emitSubRegReg(&s.Code, RSI, RDI)
	emitMovRegImm32(&s.Code, RDI, 3)
	emitImulRegReg(&s.Code, RDI, RSI) // at most three output bytes per input byte
	s.emitCallNamed("__rt_alloc")
	emitMovRegReg(&s.Code, R14, RAX)
	emitMovRegReg(&s.Code, R15, RAX)
	loop := len(s.Code)
	emitCmpRegReg(&s.Code, R12, R13)
	done := emitJccRel32(&s.Code, 0x83)
	emitMovRegReg(&s.Code, RDI, R12)
	emitMovRegReg(&s.Code, RSI, R13)
	s.emitCallNamed("__rt_utf8_decode")
	emitAddRegReg(&s.Code, R12, RDX)
	emitMovRegReg(&s.Code, RDI, RAX)
	emitMovRegReg(&s.Code, RSI, R15)
	s.emitCallNamed("__rt_utf8_encode")
	emitAddRegReg(&s.Code, R15, RAX)
	back := emitJmpRel32(&s.Code, 0)
	patchRel32(&s.Code, back, loop)
	patchRel32(&s.Code, done, len(s.Code))
	emitMovRegImm32(&s.Code, RDI, 16)
	s.emitCallNamed("__rt_alloc")
	emitSubRegReg(&s.Code, R15, R14)
	emitMovMemReg(&s.Code, RAX, R14)
	emitMovMemBaseDispReg(&s.Code, RAX, 8, R15)
	for _, reg := range []int{R15, R14, R13, R12} {
		emitPopReg(&s.Code, reg)
	}
	emitRet(&s.Code)

	// Compare a code-point prefix. rdi/rsi are haystack start/end,
	// rdx/rcx needle start/end. No allocations; invalid bytes decode as U+FFFD.
	s.addRuntimeFunc("__rt_utf8_prefix", 4)
	for _, reg := range []int{R12, R13, R14, R15, RBX} {
		emitPushReg(&s.Code, reg)
	}
	emitMovRegReg(&s.Code, R12, RDI)
	emitMovRegReg(&s.Code, R13, RSI)
	emitMovRegReg(&s.Code, R14, RDX)
	emitMovRegReg(&s.Code, R15, RCX)
	compare := len(s.Code)
	emitCmpRegReg(&s.Code, R14, R15)
	matched := emitJccRel32(&s.Code, 0x83)
	emitCmpRegReg(&s.Code, R12, R13)
	ended := emitJccRel32(&s.Code, 0x83)
	emitMovRegReg(&s.Code, RDI, R12)
	emitMovRegReg(&s.Code, RSI, R13)
	s.emitCallNamed("__rt_utf8_decode")
	emitAddRegReg(&s.Code, R12, RDX)
	emitMovRegReg(&s.Code, RBX, RAX)
	emitMovRegReg(&s.Code, RDI, R14)
	emitMovRegReg(&s.Code, RSI, R15)
	s.emitCallNamed("__rt_utf8_decode")
	emitAddRegReg(&s.Code, R14, RDX)
	emitCmpRegReg(&s.Code, RBX, RAX)
	equal := emitJccRel32(&s.Code, 0x84)
	patchRel32(&s.Code, equal, compare)
	patchRel32(&s.Code, ended, len(s.Code))
	emitXorRegReg(&s.Code, RAX, RAX)
	finish := emitJmpRel32(&s.Code, 0)
	patchRel32(&s.Code, matched, len(s.Code))
	emitMovRegImm32(&s.Code, RAX, 1)
	patchRel32(&s.Code, finish, len(s.Code))
	for _, reg := range []int{RBX, R15, R14, R13, R12} {
		emitPopReg(&s.Code, reg)
	}
	emitRet(&s.Code)
}
