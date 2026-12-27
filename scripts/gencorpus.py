#!/usr/bin/env python3
"""Write a folder of synthetic multilingual text for benchmarks.

Usage: gencorpus.py <folder> [megabytes]

The text is made of random words from a small list, so timings show how the
tool behaves on this mix of scripts and say nothing about any real collection.
Every fourth file is stored in NFD. The random seed is fixed.
"""
import os
import random
import sys
import unicodedata

WORDS = """the of and to in is that for with from search file name result value
return error string number index table report meeting budget project café résumé
naïve jalapeño Zürich straße Łódź smørrebrød façade coöperate Ελλάδα Αθήνα
και είναι Москва ёлка чайник который время 한글 검색 파일 결과 東京 検索 ファイル
データ が です हिन्दी खोज कि है العربية كتاب بحث שלום ספר ภาษาไทย ค้นหา ไฟล์
Hà Nội hoà bình thủy tinh tiếng Việt""".split()


def main():
    folder = sys.argv[1]
    total = int(sys.argv[2] if len(sys.argv) > 2 else 200) * 1_000_000
    rnd = random.Random(1)
    lines = [" ".join(rnd.choices(WORDS, weights=[4 if w.isascii() else 1 for w in WORDS], k=12)) + "\n"
             for _ in range(20000)]
    done = n = 0
    while done < total:
        text = "".join(rnd.choices(lines, k=2000))
        if n % 500 == 7:
            text += "needle in a haystack: crème brûlée\n"
        if n % 4 == 0:
            text = unicodedata.normalize("NFD", text)
        data = text.encode()
        path = os.path.join(folder, f"d{n % 40:02}", f"f{n:05}.txt")
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "wb") as f:
            f.write(data)
        done += len(data)
        n += 1
    print(f"{n} files, {done} bytes in {folder}")


if __name__ == "__main__":
    main()
