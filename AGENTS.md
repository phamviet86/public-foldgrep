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
| `foldmatch/decompose.go` | decomposition and mark order without the 30-mark limit of x/text |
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
- Each level finds everything the stricter levels find. `FuzzLevels` and `TestAgainstReference` check this.
- `Matcher.first` and `Matcher.anchor` only skip places that cannot match. When you change a key rule, check that both stay correct: a mistake there loses matches silently.
- `reference_test.go` is a second, slow matcher written from the Unicode definitions and data files. Change it only when the intended behaviour changes, and never by copying from the matcher. After a change to matching, run `go test ./foldmatch -run Reference -args -reference-checks 1000000`.
- Read Git metadata and ignore files only when they are regular files, and open named pipes only in turn (`job.late`). Opening one can wait for ever.
- Do not use the normalizer of `golang.org/x/text` (`norm.NFD.String` and the like) on searched text: it inserts U+034F into long runs of marks. Its tables are fine.
- When you update `golang.org/x/text`, its Unicode version can change with the Go version. Replace the data files in `foldmatch/testdata` to match, or the conformance test skips itself and the reference test fails.
- A file that cannot be searched is reported on standard error and gives exit status 2. The one silent case is a binary file met while walking a folder.
- Change `README.md` and `usage()` in `cmd/foldgrep/flags.go` together with the flags.
