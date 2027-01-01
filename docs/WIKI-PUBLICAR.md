# How to publish the wiki on GitHub

The GitHub wiki is a separate Git repository called `<repository>.wiki.git`. The pages live in this repository's `wiki/`
folder so they are reviewed together with the code; to publish, copy them into the wiki repository.

The wiki is English only. The Portuguese pages are no longer kept; if the wiki repository still has them, delete them
when you publish.

1. On GitHub, open the project's **Wiki** tab and create the first page (any text). This creates the wiki repository.
2. Clone it: `git clone https://github.com/<user>/<repository>.wiki.git`.
3. Copy into it every page: `python tools/public-wiki.py <empty folder>` checks the links and that nothing internal
   (server names, paths of our machines) is left, and writes the pages, `_Sidebar.md` included.
4. `git add -A`, `git commit` and `git push`.

Notes:

- File names become the titles and the links (`Terminals-and-tabs.md` becomes "Terminals and tabs"). Links between pages
  use the file name without `.md`, as GitHub requires.
- The pending screenshots are listed in [`WIKI-CAPTURAS.md`](WIKI-CAPTURAS.md).
- Publishing is a public action: review the text before `git push`.
