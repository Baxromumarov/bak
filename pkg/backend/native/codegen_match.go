package native

import (
	"fmt"

	"github.com/baxromumarov/bak/pkg/ast"
)

func (s *EmitState) emitMatch(expr *ast.MatchExpression) error {
	if expr == nil {
		return nil
	}
	spec := s.exprDropSpec(expr.Value)
	s.consumeNext = true
	if err := s.emitExpression(expr.Value); err != nil {
		return err
	}
	if s.isRefExpression(expr.Value) {
		s.emitDerefBorrow()
	}
	s.enterScope()
	matchOffset := s.declareLocal("__match_val", 8)
	s.setLocalSpec("__match_val", spec, spec.Kind != DropNone)
	emitMovMemRbpReg(&s.Code, matchOffset, RAX)
	s.inferSwitchExprPayloadTypes(expr.Value)
	valueName := "__match_val"
	if ident, ok := expr.Value.(*ast.Identifier); ok {
		valueName = ident.Value
	}

	var endJumps []int
	for _, arm := range expr.Arms {
		if arm == nil || arm.Pattern == nil {
			continue
		}
		skip, err := s.emitMatchPattern(arm.Pattern, matchOffset, valueName, spec)
		if err != nil {
			return err
		}
		s.consumeNext = true
		if err := s.emitExpression(arm.Body); err != nil {
			s.popScope()
			return err
		}
		s.emitDropsFrom(len(s.Scopes) - 1)
		s.popScope()
		endJumps = append(endJumps, emitJmpRel32(&s.Code, 0))
		patchU32(s.Code, skip, uint32(len(s.Code)-(skip+4)))
	}
	emitMovRegImm32(&s.Code, RAX, 0)
	for _, jump := range endJumps {
		patchU32(s.Code, jump, uint32(len(s.Code)-(jump+4)))
	}
	s.emitDropsFrom(len(s.Scopes) - 1)
	s.popScope()
	return nil
}

func (s *EmitState) emitMatchPattern(pattern ast.Expression, matchOffset int, valueName string, spec DropSpec) (int, error) {
	variant, bindings, err := matchPatternParts(pattern)
	if err != nil {
		return 0, err
	}
	tag := int32(s.findEnumVariantTagByName(variant))
	if tag < 0 {
		return 0, fmt.Errorf("native: unknown match variant %s", variant)
	}
	tagged := s.isTaggedEnumVariant(variant)
	emitMovRegMemRbp(&s.Code, RAX, matchOffset)
	if tagged {
		emitPushReg(&s.Code, RAX)
		s.emitLoadValueAt(0)
		emitMovRegReg(&s.Code, RCX, RAX)
		emitPopReg(&s.Code, RAX)
		emitCmpRegImm32(&s.Code, RCX, tag)
	} else if len(bindings) == 0 {
		emitCmpRegImm32(&s.Code, RAX, tag)
	} else {
		return 0, fmt.Errorf("native: match payload binding on non-tagged variant %s", variant)
	}
	skip := emitJneRel32(&s.Code, 0)
	s.enterScope()
	for i, name := range bindings {
		if name == "" || name == "_" {
			continue
		}
		offset := s.declareLocal(name, 8)
		s.applyMatchBindingType(name, variant, valueName)
		payload := matchPayloadSpec(spec, int(tag), i)
		s.setLocalSpec(name, payload, payload.Kind != DropNone)
		if ed, _, ok := s.findEnumDeclByVariantName(variant); ok {
			for _, v := range ed.Variants {
				if v.Name.Value == variant && i < len(v.Fields) {
					s.applyBindingType(name, v.Fields[i])
				}
			}
		}
		if !tagged {
			continue
		}
		emitMovRegMemRbp(&s.Code, RAX, matchOffset)
		emitMovRegMemBaseDisp(&s.Code, RDX, RAX, 8+(8*i))
		emitMovMemRbpReg(&s.Code, offset, RDX)
		if payload.Kind != DropNone {
			emitXorRegReg(&s.Code, RCX, RCX)
			emitMovMemBaseDispReg(&s.Code, RAX, 8+8*i, RCX)
		}
	}
	return skip, nil
}

func matchPayloadSpec(spec DropSpec, tag, index int) DropSpec {
	if spec.Kind == DropResult && index == 0 {
		if tag == 0 && spec.Ok != nil {
			return *spec.Ok
		}
		if tag == 1 && spec.Err != nil {
			return *spec.Err
		}
	}
	for _, variant := range spec.Variants {
		if variant.Tag == tag && index < len(variant.Payloads) {
			return variant.Payloads[index]
		}
	}
	return DropSpec{}
}

func (s *EmitState) applyMatchBindingType(name, variant, valueName string) {
	switch variant {
	case "Ok":
		if t, ok := s.ResultOkTypes[valueName]; ok {
			s.applyBindingType(name, t)
		} else if t, ok := s.ResultOkTypes["__switch_val"]; ok {
			s.applyBindingType(name, t)
		} else if t, ok := s.ResultOkTypes["__match_val"]; ok {
			s.applyBindingType(name, t)
		}
	case "Err":
		if t, ok := s.ResultErrTypes[valueName]; ok {
			s.applyBindingType(name, t)
		} else if t, ok := s.ResultErrTypes["__switch_val"]; ok {
			s.applyBindingType(name, t)
		}
	}
}

func matchPatternParts(pattern ast.Expression) (string, []string, error) {
	switch v := pattern.(type) {
	case *ast.Identifier:
		return v.Value, nil, nil
	case *ast.EnumVariantExpression:
		names := make([]string, len(v.Values))
		for i, value := range v.Values {
			ident, ok := value.(*ast.Identifier)
			if !ok {
				return "", nil, fmt.Errorf("native: match binding must be a name")
			}
			names[i] = ident.Value
		}
		if v.Variant == nil {
			return "", nil, fmt.Errorf("native: match pattern has no variant")
		}
		return v.Variant.Value, names, nil
	case *ast.CallExpression:
		ident, ok := v.Function.(*ast.Identifier)
		if !ok {
			return "", nil, fmt.Errorf("native: unsupported match pattern")
		}
		names := make([]string, len(v.Arguments))
		for i, arg := range v.Arguments {
			binding, ok := arg.(*ast.Identifier)
			if !ok {
				return "", nil, fmt.Errorf("native: match binding must be a name")
			}
			names[i] = binding.Value
		}
		return ident.Value, names, nil
	default:
		return "", nil, fmt.Errorf("native: unsupported match pattern %T", pattern)
	}
}
