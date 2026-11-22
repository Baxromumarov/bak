package native

import "github.com/baxromumarov/bak/pkg/ast"

func (s *EmitState) irMoveID(expr ast.Expression) int {
	fact, _ := s.expressionFact(expr)
	if fact.Move {
		return fact.MoveID
	}
	return 0
}
