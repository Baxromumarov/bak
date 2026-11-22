# Text operations

`len`, indexing, and `get` count Unicode code points. `bytes` is the raw UTF-8 sequence. An index returned by `indexOf` is a code-point offset, so it is a valid input to `get` and `substring`.

Invalid UTF-8 follows Go `utf8.DecodeRune`: the replacement character U+FFFD with a width of one byte. `endsWith` compares bytes. `hash` is FNV-1a over bytes.

A code-point index scans from the start of the string. `for ch in text.chars()` walks the text once and is the traversal to use in a hot loop.

`substring` clamps a negative start to 0 and an end past the length to the length. An end before the start is empty. `string.get` reports an out-of-range index with the error text `index out of bounds`. A missing `indexOf` reports `substring not found`. An empty needle is found at index 0.

| Text | len | bytes | code points | last | get out of range | substring(1) | substring(-3, 100) | substring(100, 0) | indexOf("tail") |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| empty | 0 | 0 | none | none | `index out of bounds` | empty | empty | empty | not found |
| `ascii` | 5 | 5 | U+0061 U+0073 U+0063 U+0069 U+0069 | U+0069 | `index out of bounds` | `scii` | `ascii` | empty | not found |
| `café` | 4 | 5 | U+0063 U+0061 U+0066 U+00E9 | U+00E9 | `index out of bounds` | `afé` | `café` | empty | not found |
| `e` + U+0301 | 2 | 3 | U+0065 U+0301 | U+0301 | `index out of bounds` | U+0301 | `e` + U+0301 | empty | not found |
| `é🙂tail` | 6 | 10 | U+00E9 U+1F642 U+0074 U+0061 U+0069 U+006C | U+006C | `index out of bounds` | `🙂tail` | `é🙂tail` | empty | 2, and `substring` from there is `tail` |

`é` is U+00E9, two bytes. 🙂 is U+1F642, four bytes. The decomposed row is the letter `e` followed by a combining acute accent, which is two code points and three bytes.
