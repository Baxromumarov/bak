package ast

// FreeIdentifiers returns the first use of each name not declared inside a
// block, in source order. Members, types and pattern constructors are not uses.
// Consumers resolve these names in the environment at the registration site.
func FreeIdentifiers(body *BlockStatement) []*Identifier {
	var out []*Identifier
	seen := map[string]bool{}
	scopes := []map[string]bool{{}}
	bind := func(name string) { scopes[len(scopes)-1][name] = true }
	use := func(id *Identifier) {
		if id == nil || id.Value == "_" {
			return
		}
		for i := len(scopes) - 1; i >= 0; i-- {
			if scopes[i][id.Value] {
				return
			}
		}
		if !seen[id.Value] {
			seen[id.Value] = true
			out = append(out, id)
		}
	}
	var expr func(Expression)
	var stmt func(Statement)
	var block func(*BlockStatement)
	pattern := func(e Expression) {
		var values []Expression
		switch p := e.(type) {
		case *EnumVariantExpression:
			values = p.Values
		case *CallExpression:
			values = p.Arguments
		case *MethodCallExpression:
			values = p.Arguments
		}
		for _, value := range values {
			if id, ok := value.(*Identifier); ok {
				bind(id.Value)
			}
		}
	}
	block = func(b *BlockStatement) {
		if b == nil {
			return
		}
		scopes = append(scopes, map[string]bool{})
		for _, s := range b.Statements {
			stmt(s)
		}
		scopes = scopes[:len(scopes)-1]
	}
	expr = func(e Expression) {
		switch n := e.(type) {
		case *Identifier:
			use(n)
		case *MutableIdentifier:
			use(&Identifier{Token: n.Token, Value: n.Value})
		case *FieldAccessExpression:
			expr(n.Object)
		case *IndexExpression:
			expr(n.Left)
			expr(n.Index)
		case *CallExpression:
			expr(n.Function)
			for _, a := range n.Arguments {
				expr(a)
			}
		case *MethodCallExpression:
			expr(n.Object)
			for _, a := range n.Arguments {
				expr(a)
			}
		case *InfixExpression:
			expr(n.Left)
			expr(n.Right)
		case *PrefixExpression:
			expr(n.Right)
		case *BorrowExpression:
			expr(n.Value)
		case *DerefExpression:
			expr(n.Value)
		case *UnwrapExpression:
			expr(n.Value)
		case *TypeConversion:
			expr(n.Value)
		case *RangeExpression:
			expr(n.Start)
			expr(n.End)
		case *TupleExpression:
			for _, a := range n.Elements {
				expr(a)
			}
		case *VecLiteral:
			for _, a := range n.Elements {
				expr(a)
			}
		case *FStringLiteral:
			for _, a := range n.Elements {
				expr(a)
			}
		case *EnumVariantExpression:
			for _, a := range n.Values {
				expr(a)
			}
		case *StructLiteral:
			for _, name := range n.FieldOrder {
				expr(n.Fields[name])
			}
		case *MatchExpression:
			expr(n.Value)
			for _, arm := range n.Arms {
				if arm != nil {
					scopes = append(scopes, map[string]bool{})
					pattern(arm.Pattern)
					expr(arm.Body)
					scopes = scopes[:len(scopes)-1]
				}
			}
		case *FunctionLiteral:
			scopes = append(scopes, map[string]bool{})
			for _, p := range n.Parameters {
				bind(p.Name.Value)
			}
			block(n.Body)
			scopes = scopes[:len(scopes)-1]
		}
	}
	stmt = func(s Statement) {
		switch n := s.(type) {
		case *VarStatement:
			expr(n.Value)
			bind(n.Name.Value)
		case *ConstStatement:
			expr(n.Value)
			bind(n.Name.Value)
		case *MultiVarStatement:
			expr(n.Value)
			for _, id := range n.Names {
				bind(id.Value)
			}
		case *VarBlock:
			for _, s := range n.Variables {
				stmt(s)
			}
		case *ConstBlock:
			for _, s := range n.Constants {
				stmt(s)
			}
		case *BlockStatement:
			block(n)
		case *ExpressionStatement:
			expr(n.Expression)
		case *AssignmentStatement:
			expr(n.Left)
			expr(n.Value)
		case *ReturnStatement:
			expr(n.ReturnValue)
		case *PanicStatement:
			expr(n.Message)
		case *DeferStatement:
			block(n.Body)
		case *UnsafeBlock:
			block(n.Body)
		case *IfStatement:
			expr(n.Condition)
			block(n.Consequence)
			block(n.Alternative)
		case *WhileStatement:
			expr(n.Condition)
			block(n.Body)
		case *ForStatement:
			expr(n.Iterable)
			scopes = append(scopes, map[string]bool{})
			bind(n.Variable.Value)
			block(n.Body)
			scopes = scopes[:len(scopes)-1]
		case *SwitchStatement:
			expr(n.Value)
			for _, arm := range n.Cases {
				scopes = append(scopes, map[string]bool{})
				for _, p := range arm.Values {
					pattern(p)
				}
				block(arm.Body)
				scopes = scopes[:len(scopes)-1]
			}
		}
	}
	block(body)
	return out
}

func DeferredNames(body *BlockStatement) map[string]bool {
	names := map[string]bool{}
	Walk(body, func(node Node) {
		if d, ok := node.(*DeferStatement); ok {
			for _, id := range FreeIdentifiers(d.Body) {
				names[id.Value] = true
			}
		}
	})
	return names
}
