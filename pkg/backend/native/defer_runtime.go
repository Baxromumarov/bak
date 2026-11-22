package native

import (
	"fmt"
	"github.com/baxromumarov/bak/pkg/ast"
)

const (
	deferExitReturn    int32 = 0
	deferExitPanic     int32 = 1
	deferExitPropagate int32 = 2
)

// functionHasDefer reports whether this function registers any defer.
// Nested function declarations are separate frames and are not included.
func functionHasDefer(body *ast.BlockStatement) bool {
	if body == nil {
		return false
	}
	var walk func([]ast.Statement) bool
	walk = func(stmts []ast.Statement) bool {
		for _, stmt := range stmts {
			switch n := stmt.(type) {
			case *ast.DeferStatement:
				return true
			case *ast.BlockStatement:
				if walk(n.Statements) {
					return true
				}
			case *ast.IfStatement:
				if n.Consequence != nil && walk(n.Consequence.Statements) {
					return true
				}
				if n.Alternative != nil && walk(n.Alternative.Statements) {
					return true
				}
			case *ast.WhileStatement:
				if n.Body != nil && walk(n.Body.Statements) {
					return true
				}
			case *ast.ForStatement:
				if n.Body != nil && walk(n.Body.Statements) {
					return true
				}
			case *ast.SwitchStatement:
				for _, c := range n.Cases {
					if c != nil && c.Body != nil && walk(c.Body.Statements) {
						return true
					}
				}
			case *ast.UnsafeBlock:
				if n.Body != nil && walk(n.Body.Statements) {
					return true
				}
			}
		}
		return false
	}
	return walk(body.Statements)
}

// __rt_defer_push(header, site) appends a defer site id.
// header is {buf, len, cap}. The buffer grows by doubling.
func (s *EmitState) emitRuntimeDeferPush() {
	s.addRuntimeFunc("__rt_defer_push", 2)
	emitPushReg(&s.Code, RBP)
	emitMovRegReg(&s.Code, RBP, RSP)
	emitSubRspImm8(&s.Code, 48)
	emitMovMemRbpReg(&s.Code, -8, RDI)  // header
	emitMovMemRbpReg(&s.Code, -16, RSI) // site id

	emitMovRegMemBaseDisp(&s.Code, RAX, RDI, 8)  // len
	emitMovRegMemBaseDisp(&s.Code, RCX, RDI, 16) // cap
	emitCmpRegReg(&s.Code, RAX, RCX)
	store := emitJccRel32(&s.Code, 0x82) // jb len < cap

	emitTestRegReg(&s.Code, RCX, RCX)
	doubled := emitJccRel32(&s.Code, 0x85) // jnz
	emitMovRegImm32(&s.Code, RCX, 4)
	haveCap := emitJmpRel32(&s.Code, 0)
	patchRel32(&s.Code, doubled, len(s.Code))
	s.Code = append(s.Code, 0x48, 0xD1, 0xE1) // shl rcx, 1
	patchRel32(&s.Code, haveCap, len(s.Code))
	emitMovMemRbpReg(&s.Code, -24, RCX) // new cap

	emitMovRegReg(&s.Code, RDI, RCX)
	s.Code = append(s.Code, 0x48, 0xC1, 0xE7, 0x03) // shl rdi, 3
	s.emitCallNamed("__rt_alloc")
	emitMovMemRbpReg(&s.Code, -32, RAX) // new buf

	emitMovRegMemRbp(&s.Code, RDI, -8)
	emitMovRegMem(&s.Code, RAX, RDI) // old buf
	emitTestRegReg(&s.Code, RAX, RAX)
	noOld := emitJccRel32(&s.Code, 0x84) // jz
	emitMovMemRbpReg(&s.Code, -40, RAX)
	emitMovRegMemBaseDisp(&s.Code, RCX, RDI, 8) // old len
	emitMovRegMemRbp(&s.Code, RDI, -32)         // dst
	emitMovRegReg(&s.Code, RSI, RAX)            // src
	copy := len(s.Code)
	emitTestRegReg(&s.Code, RCX, RCX)
	copied := emitJccRel32(&s.Code, 0x84)
	emitMovRegMem(&s.Code, RAX, RSI)
	emitMovMemReg(&s.Code, RDI, RAX)
	emitAddRegImm32(&s.Code, RSI, 8)
	emitAddRegImm32(&s.Code, RDI, 8)
	emitSubRegImm32(&s.Code, RCX, 1)
	back := emitJmpRel32(&s.Code, 0)
	patchRel32(&s.Code, back, copy)
	patchRel32(&s.Code, copied, len(s.Code))
	emitMovRegMemRbp(&s.Code, RDI, -40)
	s.emitCallNamed("__rt_free")
	patchRel32(&s.Code, noOld, len(s.Code))

	emitMovRegMemRbp(&s.Code, RDI, -8)
	emitMovRegMemRbp(&s.Code, RAX, -32)
	emitMovMemReg(&s.Code, RDI, RAX)
	emitMovRegMemRbp(&s.Code, RAX, -24)
	emitMovMemBaseDispReg(&s.Code, RDI, 16, RAX)

	patchRel32(&s.Code, store, len(s.Code))
	emitMovRegMemRbp(&s.Code, RDI, -8)
	emitMovRegMemBaseDisp(&s.Code, RAX, RDI, 8) // len
	emitMovRegMem(&s.Code, RDX, RDI)            // buf
	emitMovRegReg(&s.Code, RCX, RAX)
	s.Code = append(s.Code, 0x48, 0xC1, 0xE1, 0x03) // shl rcx, 3
	emitAddRegReg(&s.Code, RDX, RCX)
	emitMovRegMemRbp(&s.Code, RCX, -16) // site
	emitMovMemReg(&s.Code, RDX, RCX)
	emitAddRegImm32(&s.Code, RAX, 1)
	emitMovMemBaseDispReg(&s.Code, RDI, 8, RAX)

	emitMovRegReg(&s.Code, RSP, RBP)
	emitPopReg(&s.Code, RBP)
	emitRet(&s.Code)
}

func (s *EmitState) initDeferHeader() {
	s.deferHdrOffset = s.declareLocal("__defer_hdr", 8)
	s.deferKindOffset = s.declareLocal("__defer_kind", 8)
	emitMovRegImm32(&s.Code, RDI, 24)
	s.emitCallNamed("__rt_alloc")
	emitMovMemRbpReg(&s.Code, s.deferHdrOffset, RAX)
	emitXorRegReg(&s.Code, RCX, RCX)
	emitMovMemReg(&s.Code, RAX, RCX)
	emitMovMemBaseDispReg(&s.Code, RAX, 8, RCX)
	emitMovMemBaseDispReg(&s.Code, RAX, 16, RCX)
	emitMovMemRbpReg(&s.Code, s.deferKindOffset, RCX)
}

type nativeDeferSite struct {
	Offset   int
	Captures []Local
}

func (s *EmitState) emitDeferRegistration(body *ast.BlockStatement) error {
	if body == nil || s.deferHdrOffset == 0 {
		return nil
	}
	var captures []Local
	for _, id := range ast.FreeIdentifiers(body) {
		loc := s.localByName(id.Value)
		if loc == nil {
			continue
		}
		if !loc.Cell {
			return fmt.Errorf("native: defer capture %s has no retained storage", id.Value)
		}
		captures = append(captures, *loc)
	}
	id := len(s.deferSites)
	s.deferSites = append(s.deferSites, nativeDeferSite{Captures: captures})
	emitMovRegImm32(&s.Code, RDI, int32(8+8*len(captures)))
	s.emitCallNamed("__rt_alloc")
	emitMovRegImm32(&s.Code, RCX, int32(id))
	emitMovMemReg(&s.Code, RAX, RCX)
	for i, loc := range captures {
		emitMovRegMemRbp(&s.Code, RDX, loc.Offset)
		emitMovMemBaseDispReg(&s.Code, RAX, 8+8*i, RDX)
		emitMovRegMem(&s.Code, RCX, RDX)
		emitAddRegImm32(&s.Code, RCX, 1)
		emitMovMemReg(&s.Code, RDX, RCX)
	}
	emitMovRegReg(&s.Code, RSI, RAX)
	emitMovRegMemRbp(&s.Code, RDI, s.deferHdrOffset)
	s.emitCallNamed("__rt_defer_push")
	skip := emitJmpRel32(&s.Code, 0)
	s.deferSites[id].Offset = len(s.Code)
	oldBody, oldJumps, oldDepth, oldLoops := s.emittingDeferBody, s.deferBodyJumps, s.deferBodyDepth, s.LoopStack
	s.emittingDeferBody = true
	s.deferBodyJumps = nil
	s.deferBodyDepth = len(s.Scopes)
	s.LoopStack = nil
	err := s.emitBlockInScope(body)
	for _, jump := range s.deferBodyJumps {
		patchRel32(&s.Code, jump, len(s.Code))
	}
	s.emittingDeferBody, s.deferBodyJumps, s.deferBodyDepth, s.LoopStack = oldBody, oldJumps, oldDepth, oldLoops
	if err != nil {
		return err
	}
	emitRet(&s.Code)
	patchRel32(&s.Code, skip, len(s.Code))
	return nil
}

// jumpToDeferExit preserves RAX and RDX and joins the function epilogue.
func (s *EmitState) jumpToDeferExit(kind int32) bool {
	if s.deferHdrOffset == 0 {
		return false
	}
	// The VM stops deferred-action execution when a deferred body panics. At
	// this point the current action has already been popped from the runtime
	// stack, so clearing the remaining length prevents older actions from
	// running while the panic is propagated.
	if s.emittingDeferBody && kind == deferExitPanic {
		emitMovRegMemRbp(&s.Code, R11, s.deferHdrOffset)
		emitXorRegReg(&s.Code, RCX, RCX)
		emitMovMemBaseDispReg(&s.Code, R11, 8, RCX)
	}
	emitMovRegImm32(&s.Code, RCX, kind)
	emitMovMemRbpReg(&s.Code, s.deferKindOffset, RCX)
	site := emitJmpRel32(&s.Code, 0)
	s.deferCleanupJumps = append(s.deferCleanupJumps, site)
	return true
}

// emitDeferCleanup runs registered bodies in LIFO order, then drops locals.
// Bodies are emitted once and observe the live frame. A skipped branch never
// pushes its site, and a loop pushes one site per iteration.
func (s *EmitState) emitDeferCleanup() error {
	start := len(s.Code)
	for _, site := range s.deferCleanupJumps {
		patchRel32(&s.Code, site, start)
	}
	emitPushReg(&s.Code, RAX)
	emitPushReg(&s.Code, RDX)

	loop := len(s.Code)
	emitMovRegMemRbp(&s.Code, RDI, s.deferHdrOffset)
	emitMovRegMemBaseDisp(&s.Code, RAX, RDI, 8)
	emitTestRegReg(&s.Code, RAX, RAX)
	empty := emitJccRel32(&s.Code, 0x84) // jz
	emitSubRegImm32(&s.Code, RAX, 1)
	emitMovMemBaseDispReg(&s.Code, RDI, 8, RAX)
	emitMovRegMem(&s.Code, RDX, RDI)
	emitMovRegReg(&s.Code, RCX, RAX)
	s.Code = append(s.Code, 0x48, 0xC1, 0xE1, 0x03) // shl rcx, 3
	emitAddRegReg(&s.Code, RDX, RCX)
	emitMovRegMem(&s.Code, RAX, RDX) // site id

	// Each entry points at a record containing this execution's retained cells.
	actionOffset := s.declareLocal("__defer_action", 8)
	emitMovMemRbpReg(&s.Code, actionOffset, RAX)
	emitMovRegMem(&s.Code, RAX, RAX)
	bodyJumps := make([]int, len(s.deferSites))
	for id := range s.deferSites {
		emitCmpRegImm32(&s.Code, RAX, int32(id))
		bodyJumps[id] = emitJccRel32(&s.Code, 0x84)
	}
	missing := emitJmpRel32(&s.Code, 0)
	patchRel32(&s.Code, missing, loop)
	for id, site := range s.deferSites {
		patchRel32(&s.Code, bodyJumps[id], len(s.Code))
		emitMovRegMemRbp(&s.Code, RAX, actionOffset)
		for i, loc := range site.Captures {
			emitMovRegMemBaseDisp(&s.Code, RCX, RAX, 8+8*i)
			emitMovMemRbpReg(&s.Code, loc.Offset, RCX)
		}
		call := emitCallRel32(&s.Code, 0)
		patchRel32(&s.Code, call, site.Offset)
		for i, loc := range site.Captures {
			emitMovRegMemRbp(&s.Code, RAX, actionOffset)
			emitMovRegMemBaseDisp(&s.Code, RDI, RAX, 8+8*i)
			s.emitDropReg(cellDropSpec(loc), RDI)
		}
		emitMovRegMemRbp(&s.Code, RDI, actionOffset)
		s.emitCallNamed("__rt_free")
		back := emitJmpRel32(&s.Code, 0)
		patchRel32(&s.Code, back, loop)
	}
	patchRel32(&s.Code, empty, len(s.Code))

	// Free the site buffer, then the header. A null buffer is a no-op.
	emitMovRegMemRbp(&s.Code, RDI, s.deferHdrOffset)
	emitMovRegMem(&s.Code, RSI, RDI)
	emitPushReg(&s.Code, RSI)
	s.emitCallNamed("__rt_free")
	emitPopReg(&s.Code, RDI)
	emitTestRegReg(&s.Code, RDI, RDI)
	skipBuf := emitJccRel32(&s.Code, 0x84)
	s.emitCallNamed("__rt_free")
	patchRel32(&s.Code, skipBuf, len(s.Code))
	emitXorRegReg(&s.Code, RCX, RCX)
	emitMovMemRbpReg(&s.Code, s.deferHdrOffset, RCX)

	emitPopReg(&s.Code, RDX)
	emitPopReg(&s.Code, RAX)
	emitMovRegMemRbp(&s.Code, RCX, s.deferKindOffset)
	emitCmpRegImm32(&s.Code, RCX, deferExitPanic)
	panicPath := emitJccRel32(&s.Code, 0x84)
	emitCmpRegImm32(&s.Code, RCX, deferExitPropagate)
	propagatePath := emitJccRel32(&s.Code, 0x84)

	emitPushReg(&s.Code, RDX)
	s.emitDropsFrom(0)
	emitPopReg(&s.Code, RDX)
	s.emitTraceExit("ok")
	emitMovRegReg(&s.Code, RSP, RBP)
	emitPopReg(&s.Code, RBP)
	emitRet(&s.Code)

	patchRel32(&s.Code, panicPath, len(s.Code))
	s.emitTraceExit("panic")
	emitPushReg(&s.Code, RDX)
	s.emitDropsFrom(0)
	emitPopReg(&s.Code, RDX)
	emitMovRegReg(&s.Code, RDI, RAX)
	s.emitCallNamed("__rt_panic")

	patchRel32(&s.Code, propagatePath, len(s.Code))
	emitMovRegReg(&s.Code, RSP, RBP)
	emitPopReg(&s.Code, RBP)
	emitRet(&s.Code)
	return nil
}
