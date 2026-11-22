package typechecker

import (
	"sort"
	"strings"

	"github.com/baxromumarov/bak/pkg/ast"
	"github.com/baxromumarov/bak/pkg/diagnostics"
)

func (tc *TypeChecker) inferMatchType(expr *ast.MatchExpression) ast.TypeExpression {
	if expr == nil {
		return nil
	}
	scrutinee := tc.inferType(expr.Value)
	if _, borrowed := tc.resolveType(scrutinee).(*ast.BorrowType); borrowed {
		tc.addErrorWithHelp(expr.Pos().Line, expr.Pos().Column,
			"match an owned Result or enum value",
			"matching a borrowed value is not supported yet; move or clone the owned value first",
		)
		return nil
	}
	tc.trackMoveFromExpression(expr.Value, expr.Pos(), MovedByCall, "match")
	enumDef := tc.resolveSwitchEnumDef(scrutinee)
	if enumDef == nil {
		tc.addErrorWithHelp(expr.Pos().Line, expr.Pos().Column,
			"match a Result or an enum value",
			"match scrutinee must be an enum or Result",
		)
		return nil
	}

	covered := map[string]bool{}
	parent := tc.env
	var branches []ownershipBranch
	var result ast.TypeExpression
	for _, arm := range expr.Arms {
		if arm == nil || arm.Pattern == nil {
			continue
		}
		name := tc.switchCaseVariantName(arm.Pattern)
		if covered[name] {
			tc.addError(arm.Pattern.Pos().Line, arm.Pattern.Pos().Column, "unreachable duplicate match arm: "+name)
		}
		if name != "" {
			if _, ok := enumDef.Variants[name]; ok {
				covered[name] = true
			}
		}
		armEnv := NewIsolatedTypeEnv(parent)
		tc.env = armEnv
		if !tc.tryMatchEnumCase(arm.Pattern, enumDef) {
			tc.addError(arm.Pattern.Pos().Line, arm.Pattern.Pos().Column, "match pattern must name a variant of the scrutinee")
		}
		armType := tc.inferType(arm.Body)
		bodyPos := expr.Pos()
		if arm.Body != nil {
			bodyPos = arm.Body.Pos()
		}
		tc.trackMoveFromExpression(arm.Body, bodyPos, MovedByReturn, "match")
		branches = append(branches, captureOwnershipBranch(armEnv, parent).withLabel(name))
		tc.env = parent
		if armType == nil {
			continue
		}
		if result == nil {
			result = armType
			continue
		}
		if !tc.typesMatch(result, armType) {
			tc.errorTypeMismatch(bodyPos, typeToString(result), typeToString(armType), "match arm", arm.Body)
		}
	}
	mergeOwnershipBranches(parent, branches...)

	missing := make([]string, 0)
	for name := range enumDef.Variants {
		if !covered[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		quoted := make([]string, len(missing))
		for i, name := range missing {
			quoted[i] = "'" + name + "'"
		}
		list := strings.Join(quoted, ", ")
		tc.emitWithHelp(diagnostics.ErrMatchNotExhaustive, expr.Pos(), map[string]any{
			"arm": list,
		}, "add an arm for "+list)
	}
	return result
}
