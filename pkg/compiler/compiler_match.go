package compiler

import (
	"github.com/baxromumarov/bak/pkg/ast"
)

func (c *Compiler) compileMatchExpression(expr *ast.MatchExpression) error {
	if expr == nil {
		return nil
	}
	if err := c.compileExpression(expr.Value); err != nil {
		return err
	}
	c.beginScope()
	c.addLocal("$match")
	slot := c.resolveLocal("$match")
	c.materializeEscapingLocalSlot(slot)
	matchDepth := c.scopeDepth

	exitJumps := make([]int, 0, len(expr.Arms))
	for _, arm := range expr.Arms {
		if arm == nil {
			continue
		}
		var jump int
		state := switchCasePatternState{}
		if builtinID, boundName, ok := resultPatternBinding(arm.Pattern); ok {
			state.boundVar = boundName
			if builtinID == BUILTIN_IS_OK {
				state.isOkPattern = true
			} else {
				state.isErrPattern = true
			}
			jump = c.emitSwitchBuiltinPatternJump(slot, builtinID)
		} else if names, patternJump, ok := c.matchUserEnumCasePattern(arm.Pattern, slot); ok {
			state.isUserEnumPattern = true
			state.boundVars = names
			jump = patternJump
		} else {
			c.emitGetLocalValue(slot)
			if err := c.compileExpression(arm.Pattern); err != nil {
				return err
			}
			c.emit(OP_EQ)
			jump = c.emitJump(OP_JMP_IF_TRUE)
		}
		nextArm := c.emitJump(OP_JMP)
		c.patchJump(jump)
		c.beginSwitchCaseScope(slot, state)
		if err := c.compileExpression(arm.Body); err != nil {
			return err
		}
		c.unwindMatchLocals(matchDepth)
		exitJumps = append(exitJumps, c.emitJump(OP_JMP))
		c.patchJump(nextArm)
	}

	c.emitConstant(NewString("non-exhaustive match"))
	c.emit(OP_PANIC)
	// The VM unwinds before the next instruction. The verifier still falls
	// through OP_PANIC, so this return keeps that path from joining the result.
	c.emit(OP_RETURN_VOID)
	for _, jump := range exitJumps {
		c.patchJump(jump)
	}
	c.emit(OP_SWAP)
	c.emit(OP_DROP)
	if len(c.locals) > 0 {
		c.locals = c.locals[:len(c.locals)-1]
	}
	if c.scopeDepth > 0 {
		c.scopeDepth--
	}
	return nil
}

// unwindMatchLocals drops pattern bindings that sit under the arm result.
func (c *Compiler) unwindMatchLocals(depth int) {
	for len(c.locals) > 0 && c.locals[len(c.locals)-1].Depth > depth {
		c.emit(OP_SWAP)
		c.emit(OP_DROP)
		c.locals = c.locals[:len(c.locals)-1]
	}
	c.scopeDepth = depth
}
