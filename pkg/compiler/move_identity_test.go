package compiler

import (
	"github.com/baxromumarov/bak/pkg/ast"
	sharedir "github.com/baxromumarov/bak/pkg/ir"
	"github.com/baxromumarov/bak/pkg/token"
	"testing"
)

func TestIRMovesUsesExactUseIdentity(t *testing.T) {
	c := New()
	id := &ast.Identifier{Token: token.Token{Line: 4, Column: 8}, Value: "name"}
	other := &ast.Identifier{Token: id.Token, Value: id.Value}
	field := &ast.FieldAccessExpression{Object: id, Field: &ast.Identifier{Value: "field"}}
	c.typedIR = &sharedir.Module{Facts: map[ast.Expression]sharedir.ExpressionFact{
		id: {UseID: 1, MoveID: 7, Move: true}, field: {UseID: 2, MoveID: 8, Move: true},
	}}
	if !c.irMoves(id, "name") {
		t.Fatal("recorded move not applied")
	}
	if c.irMoves(other, "name") {
		t.Fatal("same name and coordinates confused distinct uses")
	}
	if c.irMoves(field, "name") {
		t.Fatal("projection took entire aggregate")
	}
	delete(c.typedIR.Facts, id)
	if c.irMoves(id, "name") {
		t.Fatal("invented a move absent from checker facts")
	}
}
