# foldgrep

`foldgrep` searches files for text and finds it even when the file stores it in a different Unicode form than the one you typed. It is for people and programs that search notes, documents, data and code in any language with accents or combined characters.

The same visible text can be different bytes. `é` can be one code point (form NFC) or `e` followed by a combining accent (form NFD). [Unicode calls these canonically equivalent](https://www.unicode.org/reports/tr15/): they represent the same character. grep and ripgrep compare them as different text, and nothing tells you that a match was missed.

## Example

Two files hold the word `café`. The first is stored composed, the second decomposed:

```console
$ printf 'caf\xc3\xa9 opens at 8\n' > linux.txt
$ printf 'cafe\xcc\x81 closes at 6\n' > mac.txt

$ grep -r café .
./linux.txt:café opens at 8

$ rg café .
./linux.txt:café opens at 8

$ foldgrep café .
./linux.txt:café opens at 8
./mac.txt:café closes at 6
```

The reverse also happens. The decomposed `café` contains the bytes of `cafe`, so grep finds it when you search for the word without an accent. `foldgrep` does not cut a character in half:

```console
$ grep -r cafe .
./mac.txt:café closes at 6

$ foldgrep cafe .          # no output, exit status 1

$ foldgrep --no-accent cafe .
./linux.txt:café opens at 8
./mac.txt:café closes at 6
```

This output is from GNU grep 3.11 and ripgrep 14.1.0 in the `C.UTF-8` locale.

## Install

With Go 1.24 or later:

```sh
go install github.com/phamviet86/public-foldgrep/cmd/foldgrep@latest
```

This builds one binary with no other files. The tests run on Linux. The code compiles for macOS and Windows but has not been tested there.

## Use

```sh
foldgrep résumé docs/                  # search a folder
foldgrep -n -i straße notes.txt        # also finds STRASSE; print line numbers
foldgrep --compat Wifi .               # also finds the full-width Ｗｉｆｉ
foldgrep --no-accent --rank Lodz .     # also finds Łódź; strictest matches first
foldgrep -w -C2 -g '*.md' 한글 .        # whole words, context, only Markdown
foldgrep --json café . | jq .          # for programs
```

Without a path, `foldgrep` reads standard input when that is a pipe or a file, and searches the current directory otherwise. In scripts, always give a path: some programs leave an open pipe on standard input, and `foldgrep`, like ripgrep, then waits for it.

The pattern is literal text. **There are no regular expressions.** `foldgrep` never changes files.

### Levels

With the same other flags, each level finds everything the levels above it find. (`--exact` does not accept `--lang` and the `--ignore-` flags.)

| Flag | Treats as equal | Examples |
| --- | --- | --- |
| `--exact` | the same code points | |
| `--equivalent` (default) | canonically equivalent text, in every script | `é` in NFC and NFD, marks in another order, `한` and its jamo, the Ångström sign and `Å` |
| `--compat` | also compatibility equivalent text (NFKC/NFKD) | `Ｗ` and `W`, `ﬁ` and `fi`, `²` and `2`, `ｶﾞ` and `ガ` |
| `--no-accent` | also Latin, Greek and Cyrillic letters with and without marks, and the letters below | `é` and `e`, `ή` and `η`, `ё` and `е` |

`--no-accent` also applies these rules, because Unicode does not decompose the letters: `đ`=`d`, `ø`=`o`, `ł`=`l`, `ß`=`ss`, `æ`=`ae`, `œ`=`oe`, `þ`=`th`, `ð`=`d`, `ħ`=`h`, `ŧ`=`t`, `ı`=`i`. It keeps the marks of other scripts, because there they are vowels or change the consonant: `が` does not match `か`. The Greek iota subscript is a mark, so `ᾳ` matches `α`; with `-i` it is the letter iota, as Unicode case folding defines, and `ᾳ` matches `αι`.

### Other comparison flags

| Flag | Effect |
| --- | --- |
| `-i`, `--ignore-case` | Full Unicode case folding: `straße` = `STRASSE`, `ς` = `σ`. Turkish rules are not applied: `I` matches `i` and not `ı`, unless you use `--no-accent`. |
| `-w`, `--word` | No letter, number or underscore touches the match. An accent stored as a separate mark counts as part of its letter. |
| `--lang CODE` | Extra spelling rules for one language; see below. Off by default. Give several as `ar,he`. |
| `--ignore-invisible` | Ignores the soft hyphen, zero-width space, word joiner, U+FEFF inside text, and variation selectors 15 and 16. Treats no-break spaces (U+00A0, U+202F) as a space. |
| `--ignore-joiners` | Ignores ZWNJ and ZWJ. `--ignore-invisible` leaves them alone because they carry meaning in Persian, in Indic scripts and in emoji. |

Languages have spellings that Unicode does not treat as equal:

| Code | Rules |
| --- | --- |
| `ar` | Ignores tatweel and vowel marks. Treats alef with hamza, madda or wasla as plain alef. |
| `he` | Ignores niqqud and cantillation marks. |
| `vi` | Accepts the tone mark on either vowel of a syllable that ends in `oa`, `oe` or `uy`: `hòa` = `hoà`, `thủy` = `thuỷ`. Both placements are in use; Vietnamese textbooks follow [the second one](https://thuvienphapluat.vn/van-ban/Giao-duc/Quyet-dinh-1989-QD-BGDDT-2018-quy-dinh-chinh-ta-Chuong-trinh-sach-giao-khoa-giao-duc-pho-thong-445355.aspx) (article 8). `quý` and `hoàn` have one correct spelling, so they get no variant. |

The `vi` rule respells the pattern, not the text. `hòa` therefore also matches the first three letters of `hoàn`, just as `hoà` does. Add `-w` to find only the whole word.

[CONTRIBUTING.md](CONTRIBUTING.md) explains how to add a language.

### Output flags

| Flag | Effect |
| --- | --- |
| `-n` | line numbers |
| `-A NUM`, `-B NUM`, `-C NUM` | lines of context after, before, around |
| `-l` | names of files with a match |
| `-c` | number of matching lines; files with none are left out unless you search exactly one file or standard input |
| `-q` | no output; stops at the first match and then exits with 0, even if an error was reported before it, as GNU grep does. Named pipes and standard input are opened only when everything named before them had no match. |
| `-H`, `--no-filename` | always or never print file names |
| `--json` | one JSON object per line |
| `--rank` | prints exact matches first, then each looser level; without it, files come in name order |
| `--color WHEN` | `auto`, `always` or `never` |

### Which files are searched

Hidden files, binary files (a NUL byte anywhere) and files excluded by Git are skipped. `--hidden`, `-a` and `--no-ignore` turn that off; `.git` itself is always skipped. A file you name on the command line is searched even if it is hidden or ignored.

`-g GLOB` keeps only matching files and `-g '!GLOB'` leaves files out. Globs follow the rules of `.gitignore`, start at the folder you search, and match file names in either Unicode form.

As in ripgrep, a file that Git tracks is also skipped when it matches an ignore rule; Git itself would still list it.

Ignore rules come from every `.gitignore` in the folder you search and, inside a Git work tree, from the ones above it and from `.git/info/exclude`. Patterns match bytes, as in Git: `?.txt` does not cover `é.txt`, which has two bytes before the dot. `core.ignorecase` in `.git/config`, which `git init` sets on file systems that ignore case, is followed, and on macOS `core.precomposeunicode` too. These settings are not read from your global Git configuration. `**` next to other characters, as in `a**/b`, means the same as `*`; that is the rule in the Git manual and in Git 2.56, but Git 2.43 also let `a**/b.txt` match `ab.txt`. The tests compare the result with `git ls-files`. An ignore file that is unreadable, or a `.gitignore` that is a symbolic link or not a regular file, gives a warning on standard error; its rules are not used and the exit status does not change. The global ignore file (`core.excludesFile`), `.ignore` and `.rgignore` are not read.

Files are read as UTF-8, with or without a byte order mark. Bytes that are not valid UTF-8 are kept and compared as bytes. A file that starts with a UTF-16 byte order mark is not searched; `foldgrep` says so on standard error and exits with status 2. With `-a` it is searched as bytes, which rarely finds anything.

### Exit status

`0` when a line matched, `1` when none did, `2` when an error occurred, including an error while writing the output. With status 2, matches from the other files have still been printed.

### JSON

```console
$ foldgrep --json café .
{"type":"match","path":"./linux.txt","line":1,"offset":0,"text":"café opens at 8","matches":[{"start":0,"end":5,"column":1,"column_char":1,"text":"café","level":"exact"}]}
{"type":"match","path":"./mac.txt","line":1,"offset":0,"text":"café closes at 6","matches":[{"start":0,"end":6,"column":1,"column_char":1,"text":"café","level":"equivalent"}]}
```

| Field | Meaning |
| --- | --- |
| `type` | `match`, `context` (with `-A`, `-B`, `-C`), `file` (with `-l`) or `count` (with `-c`) |
| `path` | the file, or `(standard input)` |
| `line` | line number, from 1 |
| `offset` | byte offset of the line in the file, from 0 |
| `text` | the line as stored, without the line feed at its end. The carriage return of a CRLF file stays, because a pattern can match it. |
| `matches[].start`, `end` | byte offsets of the match in the file; `end` is after the last byte |
| `matches[].column` | position in the line in bytes, from 1 |
| `matches[].column_char` | position in the line in code points, from 1 |
| `matches[].text` | the matched text as stored |
| `matches[].level` | the strictest level that finds this match: `exact`, `equivalent`, `compat` or `no-accent`. Rules from `--lang`, `-i` and the ignore flags apply at every level they work with. |
| `count` | matching lines, with `-c` |
| `level` | the strictest level in the file, with `-l --rank` |
| `path_base64`, `text_base64` | the original bytes, only when they are not valid UTF-8 |

Offsets always refer to the original file, including a byte order mark at its start.

An AI agent skill that explains when to use `foldgrep` is in [skills/foldgrep/SKILL.md](skills/foldgrep/SKILL.md).

## Limits

- No regular expressions, no inverted match, one pattern at a time.
- A match never ends inside a character. For scripts that write vowels as marks this means that `क` does not find `कि`, although grep does. Search for whole syllables, or use `grep`.
- A Hangul vowel or final consonant, and a half-width voicing mark, also continue the character before them, whatever it is.
- For the same reason `❤` does not find `❤️` (with a variation selector) unless you use `--ignore-invisible`.
- Joined emoji (family, profession) are not treated as one character; a search for one part finds it inside the sequence.
- Whole files are read into memory, one for each processor core at a time. `--rank` also keeps all results in memory.
- Text in older encodings is searched as bytes, so an accented word in a Latin-1 file is not found. Convert such files to UTF-8 first.
- Symbolic links inside a folder are not followed.
- `--lang vi` covers only tone placement in `oa`, `oe` and `uy`. It does not merge misspellings such as `qúy`, or other variants such as `i` and `y`.
- Normalization uses Unicode 15.0.0.

## Speed

Median of 9 runs with a warm file cache, on a virtual machine with 4 cores of an Intel Xeon at 2.30 GHz. The folder has 1,214 files and 200 MB of synthetic text in 11 scripts; a quarter of the files are in NFD.

| Pattern | Command | Time | Lines found |
| --- | --- | ---: | ---: |
| `brûlée` (rare) | `grep -rF` | 135 ms | 3 |
| | `rg -F` | 18 ms | 3 |
| | `foldgrep --exact` | 48 ms | 3 |
| | `foldgrep` | 56 ms | 3 |
| | `foldgrep --no-accent` | 144 ms | 3 |
| `café` (frequent) | `grep -rF` | 168 ms | 133,934 |
| | `rg -F` | 37 ms | 133,934 |
| | `foldgrep --exact` | 82 ms | 133,934 |
| | `foldgrep` | 116 ms | 179,218 |
| | `foldgrep --no-accent` | 223 ms | 179,218 |
| `검색` (frequent) | `grep -rF` | 147 ms | 137,901 |
| | `rg -F` | 31 ms | 137,901 |
| | `foldgrep --exact` | 61 ms | 137,901 |
| | `foldgrep` | 329 ms | 184,284 |
| | `foldgrep --no-accent` | 351 ms | 184,284 |

ripgrep was faster in every case. Other programs were running on the machine; a second series gave medians up to 40% higher or 31% lower. GNU grep uses one core and `foldgrep` uses all of them, so `foldgrep` does more work in total. The text is random words, so your files will give other numbers. To repeat this:

```sh
go build ./cmd/foldgrep
python3 scripts/gencorpus.py /tmp/corpus 200
python3 scripts/bench.py ./foldgrep /tmp/corpus 9
```

## Go package

[`foldmatch`](foldmatch/foldmatch.go) holds the search without the command line:

```go
m, err := foldmatch.Compile("café", foldmatch.Options{Level: foldmatch.Equivalent})
// ...
for _, x := range m.FindAll(data) {
	fmt.Printf("%d-%d %s\n", x.Start, x.End, x.Level)
}
```

## Prior art

We looked for a tool that already does this and did not find one. The nearest are:

- **ripgrep** and **GNU grep** compare code points. A [request for equivalence classes in ripgrep](https://github.com/BurntSushi/ripgrep/issues/626) was closed because it needs changes to the regex engine. GNU grep supports POSIX classes such as `[[=e=]]`, but what they match depends on the locale: in `C.UTF-8`, `caf[[=e=]]` found only the decomposed line of the example above.
- **ugrep** [normalizes the pattern to NFC](https://github.com/Genivia/ugrep/issues/298) but not the files. We ran version 5.0.0 on the two files above in its default mode: the composed pattern found only the composed file and the decomposed pattern found neither. With `-F`, each pattern found only the file in its own form.
- **[StringZilla-CLI](https://github.com/ashvardanian/StringZilla-CLI)** is the closest. `sz-find` has full case folding, and `sz-fuzzy-find --effort accents` ignores diacritics and reports the original bytes. Its documentation says that nothing in the toolset applies NFC or NFD, so composed and decomposed `é` stay distinct. We read its documentation and did not run it. It is worth a look if you want fuzzy or phonetic search.
- **uconv** (ICU) can normalize text before grep: `uconv -x any-nfc file | grep café`. That works for one stream, but offsets then refer to the converted text.
- **[vndau](https://github.com/HongTin2104/vndau)** and **[vn-toolkit](https://github.com/leeloc1809/vn-toolkit)** normalize Vietnamese text and make search keys. They are libraries for rewriting or comparing strings, not file search.

## License

[MIT](LICENSE). The data files in `foldmatch/testdata` are from Unicode, Inc. under the [Unicode License v3](foldmatch/testdata/UNICODE-LICENSE.txt).
