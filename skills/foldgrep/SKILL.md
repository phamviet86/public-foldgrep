---
name: foldgrep
description: Searches files for literal text regardless of Unicode form, accents or width, with offsets in the original file. Use when searching for text that contains non-ASCII letters (accents, Hangul, kana, Arabic, Hebrew, Vietnamese and so on), when grep or rg finds nothing for text that should be there, or when a word may be written with or without accents.
---

# foldgrep

grep and rg compare code points. `é` stored as one code point and `é` stored as `e` plus a combining accent are different to them, so they miss matches without a warning. `foldgrep` treats them as equal.

## Choose the tool

- Use `foldgrep` when the text you look for has any non-ASCII letter, or when the files may contain accented forms of an ASCII word.
- Use `rg` or `grep` for regular expressions and for ASCII-only text. `foldgrep` searches literal text only.

## Run it

Always give a path. Without one, `foldgrep` waits for standard input if that is an open pipe.

```sh
foldgrep --json 'café' path/          # same characters, any Unicode form
foldgrep --json --compat 'Wifi' .     # also full width, ligatures, superscripts
foldgrep --json --no-accent 'Lodz' .  # also with other or missing accents
```

Start with the default level. Move to `--compat` and then `--no-accent` only when it finds too little; `--no-accent` also returns different words that share base letters. Add `--rank` to get the strictest matches first.

| Flag | Use |
| --- | --- |
| `-i` | ignore case |
| `-w` | whole words |
| `-C 2` | context lines |
| `-l`, `-c` | file names, counts |
| `-g '*.md'`, `-g '!vendor/'` | choose files |
| `--hidden`, `--no-ignore`, `-a` | include hidden, ignored, binary files |
| `--ignore-invisible` | text copied from web pages or PDF files, with soft hyphens or no-break spaces |
| `--lang ar`, `he`, `vi` | Arabic or Hebrew vowel marks, Vietnamese tone placement |
| `--` | before a pattern that starts with `-` |

## Read the JSON

One object per line:

```json
{"type":"match","path":"mac.txt","line":1,"offset":0,"text":"café closes at 6","matches":[{"start":0,"end":6,"column":1,"column_char":1,"text":"café","level":"equivalent"}]}
```

- `start` and `end` are byte offsets in the file; `end` is exclusive. `column` counts bytes in the line from 1, `column_char` counts code points.
- `matches[].text` is the text as stored. Copy it from here when you build an edit that needs the exact original string, because your own spelling can have different bytes.
- `level` tells how close the match is: `exact`, `equivalent` (same characters, other form), `compat` or `no-accent` (possibly another word; check it).
- The line in `text` keeps the carriage return of a CRLF file.
- `type` is `context` for context lines, `file` with `-l`, `count` with `-c`.

## Check the exit status

- `0`: found. `1`: not found.
- `2`: an error, or a file that could not be searched, such as UTF-16. Read standard error. Matches from other files are still printed.
