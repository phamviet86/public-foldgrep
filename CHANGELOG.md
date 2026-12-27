# Changelog

## 0.1.0 (unreleased)

First version.

- Literal search in files, folders and standard input at four levels: `--exact`, `--equivalent` (default), `--compat`, `--no-accent`.
- Full case folding, whole words, `--ignore-invisible`, `--ignore-joiners`.
- Language rules for Arabic, Hebrew and Vietnamese with `--lang`.
- `.gitignore` support, globs, context lines, counts, file lists, ranking and JSON output.
- Go package `foldmatch`.

Fixed after a review of the first commits:

- Runs of more than 30 marks are compared correctly. The normalizer in `golang.org/x/text` inserts U+034F into them, so only its tables are used now.
- Each level finds everything the stricter levels find with `-i` and the Greek iota subscript. To make this hold, `--exact -i` no longer equates `ᾳ` + U+0301 with `αι` + U+0301, which are not equal under Unicode's canonical caseless matching.
- Characters that a flag or a language rule ignores are ignored before the text is split into characters. Marks behind them are ordered and compared with the letter they belong to, and `-w` looks past them.
- `--no-accent` no longer removes Hangul vowels, final consonants and half-width voicing marks after a Latin, Greek or Cyrillic letter.
- A pattern of invalid UTF-8 no longer matches a part of a valid character.
- Cherokee letters fold as `CaseFolding.txt` says; `golang.org/x/text` has the direction reversed.
- `.gitignore` patterns match bytes, malformed patterns match nothing, `***` works like `**`, and symbolic links named `.gitignore` are not followed, all as in Git. Ignore files that cannot be used give a warning. A named pipe called `.gitignore` no longer blocks the search. `info/exclude` is found in linked work trees.
- A malformed `-g` glob is an error.
- Many matches on one long line take linear time.
- A failure to write the output is reported and gives exit status 2.
- `-c` prints a zero exactly when one file or standard input is searched, whatever `-H` and `--no-filename` say.
- `core.ignorecase` of the repository applies to its ignore rules.
- In ignore files, `a**/b.txt` also matches `ab.txt`, as in Git.
- `--lang vi` finds the other spelling when the pattern contains ignored characters or, with `--compat`, compatibility characters.
- Invalid bytes on both sides of an ignored character no longer match the valid character that they would form together.
- `-g` compares names with more than 30 marks in a row correctly.
- Named pipes inside `.git` do not block the search. A named pipe or standard input is opened only when its turn comes, so `-q` can stop before it.
- JSON `text` keeps the carriage return of a CRLF line, so that every match lies inside it.
