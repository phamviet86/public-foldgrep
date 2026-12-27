# Contributing

Bug reports are most useful with the exact bytes of the pattern and the text, for example from `printf '%s' "$text" | xxd`, because two strings that look the same can differ.

Before you send a change:

```sh
gofmt -l .        # prints nothing
go vet ./...
go test ./...
```

Add a test for every change in behaviour. A change to matching should also survive a minute of `go test ./foldmatch -run xxx -fuzz FuzzLevels -fuzztime 60s`.

## Add a language

Language rules are for spellings that readers of the language accept as the same word and that Unicode does not treat as equal. They are not for misspellings. The rules are one table, `languages`, in [foldmatch/lang.go](foldmatch/lang.go). An entry looks like this:

```go
{
	Code:      "ar",
	Summary:   "Arabic: ignore tatweel and vowel marks; ...",
	Drop:      append(runeRange(0x064B, 0x0652), 0x0640, 0x0670),
	Replace:   map[rune]rune{0x0671: 0x0627},
	DropAfter: map[rune][]rune{0x0627: {0x0653, 0x0654, 0x0655}},
},
```

| Field | Use it to |
| --- | --- |
| `Drop` | ignore a code point everywhere |
| `Replace` | compare one code point as another |
| `DropAfter` | ignore a mark only after a given base letter |
| `Variants` | return the other spellings of a word of the pattern, when the rule depends on the whole word |

Rules see text in NFD: `é` arrives as `e` and U+0301. Then:

1. Add cases to `TestScripts` in `foldmatch/foldmatch_test.go`: at least one pair that must match, one that must not, and one that shows the pair does not match without the rule.
2. Add the row to the language table in `README.md`, with a source for the rule in the pull request.
