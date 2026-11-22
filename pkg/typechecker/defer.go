package typechecker

import "github.com/baxromumarov/bak/pkg/ast"

func (tc *TypeChecker) checkDefer(ds *ast.DeferStatement) {
	if ds.Body == nil {
		return
	}
	// A deferred body runs later, but it takes ownership decisions when it is
	// registered. Check it in an isolated environment first, then merge its
	// moves into the enclosing state.
	old, ret := tc.env, tc.currentFuncRet
	for _, id := range ast.FreeIdentifiers(ds.Body) {
		info, ok := old.LookupSymbol(id.Value)
		if !ok {
			continue
		}
		tc.inferType(id) // reject registration after an earlier move
		if _, borrowed := info.Type.(*ast.BorrowType); borrowed {
			tc.addErrorAt(id.Pos(), "defer cannot retain a borrowed binding; capture its owner instead")
		}
	}
	tc.env = NewIsolatedTypeEnv(old)
	tc.currentFuncRet = &ast.VoidType{}
	tc.checkBlockStatement(ds.Body)
	deferred := captureOwnershipBranch(tc.env, old)
	tc.env, tc.currentFuncRet = old, ret

	// A move in a deferred body reserves the binding immediately. A
	// non-moving capture is retained as a shared deferred borrow, and cannot
	// subsequently be moved out of the enclosing scope.
	mergeOwnershipBranches(old, deferred)
	for _, id := range ast.FreeIdentifiers(ds.Body) {
		info, ok := old.LookupSymbol(id.Value)
		if !ok || old.IsMoved(id.Value) || old.HasMovedPart(id.Value) {
			continue
		}
		if _, borrowed := info.Type.(*ast.BorrowType); borrowed {
			continue
		}
		tc.deferredBindings[info] = ds.Pos()
	}
}

func (tc *TypeChecker) rejectsDeferredMove(expr ast.Expression, pos ast.Position) bool {
	root, _, ok := ownershipPath(expr)
	if !ok {
		return false
	}
	info, ok := tc.env.LookupSymbol(root)
	if !ok {
		return false
	}
	where, captured := tc.deferredBindings[info]
	if !captured {
		return false
	}
	typ := tc.resolvedTypes[expr]
	if typ == nil {
		typ = info.Type
	}
	if tc.isCopyType(typ) {
		return false
	}
	tc.errorCannotMoveAt(root, pos, "retained by defer", &BorrowInfo{Line: where.Line, Column: where.Column})
	return true
}
