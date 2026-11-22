package native

// Cells retain a binding until both its lexical owner and all deferred readers
// release it. Each loop execution allocates its own block-local cell.
func (s *EmitState) promoteDeferCell(name string) {
	loc := s.localByName(name)
	if loc == nil || loc.Cell || !s.deferCellNames[name] || s.RefVariables[name] || s.InOutVariables[name] {
		return
	}
	emitMovRegImm32(&s.Code, RDI, 16)
	s.emitCallNamed("__rt_alloc")
	emitMovRegImm32(&s.Code, RCX, 1)
	emitMovMemReg(&s.Code, RAX, RCX)
	emitMovRegMemRbp(&s.Code, RCX, loc.Offset)
	emitMovMemBaseDispReg(&s.Code, RAX, 8, RCX)
	emitMovMemRbpReg(&s.Code, loc.Offset, RAX)
	loc.Cell = true
}

func cellDropSpec(loc Local) DropSpec {
	value := loc.Spec
	if !loc.Owned {
		value = DropSpec{}
	}
	return DropSpec{Kind: DropCell, Elem: &value}
}

func (s *EmitState) emitLoadLocalValue(name string, offset int) {
	emitMovRegMemRbp(&s.Code, RAX, offset)
	if loc := s.localByName(name); loc != nil && loc.Cell {
		emitMovRegMemBaseDisp(&s.Code, RAX, RAX, 8)
	}
}

func (s *EmitState) emitStoreLocalValue(name string, offset int) {
	if loc := s.localByName(name); loc != nil && loc.Cell {
		emitMovRegMemRbp(&s.Code, R11, offset)
		emitMovMemBaseDispReg(&s.Code, R11, 8, RAX)
	} else {
		emitMovMemRbpReg(&s.Code, offset, RAX)
	}
}
