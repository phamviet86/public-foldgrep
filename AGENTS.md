# Working on foldgrep

Go 1.24. The only dependency is `golang.org/x/text`; keep it that way.

```sh
go build ./cmd/foldgrep
go vet ./... && gofmt -l .
go test ./...  # a few seconds
go test ./foldmatch -run xxx -fuzz FuzzExact -fuzztime 30s
go test ./foldmatch -run xxx -fuzz FuzzLevels -fuzztime 60s
```

## Layout

| Path | Content |
| --- | --- |
| `foldmatch/foldmatch.go` | `Compile`, `Matcher`, scanning, levels |
| `foldmatch/key.go` | the comparison key of one character |
| `foldmatch/cluster.go` | where a character starts and ends; word characters |
| `foldmatch/casefold.go` | case folding, letter rules for `--no-accent` |
| `foldmatch/lang.go` | the `--lang` table |
| `walk/` | folder walk, `.gitignore`, globs |
| `cmd/foldgrep/` | flags, reading files, output |
| `scripts/` | benchmark data and timing |
| `skills/foldgrep/SKILL.md` | instructions for agents that use the tool |

## Rules that must hold

- Text is never rewritten. The matcher walks the original bytes, computes a key for each character, and compares keys. All offsets are therefore original offsets.
- A match starts and ends between characters, never inside a combining sequence.
- Each level finds everything the stricter levels find. `FuzzLevels` checks this.
- `Matcher.first` and `Matcher.anchor` only skip places that cannot match. When you change a key rule, check that both stay correct: a mistake there loses matches silently.
- When you update `golang.org/x/text`, its Unicode version can change with the Go version. Replace the conformance file in `foldmatch/testdata` to match, or the test skips itself.
- A file that cannot be searched is reported on standard error and gives exit status 2. The one silent case is a binary file met while walking a folder.
- Change `README.md` and `usage()` in `cmd/foldgrep/flags.go` together with the flags.
