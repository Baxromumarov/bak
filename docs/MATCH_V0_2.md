# Match expressions (v0.2)

A match expression is available only in a file whose leading comment selects the next language version:

```
// bak:language 0.2
```

`match` stays an ordinary name unless it is followed by a scrutinee and a brace block. v0.1 programs that contain a match expression are rejected with `match expressions require // bak:language 0.2`.

```
return match value {
    Ok(text) -> "ok " + text
    Err(reason) -> "err " + reason
}
```

The scrutinee is evaluated once. Every variant of an enum or `Result` needs an arm. A missing arm is diagnostic `E0310` and names the variants, in both the CLI and the editor. Arm bodies must have a compatible type. The matched value is moved into the expression. The selected payload is bound in that arm, and an owned result may leave the arm. Functions still cannot return borrows.

The first v0.2 implementation accepts owned scrutinees only. Matching `&T` or `&mut T` is rejected with a diagnostic; borrowed payload binding and its lifetime rules need a separate design before they become language surface.

A statement `switch` remains the v0.1 way to branch. Match is the expression form: it produces a value and does not need a mutable temporary for each arm.
