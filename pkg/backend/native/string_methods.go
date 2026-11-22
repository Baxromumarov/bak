package native

import (
	"fmt"

	"github.com/baxromumarov/bak/pkg/ast"
)

func (s *EmitState) emitStringContains(obj, other ast.Expression) error {
	// Result tag zero means a match. Free the temporary Result header.
	if err := s.emitStringSearch(obj, other, false); err != nil {
		return err
	}
	emitPushReg(&s.Code, RAX)
	s.emitLoadValueAt(0)
	emitTestRegReg(&s.Code, RAX, RAX)
	emitSetCC(&s.Code, ccE)
	emitMovzxRaxAl(&s.Code)
	emitPopReg(&s.Code, RDI)
	emitPushReg(&s.Code, RAX)
	s.emitCallNamed("__rt_free")
	emitPopReg(&s.Code, RAX)
	return nil
}

// emitStringStartsWith implements s.startsWith(prefix)
// Returns 1 if string starts with prefix, 0 otherwise
func (s *EmitState) emitStringStartsWith(obj, prefix ast.Expression) error {
	// We need a runtime helper __rt_starts_with(str, prefix) -> bool
	// For now, evaluate both strings and call the helper

	// Evaluate string
	if err := s.emitExpression(obj); err != nil {
		return err
	}
	// If object is a reference (&string), dereference first
	if s.isRefExpression(obj) {
		s.emitDerefBorrow()
	}
	emitMovRegReg(&s.Code, RDI, RAX) // RDI = string

	// Evaluate prefix
	if err := s.emitExpression(prefix); err != nil {
		return err
	}
	// If prefix is a reference, dereference first
	if s.isRefExpression(prefix) {
		s.emitDerefBorrow()
	}
	emitMovRegReg(&s.Code, RSI, RAX) // RSI = prefix

	// Call __rt_starts_with
	callSite := emitCallRel32(&s.Code, 0)
	s.CallPatches = append(s.CallPatches, CallPatch{
		ImmOffset: callSite,
		Target:    "__rt_starts_with",
	})
	return nil
}

// emitStringTrim implements s.trim()
func (s *EmitState) emitStringTrim(_ ast.Expression) error {
	return fmt.Errorf("native: string.trim not yet implemented")
}

// emitStringSplit implements s.split(sep)
func (s *EmitState) emitStringSplit(_ ast.Expression, _ ast.Expression) error {
	return fmt.Errorf("native: string.split not yet implemented")
}

// emitStringElements builds a byte or code-point vector in one pass.
func (s *EmitState) emitStringElements(obj ast.Expression, chars bool) error {
	for _, reg := range []int{R12, R13, R14, R15, RBX} {
		emitPushReg(&s.Code, reg)
	}
	if err := s.emitExpression(obj); err != nil {
		return err
	}
	if s.isRefExpression(obj) {
		s.emitDerefBorrow()
	}
	emitMovRegMemBaseDisp(&s.Code, R12, RAX, 0) // cursor
	emitMovRegMemBaseDisp(&s.Code, R13, RAX, 8) // byte count; upper bound on capacity
	emitMovRegImm32(&s.Code, RDI, 24)
	s.emitCallNamed("__rt_alloc")
	emitMovRegReg(&s.Code, R14, RAX) // vector header
	emitMovRegReg(&s.Code, RDI, R13)
	emitMovRegImm32(&s.Code, RSI, 8)
	emitImulRegReg(&s.Code, RDI, RSI)
	s.emitCallNamed("__rt_alloc")
	emitMovRegReg(&s.Code, R15, RAX) // output cursor
	emitMovMemReg(&s.Code, R14, RAX)
	emitMovMemBaseDispReg(&s.Code, R14, 16, R13)
	emitAddRegReg(&s.Code, R13, R12) // end
	emitXorRegReg(&s.Code, RBX, RBX) // element count
	loop := len(s.Code)
	emitCmpRegReg(&s.Code, R12, R13)
	done := emitJccRel32(&s.Code, 0x83)
	if chars {
		emitMovRegReg(&s.Code, RDI, R12)
		emitMovRegReg(&s.Code, RSI, R13)
		s.emitCallNamed("__rt_utf8_decode")
	} else {
		emitXorRegReg(&s.Code, RCX, RCX)
		emitMovzxRaxMem8BaseIdx(&s.Code, R12, RCX)
		emitMovRegImm32(&s.Code, RDX, 1)
	}
	emitMovMemReg(&s.Code, R15, RAX)
	emitAddRegReg(&s.Code, R12, RDX)
	emitAddRegImm32(&s.Code, R15, 8)
	emitAddRegImm32(&s.Code, RBX, 1)
	back := emitJmpRel32(&s.Code, 0)
	patchRel32(&s.Code, back, loop)
	patchRel32(&s.Code, done, len(s.Code))
	emitMovMemBaseDispReg(&s.Code, R14, 8, RBX)
	emitMovRegReg(&s.Code, RAX, R14)
	for _, reg := range []int{RBX, R15, R14, R13, R12} {
		emitPopReg(&s.Code, reg)
	}
	return nil
}

// emitStringSubstring implements s.substring(start, end)
// Returns a new string header for the substring.
func (s *EmitState) emitStringSubstring(obj, startExpr, endExpr ast.Expression) error {
	// Save callee-saved registers
	emitPushReg(&s.Code, R12)
	emitPushReg(&s.Code, R13)
	emitPushReg(&s.Code, R14)

	// Evaluate object string header
	if err := s.emitExpression(obj); err != nil {
		return err
	}
	// If object is a reference (&string), dereference first
	if s.isRefExpression(obj) {
		s.emitDerefBorrow()
	}
	emitMovRegReg(&s.Code, R12, RAX) // R12 = string header ptr

	// Evaluate start index
	if err := s.emitExpression(startExpr); err != nil {
		return err
	}
	emitMovRegReg(&s.Code, R13, RAX) // R13 = start

	// Evaluate end index
	if err := s.emitExpression(endExpr); err != nil {
		return err
	}
	emitMovRegReg(&s.Code, R14, RAX) // R14 = end

	// Clamp in code-point space, then translate both boundaries to byte offsets.
	emitCmpRegImm32(&s.Code, R13, 0)
	startOK := emitJccRel32(&s.Code, 0x8d)
	emitXorRegReg(&s.Code, R13, R13)
	patchRel32(&s.Code, startOK, len(s.Code))
	emitCmpRegReg(&s.Code, R14, R13)
	endOK := emitJccRel32(&s.Code, 0x8d)
	emitMovRegReg(&s.Code, R14, R13)
	patchRel32(&s.Code, endOK, len(s.Code))
	emitMovRegReg(&s.Code, RDI, R12)
	emitMovRegReg(&s.Code, RSI, R13)
	s.emitCallNamed("__rt_string_rune")
	emitMovRegReg(&s.Code, R13, RDX)
	emitMovRegReg(&s.Code, RDI, R12)
	emitMovRegReg(&s.Code, RSI, R14)
	s.emitCallNamed("__rt_string_rune")
	emitMovRegReg(&s.Code, R14, RDX)

	emitMovRegMem(&s.Code, RDI, R12)
	emitMovRegReg(&s.Code, RSI, RDI)
	emitAddRegReg(&s.Code, RDI, R13)
	emitAddRegReg(&s.Code, RSI, R14)
	s.emitCallNamed("__rt_utf8_normalize")

	// Restore callee-saved registers
	emitPopReg(&s.Code, R14)
	emitPopReg(&s.Code, R13)
	emitPopReg(&s.Code, R12)

	return nil
}

// emitStringEndsWith implements s.endsWith(suffix)
func (s *EmitState) emitStringEndsWith(obj, suffix ast.Expression) error {
	// Save callee-saved registers
	emitPushReg(&s.Code, R12)
	emitPushReg(&s.Code, R13)
	emitPushReg(&s.Code, R14)
	emitPushReg(&s.Code, R15)

	// Evaluate string header
	if err := s.emitExpression(obj); err != nil {
		return err
	}
	// If object is a reference (&string), dereference first
	if s.isRefExpression(obj) {
		s.emitDerefBorrow()
	}
	emitMovRegReg(&s.Code, R12, RAX) // R12 = string header

	// Evaluate suffix header
	if err := s.emitExpression(suffix); err != nil {
		return err
	}
	// If suffix is a reference, dereference first
	if s.isRefExpression(suffix) {
		s.emitDerefBorrow()
	}
	emitMovRegReg(&s.Code, R13, RAX) // R13 = suffix header

	// Get lengths
	emitMovRegMemBaseDisp(&s.Code, R14, R12, 8) // R14 = str.len
	emitMovRegMemBaseDisp(&s.Code, R15, R13, 8) // R15 = suffix.len

	// If suffix.len > str.len, return false
	emitCmpRegReg(&s.Code, R15, R14)
	jgFalse := len(s.Code)
	s.Code = append(s.Code, 0x0F, 0x8F, 0, 0, 0, 0) // jg false

	// Get pointers
	emitMovRegMem(&s.Code, RDI, R12) // str.ptr
	emitMovRegMem(&s.Code, RSI, R13) // suffix.ptr

	// Calculate offset: str.len - suffix.len
	emitMovRegReg(&s.Code, RCX, R14)
	emitSubRegReg(&s.Code, RCX, R15) // RCX = offset

	// Add offset to str.ptr
	emitAddRegReg(&s.Code, RDI, RCX) // RDI = str.ptr + offset

	// Compare suffix.len bytes
	emitMovRegReg(&s.Code, RCX, R15) // RCX = suffix.len

	// Loop to compare bytes
	loopStart := len(s.Code)
	emitTestRegReg(&s.Code, RCX, RCX)
	jzTrue := len(s.Code)
	s.Code = append(s.Code, 0x0F, 0x84, 0, 0, 0, 0) // jz true

	// Compare one byte
	emitMovzxRegByteMemBaseDisp(&s.Code, RAX, RDI, 0)
	emitMovzxRegByteMemBaseDisp(&s.Code, RDX, RSI, 0)
	emitCmpRegReg(&s.Code, RAX, RDX)
	jneNotEqual := len(s.Code)
	s.Code = append(s.Code, 0x0F, 0x85, 0, 0, 0, 0) // jne false

	// Next byte
	emitAddRegImm32(&s.Code, RDI, 1)
	emitAddRegImm32(&s.Code, RSI, 1)
	emitSubRegImm8(&s.Code, RCX, 1)
	jmpLoop := len(s.Code)
	s.Code = append(s.Code, 0xE9, 0, 0, 0, 0) // jmp loopStart
	patchRel32(&s.Code, jmpLoop+1, loopStart)

	// true:
	truePos := len(s.Code)
	patchRel32(&s.Code, jzTrue+2, truePos)
	emitMovRegImm32(&s.Code, RAX, 1)
	jmpDone := len(s.Code)
	s.Code = append(s.Code, 0xEB, 0) // jmp done

	// false:
	falsePos := len(s.Code)
	patchRel32(&s.Code, jgFalse+2, falsePos)
	patchRel32(&s.Code, jneNotEqual+2, falsePos)
	emitMovRegImm32(&s.Code, RAX, 0)

	// done:
	donePos := len(s.Code)
	s.Code[jmpDone+1] = byte(donePos - jmpDone - 2)

	// Restore callee-saved registers
	emitPopReg(&s.Code, R15)
	emitPopReg(&s.Code, R14)
	emitPopReg(&s.Code, R13)
	emitPopReg(&s.Code, R12)

	return nil
}

// emitStringIndexOf returns a code-point offset in Result<int, string>.
func (s *EmitState) emitStringIndexOf(obj, needle ast.Expression) error {
	return s.emitStringSearch(obj, needle, true)
}

func (s *EmitState) emitStringSearch(obj, needle ast.Expression, codepoints bool) error {
	for _, reg := range []int{R12, R13, R14, R15, RBX} {
		emitPushReg(&s.Code, reg)
	}
	if err := s.emitExpression(obj); err != nil {
		return err
	}
	if s.isRefExpression(obj) {
		s.emitDerefBorrow()
	}
	emitMovRegReg(&s.Code, R12, RAX)
	if err := s.emitExpression(needle); err != nil {
		return err
	}
	if s.isRefExpression(needle) {
		s.emitDerefBorrow()
	}
	emitMovRegReg(&s.Code, R13, RAX)
	emitMovRegMemBaseDisp(&s.Code, R14, R12, 0)
	emitMovRegMemBaseDisp(&s.Code, R15, R12, 8)
	emitAddRegReg(&s.Code, R15, R14)
	emitXorRegReg(&s.Code, RBX, RBX) // code-point index
	loop := len(s.Code)
	var found, missing, empty int
	if codepoints {
		emitMovRegReg(&s.Code, RDI, R14)
		emitMovRegReg(&s.Code, RSI, R15)
		emitMovRegMemBaseDisp(&s.Code, RDX, R13, 0)
		emitMovRegMemBaseDisp(&s.Code, RCX, R13, 8)
		emitAddRegReg(&s.Code, RCX, RDX)
		s.emitCallNamed("__rt_utf8_prefix")
		emitTestRegReg(&s.Code, RAX, RAX)
		found = emitJccRel32(&s.Code, 0x85)
	} else {
		emitMovRegMemBaseDisp(&s.Code, RCX, R13, 8)
		emitMovRegReg(&s.Code, RAX, R14)
		emitAddRegReg(&s.Code, RAX, RCX)
		emitCmpRegReg(&s.Code, RAX, R15)
		missing = emitJccRel32(&s.Code, 0x87)
		emitTestRegReg(&s.Code, RCX, RCX)
		empty = emitJccRel32(&s.Code, 0x84)
		emitMovRegReg(&s.Code, RSI, R14)
		emitMovRegMemBaseDisp(&s.Code, RDI, R13, 0)
		s.Code = append(s.Code, 0xf3, 0xa6) // repe cmpsb
		found = emitJccRel32(&s.Code, 0x84)
	}
	emitCmpRegReg(&s.Code, R14, R15)
	end := emitJccRel32(&s.Code, 0x83)
	if codepoints {
		emitMovRegReg(&s.Code, RDI, R14)
		emitMovRegReg(&s.Code, RSI, R15)
		s.emitCallNamed("__rt_utf8_decode")
	} else {
		emitMovRegImm32(&s.Code, RDX, 1)
	}
	emitAddRegReg(&s.Code, R14, RDX)
	emitAddRegImm32(&s.Code, RBX, 1)
	back := emitJmpRel32(&s.Code, 0)
	patchRel32(&s.Code, back, loop)
	if !codepoints {
		patchRel32(&s.Code, empty, len(s.Code))
	}
	patchRel32(&s.Code, found, len(s.Code))
	emitMovRegReg(&s.Code, RAX, RBX)
	if err := s.emitResultOkFromRax(); err != nil {
		return err
	}
	done := emitJmpRel32(&s.Code, 0)
	if !codepoints {
		patchRel32(&s.Code, missing, len(s.Code))
	}
	patchRel32(&s.Code, end, len(s.Code))
	if err := s.emitResultErrStr("substring not found"); err != nil {
		return err
	}
	patchRel32(&s.Code, done, len(s.Code))
	for _, reg := range []int{RBX, R15, R14, R13, R12} {
		emitPopReg(&s.Code, reg)
	}
	return nil
}

// emitStringHash computes a hash of a string using FNV-1a algorithm.
func (s *EmitState) emitStringHash(obj ast.Expression) error {
	// String is {ptr, len}
	// Emit string expression
	if err := s.emitExpression(obj); err != nil {
		return err
	}
	// If object is a reference (&string), dereference first
	if s.isRefExpression(obj) {
		s.emitDerefBorrow()
	}
	// RAX = string header ptr

	// Save callee-saved registers
	emitPushReg(&s.Code, R12)
	emitPushReg(&s.Code, R13)

	emitMovRegReg(&s.Code, R12, RAX) // R12 = string header ptr

	// Load ptr and len
	emitMovRegMemBaseDisp(&s.Code, RSI, R12, 0) // RSI = data ptr
	emitMovRegMemBaseDisp(&s.Code, RCX, R12, 8) // RCX = len

	// FNV-1a hash
	// hash = 2166136261 (FNV offset basis for 32-bit, fits in uint32)
	emitMovRaxImm64(&s.Code, 2166136261) // RAX = FNV offset basis
	emitMovRegReg(&s.Code, R13, RAX)     // R13 = hash

	// Loop: for each byte
	// if RCX == 0, done
	emitTestRegReg(&s.Code, RCX, RCX)
	jzDone := len(s.Code)
	s.Code = append(s.Code, 0x0F, 0x84, 0, 0, 0, 0) // jz done

	loopStart := len(s.Code)

	// Load byte
	s.Code = append(s.Code, rexByte(1, 0, 0, 0), 0x0F, 0xB6, 0x06) // movzx rax, byte [rsi]

	// hash ^= byte
	emitXorRegReg(&s.Code, R13, RAX)

	// hash *= FNV prime (16777619 for 32-bit FNV-1a)
	emitMovRegImm32(&s.Code, RAX, 16777619)
	s.Code = append(s.Code, rexByte(1, 1, 0, 1), 0x0F, 0xAF, modRM(3, R13&7, RAX)) // imul r13, rax

	// rsi++, rcx--
	s.Code = append(s.Code, rexByte(1, 0, 0, 0), 0xFF, 0xC6) // inc rsi
	s.Code = append(s.Code, rexByte(1, 0, 0, 0), 0xFF, 0xC9) // dec rcx

	// Loop if RCX != 0
	emitTestRegReg(&s.Code, RCX, RCX)
	jnzLoop := len(s.Code)
	s.Code = append(s.Code, 0x0F, 0x85, 0, 0, 0, 0) // jnz loopStart
	patchRel32(&s.Code, jnzLoop+2, loopStart)

	// done:
	donePos := len(s.Code)
	patchRel32(&s.Code, jzDone+2, donePos)

	// Return hash in RAX
	emitMovRegReg(&s.Code, RAX, R13)

	// Restore callee-saved registers
	emitPopReg(&s.Code, R13)
	emitPopReg(&s.Code, R12)

	return nil
}

// emitToString converts a value (typically char or int) to a string.
// For char, creates a 1-byte string. For int, uses itoa.
func (s *EmitState) emitToString(obj ast.Expression) error {
	// Check if this is a TypeConversion to char
	if tc, ok := obj.(*ast.TypeConversion); ok {
		if tc.TypeName == "char" {
			// char(n).toString() - create a 1-byte string
			// Evaluate the expression to get the char value in RAX
			if err := s.emitExpression(tc.Value); err != nil {
				return err
			}
			// RAX now has the char value (0-255)
			emitPushReg(&s.Code, RAX) // save char value

			// Allocate string header (16 bytes) + 2 bytes for char + null
			emitMovRegImm32(&s.Code, RDI, 18)
			callSite := emitCallRel32(&s.Code, 0)
			s.CallPatches = append(s.CallPatches, CallPatch{
				ImmOffset: callSite,
				Target:    "__rt_alloc",
			})
			// RAX = allocated buffer

			emitPopReg(&s.Code, RDX) // restore char value to RDX

			// RAX is the string header. We need:
			// [RAX+0] = data pointer (RAX + 16)
			// [RAX+8] = length (1)
			// [RAX+16] = char byte
			// [RAX+17] = null terminator

			// Calculate data ptr: header + 16
			emitLeaReg(&s.Code, RCX, RAX, 16) // RCX = RAX + 16

			// Store data pointer at [RAX+0]
			emitMovMemReg(&s.Code, RAX, RCX)

			// Store length 1 at [RAX+8]
			emitMovRegImm32(&s.Code, RCX, 1)
			emitMovMemRegBaseDisp(&s.Code, RAX, 8, RCX)

			// Store char at [RAX+16]
			emitMovMemReg8BaseDisp(&s.Code, RAX, 16, RDX)

			// Store null terminator at [RAX+17]
			emitMovMemImm8BaseDisp(&s.Code, RAX, 17, 0)

			// RAX is the string header, which is what we return
			return nil
		}
	}

	// For integers or other types, use itoa
	if err := s.emitExpression(obj); err != nil {
		return err
	}
	emitMovRegReg(&s.Code, RDI, RAX)
	callSite := emitCallRel32(&s.Code, 0)
	s.CallPatches = append(s.CallPatches, CallPatch{
		ImmOffset: callSite,
		Target:    "__rt_itoa",
	})
	return nil
}
