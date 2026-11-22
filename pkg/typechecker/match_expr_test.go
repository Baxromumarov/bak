package typechecker

import (
	"strings"
	"testing"

	"github.com/baxromumarov/bak/pkg/diagnostics"
)

func TestMatchRequiresLanguageDirective(t *testing.T) {
	_, _, errs := checkOwnedProgram(t, `package main
func summary(value: Result<string, string>) -> (string) {
    return match value {
        Ok(text) -> text
        Err(reason) -> reason
    }
}
func main() -> (void) { return void }
`)
	if len(fatalCodes(errs)) == 0 || !strings.Contains(fatalCodes(errs)[0].Message, "match expressions require // bak:language 0.2") {
		t.Fatalf("expected the version gate, got %#v", errs)
	}
}

func TestMatchNameStillTypechecks(t *testing.T) {
	_, _, errs := checkOwnedProgram(t, `package main
func main() -> (void) {
    var match: int = 1
    println(match)
}
`)
	if fatal := fatalCodes(errs); len(fatal) != 0 {
		t.Fatalf("match variable failed: %#v", fatal)
	}
}

func TestMatchMovesScrutineeAndReturnsOwnedPayload(t *testing.T) {
	_, _, errs := checkOwnedProgram(t, `// bak:language 0.2
package main
func take(value: Result<string, string>) -> (string) {
    return match value {
        Ok(text) -> text
        Err(reason) -> reason
    }
}
func main() -> (void) {
    var value: Result<string, string> = Ok("text")
    var out: string = take(Ok("text"))
    var again: string = match value {
        Ok(text) -> text
        Err(reason) -> reason
    }
    println(value)
    println(out)
    println(again)
}
`)
	fatal := fatalCodes(errs)
	requireUseAfterMove(t, fatal, "value")
	for _, err := range fatal {
		if err.Code != diagnostics.ErrUseAfterMove {
			t.Fatalf("unexpected error: %#v", fatal)
		}
	}
}

func TestMatchReportsMissingArm(t *testing.T) {
	_, _, errs := checkOwnedProgram(t, `// bak:language 0.2
package main
enum Color { Red Green Blue }
func paint(c: Color) -> (string) {
    return match c {
        Red -> "red"
        Green -> "green"
    }
}
func main() -> (void) { return void }
`)
	var found bool
	for _, err := range fatalCodes(errs) {
		if err.Code == diagnostics.ErrMatchNotExhaustive && strings.Contains(err.Message, "'Blue'") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected E0310 for Blue, got %#v", errs)
	}
}

func TestMatchRejectsIncompatibleArms(t *testing.T) {
	_, _, errs := checkOwnedProgram(t, `// bak:language 0.2
package main
func summary(value: Result<string, string>) -> (string) {
    return match value {
        Ok(text) -> text
        Err(reason) -> 1
    }
}
func main() -> (void) { return void }
`)
	found := false
	for _, err := range fatalCodes(errs) {
		if strings.Contains(err.Message, "type mismatch") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected an arm type mismatch, got %#v", errs)
	}
}

func TestMatchArmsStartWithIndependentOwnershipState(t *testing.T) {
	_, _, errs := checkOwnedProgram(t, `// bak:language 0.2
package main
func take(value: Result<int, int>, text: string) -> (string) {
    return match value {
        Ok(number) -> text
        Err(number) -> text
    }
}
func main() -> (void) {
    var out: string = take(Ok(1), "owned")
    println(out)
}
`)
	if fatal := fatalCodes(errs); len(fatal) != 0 {
		t.Fatalf("each match arm must begin before other arms consume ownership: %#v", fatal)
	}
}

func TestMatchRejectsDuplicateArm(t *testing.T) {
	_, _, errs := checkOwnedProgram(t, `// bak:language 0.2
package main
func take(value: Result<int, int>) -> (int) {
    return match value {
        Ok(number) -> number
        Ok(other) -> other
        Err(number) -> number
    }
}
func main() -> (void) { return void }
`)
	found := false
	for _, err := range fatalCodes(errs) {
		if strings.Contains(err.Message, "unreachable duplicate match arm: Ok") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected duplicate arm diagnostic, got %#v", errs)
	}
}

func TestMatchRejectsBorrowedScrutineeExplicitly(t *testing.T) {
	_, _, errs := checkOwnedProgram(t, `// bak:language 0.2
package main
func take(value: &Result<int, int>) -> (int) {
    return match value {
        Ok(number) -> number
        Err(number) -> number
    }
}
func main() -> (void) { return void }
`)
	found := false
	for _, err := range fatalCodes(errs) {
		if strings.Contains(err.Message, "matching a borrowed value is not supported") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected explicit borrowed-match error, got %#v", errs)
	}
}
