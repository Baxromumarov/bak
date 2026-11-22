package typechecker

import (
	"strings"

	"github.com/baxromumarov/bak/pkg/ast"
	"github.com/baxromumarov/bak/pkg/diagnostics"
	"github.com/baxromumarov/bak/pkg/strfmt"
)

func (tc *TypeChecker) movedParameterType(moveInfo *MoveInfo) ast.TypeExpression {
	if moveInfo == nil || moveInfo.Detail == "" || moveInfo.ParamIndex < 0 || tc.env == nil {
		return nil
	}
	if sig, ok := tc.env.LookupFunction(moveInfo.Detail); ok && moveInfo.ParamIndex < len(sig.Parameters) {
		return sig.Parameters[moveInfo.ParamIndex]
	}
	alias, method, ok := strings.Cut(moveInfo.Detail, ".")
	if !ok || tc.importedSymbols == nil {
		return nil
	}
	symbols := tc.importedSymbols[alias]
	if symbols == nil || symbols[method] == nil {
		return nil
	}
	fn, ok := symbols[method].Node.(*ast.FunctionDecl)
	if !ok || fn == nil || moveInfo.ParamIndex >= len(fn.Parameters) || fn.Parameters[moveInfo.ParamIndex] == nil {
		return nil
	}
	return fn.Parameters[moveInfo.ParamIndex].Type
}

// stringCloneCall is a typechecking repair for an owned string argument.
// It is offered only when an imported clone accepts &string and returns string.
func (tc *TypeChecker) stringCloneCall(name string) (string, bool) {
	if tc == nil || name == "" || strings.ContainsAny(name, ".[") {
		return "", false
	}
	for alias, symbols := range tc.importedSymbols {
		if alias == "" || strings.HasPrefix(alias, "_") || symbols == nil || symbols["clone"] == nil {
			continue
		}
		fn, ok := symbols["clone"].Node.(*ast.FunctionDecl)
		if !ok || fn == nil || len(fn.Parameters) != 1 || fn.Parameters[0] == nil {
			continue
		}
		borrow, ok := fn.Parameters[0].Type.(*ast.BorrowType)
		if !ok || borrow == nil || borrow.Mutable || typeToString(borrow.Inner) != "string" {
			continue
		}
		if typeToString(fn.ReturnType) != "string" {
			continue
		}
		return alias + ".clone(&" + name + ")", true
	}
	return "", false
}

func (tc *TypeChecker) errorUseAfterMoveAt(varName string, pos ast.Position, moveInfo *MoveInfo) {
	paramType := tc.movedParameterType(moveInfo)
	borrow, borrowMut := (*ast.BorrowType)(nil), false
	if bt, ok := paramType.(*ast.BorrowType); ok {
		borrow = bt
		borrowMut = bt.Mutable
	}
	help := strfmt.Named("how to fix: clone '{varName}' before the use if the original value is still needed", "varName", varName)
	if moveInfo != nil {
		switch moveInfo.Reason {
		case MovedByCall:
			if borrow != nil {
				form := "&" + varName
				if borrowMut {
					form = "&mut " + varName
				}
				help = strfmt.Named(
					"how to fix: pass '{form}' because '{detail}' accepts a borrow. cloning '{varName}' is a separate allocation",
					"form", form,
					"detail", moveInfo.Detail,
					"varName", varName,
				)
			} else if moveInfo.Detail != "" {
				help = strfmt.Named(
					"how to fix: clone '{varName}' before the call to '{detail}'. cloning allocates a new value",
					"varName", varName,
					"detail", moveInfo.Detail,
				)
			} else {
				help = strfmt.Named(
					"how to fix: clone '{varName}' before the call. cloning allocates a new value",
					"varName", varName,
				)
			}
		case MovedByAssignment:
			help = strfmt.Named(
				"how to fix: clone '{varName}' before assigning it elsewhere",
				"varName", varName,
			)
		case MovedByReturn:
			help = strfmt.Named("how to fix: clone '{varName}' before returning if the original value is still needed", "VarName", varName)
		}
	}
	err := TypeError{
		Code:    diagnostics.ErrUseAfterMove,
		Tier:    TierFatal,
		Line:    pos.Line,
		Column:  pos.Column,
		Message: strfmt.Named("use of moved value '{varName}'", "VarName", varName),
		Help:    help,
	}
	if paramType != nil {
		err.Help += strfmt.Named("; expected parameter type {Type}", "Type", typeToString(paramType))
	}
	if moveInfo != nil {
		err.Note = strfmt.Named("where moved: value was {Reason}", "Reason", moveInfo.Reason)
		if moveInfo.Detail != "" {
			err.Note += strfmt.Named(" by '{Detail}'", "Detail", moveInfo.Detail)
		}
		if moveInfo.ID > 0 {
			err.Note += strfmt.Named(" (move {ID})", "ID", moveInfo.ID)
		}
		err.NoteLoc = strfmt.Named("line {Line}:{Column}", "Line", moveInfo.Line, "Column", moveInfo.Column)
		if moveInfo.Branch != "" {
			err.Notes = append(err.Notes, diagnostics.Note{
				Message: strfmt.Named("path to the join: moved on the {branch} path", "branch", moveInfo.Branch),
				Line:    moveInfo.Line,
				Column:  moveInfo.Column,
				File:    tc.currentPkgPath,
			})
		}
		if moveInfo.Reason == MovedByCall && moveInfo.Line > 0 && borrow != nil {
			origin := ast.Position{Line: moveInfo.Line, Column: moveInfo.Column}
			if borrowMut {
				err.Fixes = []diagnostics.Fix{
					makeReplacementFix("pass `&mut "+varName+"`", varName, "&mut "+varName, origin),
				}
			} else {
				err.Fixes = []diagnostics.Fix{
					makeReplacementFix("pass `&"+varName+"`", varName, "&"+varName, origin),
				}
			}
		} else if moveInfo.Reason == MovedByCall && moveInfo.Line > 0 && borrow == nil && typeToString(paramType) == "string" {
			if call, ok := tc.stringCloneCall(varName); ok {
				origin := ast.Position{Line: moveInfo.Line, Column: moveInfo.Column}
				err.Fixes = []diagnostics.Fix{
					makeReplacementFix("clone '"+varName+"' before the call", varName, call, origin),
				}
			}
		}
	}
	if tc.env != nil {
		binding := varName
		if i := strings.IndexAny(varName, ".["); i > 0 {
			binding = varName[:i]
		}
		if info, ok := tc.env.LookupSymbol(binding); ok && info != nil && info.Line > 0 {
			err.Notes = append(err.Notes, diagnostics.Note{
				Message: strfmt.Named("declared here: `{varName}`", "varName", binding),
				Line:    info.Line,
				Column:  info.Column,
				File:    tc.currentPkgPath,
			})
		}
	}
	tc.addFatalError(err)
}

func (tc *TypeChecker) errorCannotMoveAt(varName string, pos ast.Position, reason string, borrowInfo *BorrowInfo) {
	diag := TypeError{
		Code:    diagnostics.ErrMoveWhileBorrowed,
		Tier:    TierFatal,
		Line:    pos.Line,
		Column:  pos.Column,
		Message: strfmt.Named("cannot move '{varName}' because it is {reason}", "VarName", varName, "Reason", reason),
		Help: strfmt.Named(
			"how to fix: finish active borrows of '{varName}' before moving it, or clone '{varName}' first",
			"varName", varName,
		),
	}
	if borrowInfo != nil && borrowInfo.Line > 0 {
		state := "borrowed"
		if borrowInfo.Mutable {
			state = "mutably borrowed"
		} else {
			state = "immutably borrowed"
		}
		diag.Note = strfmt.Named("where borrowed: '{varName}' became {state} here", "VarName", varName, "State", state)
		diag.NoteLoc = strfmt.Named("line {Line}:{Column}", "Line", borrowInfo.Line, "Column", borrowInfo.Column)
	}
	diag.Notes = append(diag.Notes, diagnostics.Note{
		Message: strfmt.Named("borrow of '{varName}' ends at the end of its scope", "varName", varName),
	})
	tc.addFatalError(diag)
}

func (tc *TypeChecker) errorBorrowConflictAt(
	varName string,
	pos ast.Position,
	attemptedBorrow,
	existingState string,
	borrowInfo *BorrowInfo,
) {
	help := "reorder operations or introduce a new scope to separate borrows"
	switch {
	case attemptedBorrow == "borrow as mutable" && existingState == "immutably borrowed":
		help = strfmt.Named(
			"drop immutable borrows of '{varName}' before taking '&mut {varName}'",
			"varName", varName,
		)
	case attemptedBorrow == "borrow as immutable" && existingState == "mutably borrowed":
		help = strfmt.Named(
			"finish the mutable borrow of '{varName}' before taking '&{varName}'",
			"varName", varName,
		)
	}
	help = "how to fix: " + help
	diag := TypeError{
		Code:    diagnostics.ErrBorrowConflict,
		Tier:    TierFatal,
		Line:    pos.Line,
		Column:  pos.Column,
		Message: strfmt.Named("cannot borrow '{varName}' as {attemptedBorrow} because it is already {existingState}", "VarName", varName, "AttemptedBorrow", attemptedBorrow, "ExistingState", existingState),
		Help:    help,
	}
	if borrowInfo != nil && borrowInfo.Line > 0 {
		state := "immutable borrow"
		if borrowInfo.Mutable {
			state = "mutable borrow"
		}
		diag.Note = strfmt.Named("where borrowed: active {state} of '{varName}' starts here", "State", state, "VarName", varName)
		diag.NoteLoc = strfmt.Named("line {Line}:{Column}", "Line", borrowInfo.Line, "Column", borrowInfo.Column)
	}
	diag.Notes = append(diag.Notes, diagnostics.Note{
		Message: strfmt.Named("borrow of '{varName}' ends at the end of its scope", "varName", varName),
	})
	tc.addFatalError(diag)
}

func (tc *TypeChecker) errorMutabilityRequiredAt(
	varName string,
	pos ast.Position,
	operation string,
) {
	helpMsg := "declare the variable as 'mut var'"
	if tc.currentReceiver != "" && varName == tc.currentReceiver {
		helpMsg = "mark the method as 'mut func'"
	}

	tc.emitWithHelp(diagnostics.ErrMutabilityRequired, pos, map[string]any{
		"operation": operation,
		"varName":   varName,
	}, helpMsg)
}
