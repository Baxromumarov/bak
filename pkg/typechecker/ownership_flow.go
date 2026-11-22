package typechecker

import "strings"

// ownershipBranch captures ownership facts produced in an isolated control-flow
// arm. A move is a "may move" fact: if any path reaching the join moved a
// value, using that value after the join is unsafe.
type ownershipBranch struct {
	label    string
	moved    map[string]*MoveInfo
	poisoned map[string]bool
	parts    map[string]map[string]*MoveInfo
}

func (b ownershipBranch) withLabel(label string) ownershipBranch {
	b.label = label
	return b
}

func captureOwnershipBranch(env *TypeEnv, parent *TypeEnv) ownershipBranch {
	branch := ownershipBranch{
		moved:    make(map[string]*MoveInfo),
		poisoned: make(map[string]bool),
		parts:    make(map[string]map[string]*MoveInfo),
	}
	for name, moved := range env.moved {
		if !moved {
			continue
		}
		if _, visible := parent.LookupSymbol(name); visible {
			branch.moved[name] = env.moveInfo[name]
		}
	}
	for name, poisoned := range env.poisoned {
		if poisoned {
			branch.poisoned[name] = true
		}
	}
	for root, paths := range env.movedParts {
		if _, visible := parent.LookupSymbol(root); !visible {
			continue
		}
		branch.parts[root] = make(map[string]*MoveInfo, len(paths))
		for path, info := range paths {
			branch.parts[root][path] = info
		}
	}
	return branch
}

func mergeOwnershipBranches(env *TypeEnv, branches ...ownershipBranch) {
	type hits struct {
		info   *MoveInfo
		labels []string
		count  int
	}
	annotate := func(info *MoveInfo, labels []string, count int) *MoveInfo {
		if info == nil || count >= len(branches) || len(branches) < 2 || len(labels) == 0 {
			return info
		}
		copy := *info
		copy.Branch = strings.Join(labels, ", ")
		return &copy
	}
	moved := map[string]*hits{}
	for _, branch := range branches {
		for name, info := range branch.moved {
			hit := moved[name]
			if hit == nil {
				hit = &hits{}
				moved[name] = hit
			}
			hit.count++
			hit.info = info
			if branch.label != "" {
				hit.labels = append(hit.labels, branch.label)
			}
		}
		for name := range branch.poisoned {
			env.MarkPoisoned(name)
		}
	}
	for name, hit := range moved {
		env.MarkMovedWithInfo(name, annotate(hit.info, hit.labels, hit.count))
	}
	type partKey struct {
		root string
		path string
	}
	parts := map[partKey]*hits{}
	for _, branch := range branches {
		for root, paths := range branch.parts {
			for path, info := range paths {
				key := partKey{root, path}
				hit := parts[key]
				if hit == nil {
					hit = &hits{}
					parts[key] = hit
				}
				hit.count++
				hit.info = info
				if branch.label != "" {
					hit.labels = append(hit.labels, branch.label)
				}
			}
		}
	}
	for key, hit := range parts {
		env.MarkPartMoved(key.root, key.path, annotate(hit.info, hit.labels, hit.count))
	}
}
