#!/usr/bin/env python3
"""Checks the site: internal links, anchors, forbidden words, download addresses.

    python tools/check-site.py [folder]            # default: site/
    python tools/check-site.py [folder] --publish  # also requires a published version
"""
import html.parser
import json
import pathlib
import re
import sys
import urllib.parse

DOWNLOADS = ("windows", "windows-zip", "mac", "sha256sums")
FORBIDDEN = re.compile(
    r"closed[ -]source|c[óo]digo fechado|/releases\b"
    r"|git\.mcu|192\.168\.|\b10\.\d+\.\d+\.\d+|C:\\mcu|/local/mcu",
    re.I,
)


class Page(html.parser.HTMLParser):
    def __init__(self):
        super().__init__()
        self.links, self.ids = [], set()

    def handle_starttag(self, tag, attrs):
        for key, value in attrs:
            if key == "id":
                self.ids.add(value)
            elif key in ("href", "src") and value:
                self.links.append(value)
            elif key == "srcset" and value:
                self.links += [part.split()[0] for part in value.split(",")]


def main():
    args = [a for a in sys.argv[1:] if a != "--publish"]
    publish = "--publish" in sys.argv
    root = pathlib.Path(args[0] if args else pathlib.Path(__file__).resolve().parent.parent / "site").resolve()
    bad, pages, external = [], {}, set()
    for f in root.rglob("*.html"):
        text = f.read_text(encoding="utf-8")
        for n, line in enumerate(text.splitlines(), 1):
            m = FORBIDDEN.search(line)
            if m:
                bad.append(f"{f.relative_to(root)}:{n}: forbidden text: {m.group(0)}")
        page = Page()
        page.feed(text)
        pages[f] = page
    checked = 0
    for f, page in pages.items():
        for link in page.links:
            url = urllib.parse.urlsplit(link)
            if url.scheme or url.netloc:
                if url.scheme in ("http", "https"):
                    external.add(link)
                continue
            checked += 1
            path = urllib.parse.unquote(url.path)
            base = root if path.startswith("/") else f.parent
            target = (base / path.lstrip("/")).resolve() if path else f
            if target.parent == root / "download":
                if target.name not in DOWNLOADS:
                    bad.append(f"{f.relative_to(root)}: unknown download: {link}")
                continue
            if target.is_dir():
                target = target / "index.html"
            if not target.is_file():
                bad.append(f"{f.relative_to(root)}: broken link: {link}")
            elif url.fragment and target in pages and url.fragment not in pages[target].ids:
                bad.append(f"{f.relative_to(root)}: missing anchor: {link}")
    manifest = json.loads((root / "versions.json").read_text(encoding="utf-8"))
    if manifest.get("schema") != 1:
        bad.append("versions.json: schema is not 1")
    if publish:
        redirects = (root / "_redirects").read_text(encoding="utf-8")
        for name in DOWNLOADS:
            if not re.search(rf"^/download/{name} https://baixar\.bethstudio\.dev/\S+ 302$", redirects, re.M):
                bad.append(f"_redirects: /download/{name} is missing")
        if not manifest["releases"]:
            bad.append("versions.json: no version published")
    print(f"{len(pages)} pages, {checked} internal links, {len(external)} external addresses")
    for link in sorted(external):
        print("  external:", link)
    if bad:
        sys.exit("\n".join(bad))
    print("OK")


if __name__ == "__main__":
    main()
