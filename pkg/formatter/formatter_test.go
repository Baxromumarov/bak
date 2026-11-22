package formatter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatBasic(t *testing.T) {
	input := "package main\nfunc main()->(void){var x int=1\nif x<2{println(\"hi\")}\nreturn void}"
	want := "package main\n\nfunc main() -> (void) {\n    var x: int = 1\n\n    if x < 2 {\n        println(\"hi\")\n    }\n\n    return void\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatComments(t *testing.T) {
	input := "package main\n// header\nfunc main()->(void){\n // inside\n var x int=1\n}"
	want := "package main\n\n// header\nfunc main() -> (void) {\n    // inside\n    var x: int = 1\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatTypeAliasConstBlock(t *testing.T) {
	input := "package main\ntype Status=string\nalias Name=string\nconst(\nMAX int=1\nMIN int=2\n)\nfunc main()->(void){return void}"
	want := "package main\n\ntype Status = string\nalias Name = string\n\nconst (\n    MAX: int = 1\n    MIN: int = 2\n)\n\nfunc main() -> (void) {\n    return void\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatVarShorthandWithoutType(t *testing.T) {
	input := "package main\nfunc main()->(void){var x=1}"
	want := "package main\n\nfunc main() -> (void) {\n    var x = 1\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatTryExpression(t *testing.T) {
	input := "package main\nfunc load()->(Result<int, string>){return Ok(1)}\nfunc work()->(Result<int, string>){var x:int=try load()\nreturn Ok(x)}"
	want := "package main\n\nfunc load() -> (Result<int, string>) {\n    return Ok(1)\n}\n\nfunc work() -> (Result<int, string>) {\n    var x: int = try load()\n\n    return Ok(x)\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
	if _, errs := Format(got); len(errs) > 0 {
		t.Fatalf("formatted try expression should parse again: %v\n%s", errs, got)
	}
}

func TestFormatMatchExpressionRoundTrips(t *testing.T) {
	input := "// bak:language 0.2\npackage main\nfunc take(value: Result<string, string>)->(string){return match value{Ok(text)->text Err(reason)->reason}}"
	want := "// bak:language 0.2\npackage main\n\nfunc take(value: Result<string, string>) -> (string) {\n    return match value {\n        Ok(text) -> text\n        Err(reason) -> reason\n    }\n}\n"

	first, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if first != want {
		t.Fatalf("match formatting mismatch\nwant:\n%s\ngot:\n%s", want, first)
	}
	second, errs := Format(first)
	if len(errs) > 0 {
		t.Fatalf("formatted match should parse again: %v\n%s", errs, first)
	}
	if second != first {
		t.Fatalf("match formatting is not idempotent\nfirst:\n%s\nsecond:\n%s", first, second)
	}
}

func TestFormatPostfixUnwrapExpression(t *testing.T) {
	input := "package main\nfunc work()->(Result<int, string>){var x:int=load()?\nreturn Ok(x)}"
	want := "package main\n\nfunc work() -> (Result<int, string>) {\n    var x: int = load()?\n\n    return Ok(x)\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatStructFieldAlignment(t *testing.T) {
	input := "package main\nstruct Point{x: int\nlonger_name: string\n}"
	padX := strings.Repeat(" ", 11)
	want := "package main\n\nstruct Point {\n    x:" + padX + "int\n    longer_name: string\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatImplWithoutReceiver(t *testing.T) {
	input := "package main\nstruct Box{}\nimpl Box{func new()->(Box){return Box{}}}"
	want := "package main\n\nstruct Box {\n}\n\nimpl Box {\n    func new() -> (Box) {\n        return Box{}\n    }\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatIndexFieldAssignmentRemainsParseable(t *testing.T) {
	input := "package main\nstruct Bucket{filled: bool}\nstruct Box{items: Vec<Bucket, _>}\nfunc main()->(void){mut var b: Box = Box{items: Vec.new()}\nb.items[0].filled = false\nreturn void}"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if strings.Contains(got, "(b.items[0]).filled") {
		t.Fatalf("field assignment target should not be parenthesized: %q", got)
	}
	if _, errs := Format(got); len(errs) > 0 {
		t.Fatalf("formatted source should parse again: %v\n%s", errs, got)
	}
}

func TestFormatHalfOpenBracketRange(t *testing.T) {
	input := "package main\nfunc main()->(void){for n in [0,10){println(n)}}"
	want := "package main\n\nfunc main() -> (void) {\n    for n in [0, 10) {\n        println(n)\n    }\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
	if _, errs := Format(got); len(errs) > 0 {
		t.Fatalf("formatted range should parse again: %v\n%s", errs, got)
	}
}

func TestFormatLongFunctionSignature(t *testing.T) {
	input := "package main\nfunc very_long_function_name(first_parameter_name: verylongtypename, second_parameter_name: verylongtypename) -> (void){return void}"
	want := "package main\n\nfunc very_long_function_name(\n    first_parameter_name: verylongtypename,\n    second_parameter_name: verylongtypename,\n) -> (void) {\n    return void\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatStructLiteralAlignment(t *testing.T) {
	input := "package main\nfunc main()->(void){var p = Point{a:1, longer_name:2, mid:3}}"
	padA := strings.Repeat(" ", 11)
	padMid := strings.Repeat(" ", 9)
	want := "package main\n\nfunc main() -> (void) {\n    var p = Point{\n        a:" + padA + "1,\n        longer_name: 2,\n        mid:" + padMid + "3,\n    }\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatImplMethodSpacing(t *testing.T) {
	input := "package main\nimpl Foo as f{func a()->(void){return void}func b()->(void){return void}}"
	want := "package main\n\nimpl Foo as f {\n    func a() -> (void) {\n        return void\n    }\n\n    func b() -> (void) {\n        return void\n    }\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatGenericMethodPreservesTypeParams(t *testing.T) {
	input := "package main\nimpl Test as t{pub mut func eq<U>(got: U, want: U)->(void){return void}}"
	want := "package main\n\nimpl Test as t {\n    pub mut func eq<U>(got: U, want: U) -> (void) {\n        return void\n    }\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatImplMethodComments(t *testing.T) {
	input := "package main\nimpl Foo as f{\n// first\nfunc a()->(void){return void}\n// second\nfunc b()->(void){return void}\n}"
	want := "package main\n\nimpl Foo as f {\n    // first\n    func a() -> (void) {\n        return void\n    }\n    // second\n    func b() -> (void) {\n        return void\n    }\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatIdempotent(t *testing.T) {
	input := "package main\n\nfunc main() -> (void) {\n    return void\n}\n"

	first, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	second, errs := Format(first)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors on second format: %v", errs)
	}
	if first != second {
		t.Fatalf("formatting is not idempotent\nfirst:\n%q\nsecond:\n%q", first, second)
	}
}

func TestFormatRealSourcesIdempotent(t *testing.T) {
	paths := []string{
		filepath.Join("..", "..", "examples", "control_flow.bak"),
		filepath.Join("..", "..", "src", "std", "encoding", "json", "json.bak"),
		filepath.Join("..", "..", "tests", "test_control_flow.bak"),
	}

	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read source: %v", err)
			}
			first, errs := Format(string(data))
			if len(errs) > 0 {
				t.Fatalf("unexpected parse errors: %v", errs)
			}
			second, errs := Format(first)
			if len(errs) > 0 {
				t.Fatalf("unexpected parse errors on second format: %v", errs)
			}
			if first != second {
				t.Fatalf("formatting is not idempotent for %s", path)
			}
		})
	}
}

func TestFormatPreservesStringEscapes(t *testing.T) {
	input := "package main\nfunc main()->(void){println(\"POST /tasks body: {{\\\"title\\\":\\\"ship bak\\\"}}\")\nprintln(\"C:\\\\tmp\\\\x\")}"
	want := "package main\n\nfunc main() -> (void) {\n    println(\"POST /tasks body: {{\\\"title\\\":\\\"ship bak\\\"}}\")\n    println(\"C:\\\\tmp\\\\x\")\n}\n"

	got, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if got != want {
		t.Fatalf("formatted output mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatRejectsMalformedCharacterLiteral(t *testing.T) {
	if _, errs := Format("A'"); len(errs) == 0 {
		t.Fatal("expected malformed character literal to be rejected")
	}
}

func TestFormatSeparatesExpressionFromBareBlock(t *testing.T) {
	first, errs := Format("(A){}")
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if !strings.Contains(first, "A;") {
		t.Fatalf("expected explicit statement separator, got %q", first)
	}
	second, errs := Format(first)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors after formatting: %v", errs)
	}
	if first != second {
		t.Fatalf("formatting is not idempotent: first=%q second=%q", first, second)
	}
}

func TestFormatCharacterEscapeIdempotence(t *testing.T) {
	input := "'\\x10'"
	first, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	second, errs := Format(first)
	if len(errs) > 0 {
		t.Fatalf("formatter produced unparseable character literal: %v", errs)
	}
	if first != second {
		t.Fatalf("formatting is not idempotent: first=%q second=%q", first, second)
	}
}

func TestFormatUnicodeStringIdempotence(t *testing.T) {
	input := "\"\u07b9\""
	first, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	second, errs := Format(first)
	if len(errs) > 0 {
		t.Fatalf("formatter produced unparseable string: %v", errs)
	}
	if first != second {
		t.Fatalf("formatting is not idempotent: first=%q second=%q", first, second)
	}
}

func TestFormatGroupsIdentifierSwitchCases(t *testing.T) {
	input := "{switch(0){case(A){}}}"
	first, errs := Format(input)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if !strings.Contains(first, "case (A)") {
		t.Fatalf("expected grouped switch case, got %q", first)
	}
	second, errs := Format(first)
	if len(errs) > 0 {
		t.Fatalf("formatter produced unparseable switch: %v", errs)
	}
	if first != second {
		t.Fatalf("formatting is not idempotent: first=%q second=%q", first, second)
	}
}

func TestFormatPreservesEmptyFString(t *testing.T) {
	first, errs := Format(`f""""`)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if !strings.Contains(first, `f""`) {
		t.Fatalf("expected f-string in output, got %q", first)
	}
	second, errs := Format(first)
	if len(errs) > 0 {
		t.Fatalf("formatter produced invalid f-string: %v", errs)
	}
	if first != second {
		t.Fatalf("formatting is not idempotent: first=%q second=%q", first, second)
	}
}

func TestScanCommentsIgnoresRawStringContents(t *testing.T) {
	if comments := ScanComments("`/* not a comment */` // real"); len(comments) != 1 || comments[0].Text != "// real" {
		t.Fatalf("unexpected comments: %#v", comments)
	}
}

func TestFormatSeparatesChainedNumericMembers(t *testing.T) {
	first, errs := Format("A0.0 .0")
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if !strings.Contains(first, ".0 .0") {
		t.Fatalf("expected numeric member boundary, got %q", first)
	}
	second, errs := Format(first)
	if len(errs) > 0 {
		t.Fatalf("formatter produced invalid numeric member access: %v", errs)
	}
	if first != second {
		t.Fatalf("formatting is not idempotent: first=%q second=%q", first, second)
	}
}

func TestFormatPreservesSingleElementTupleReturn(t *testing.T) {
	first, errs := Format("func A()->(A,){0}")
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	second, errs := Format(first)
	if len(errs) > 0 {
		t.Fatalf("formatter produced invalid tuple return: %v", errs)
	}
	if first != second {
		t.Fatalf("formatting is not idempotent: first=%q second=%q", first, second)
	}
}
