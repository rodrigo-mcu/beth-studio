#!/usr/bin/env python3
"""Checks the pages of wiki/ and copies them, ready for the GitHub wiki.

    python tools/public-wiki.py <empty output folder>

Stops if a page links to another one that does not exist or carries an internal
mark (server names, addresses, paths of our machines).
"""
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
INTERNAL = re.compile(r"git\.mcu|192\.168\.|/local/mcu|/mnt/kingston|C:\\mcu|credenciais", re.I)


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    out = pathlib.Path(sys.argv[1])
    if out.exists() and any(out.iterdir()):
        sys.exit(f"{out} is not empty")
    pages = {}
    for src in sorted((ROOT / "wiki").glob("*.md")):
        text = src.read_text(encoding="utf-8")
        pages[src.name] = text
    names = {n[:-3] for n in pages}
    bad = []
    for name, text in pages.items():
        for n, line in enumerate(text.splitlines(), 1):
            if INTERNAL.search(line):
                bad.append(f"{name}:{n}: internal mark: {line.strip()[:120]}")
            for target in re.findall(r"\]\(([^)\s]+)\)", re.sub(r"`[^`]*`", "", line)):
                page = target.split("#")[0]
                if page and not re.match(r"[a-z]+:", page) and page not in names:
                    bad.append(f"{name}:{n}: link to a page that does not exist: {target}")
    if bad:
        sys.exit("\n".join(bad))
    out.mkdir(parents=True, exist_ok=True)
    for name, text in pages.items():
        (out / name).write_text(text, encoding="utf-8", newline="\n")
    print(f"{len(pages)} pages in {out}")


if __name__ == "__main__":
    main()
