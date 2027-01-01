#!/usr/bin/env python3
"""Copia os textos de licença das dependências que vão nos binários.

    python tools/collect-licenses.py <pasta-de-saída>
    python tools/collect-licenses.py --proxy <pasta-dos-programas> <pasta-de-saída>
    python tools/collect-licenses.py --check <pacote.zip|pacote.tar.gz> ...

O primeiro junta as licenças do Studio, do host e do CLI. --proxy monta os
bethstudio-proxy-linux-<arch>.tar.gz, com o programa e as licenças dele. --check
abre os pacotes prontos e recusa o que não pode ser publicado (publish-site.ps1).

Gera <saida>/{go,npm,rust,assets}/<nome>-<versão>/LICENSE* e um index.txt. Roda
no release (RELEASING.md) e no pacote do Mac; o resultado vai na pasta licenses/.
Olha as dependências do sistema em que roda (Windows, macOS ou Linux).
Precisa de: go, cargo (nightly) e, para o npm, o frontend instalado (pnpm install).

O Beth Studio é MIT e só leva dependências permissivas, para quem redistribui ter
de cumprir só os avisos. Por isso o script falha (código 1) se:
- uma dependência não tiver arquivo de licença (MIT e BSD exigem o aviso); ou
- entrar uma licença que não esteja em PERMISSIVE, ou um crate de BLOCKED; ou
- um texto de licença copyleft, ou um fonte em C que se diz GPL/LGPL, aparecer
  numa dependência que não esteja em APPROVED. O Cargo.toml não basta: o do
  libgit2-sys diz "MIT OR Apache-2.0", e a biblioteca C dentro dele é GPL e LGPL.
Módulo MPL-2.0 é aceito sem alteração e ganha um SOURCE.txt que diz onde obter
a fonte (MPL-2.0, seção 3.2).
"""
import json
import os
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import zipfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
LIC = re.compile(r"^(licen[sc]e|copying|copyright|notice|unlicense|patents|sqlite-license|third_party$)", re.I)
# pastas que não entram no binário
SKIP_DIRS = {".git", ".github", "node_modules", "test", "tests", "testdata", "doc", "docs", "fuzz",
             "examples", "benches", "external", "contrib", "cmaps", "standard_fonts"}
SKIP_EXT = (".rs", ".go", ".c", ".h", ".cc", ".pl", ".pm", ".py", ".pod", ".html")
# Licenças que só pedem o aviso. Numa expressão com OR basta uma; com AND, todas.
PERMISSIVE = {"MIT", "Apache-2.0", "Apache-2.0 WITH LLVM-exception", "BSD-2-Clause", "BSD-3-Clause", "0BSD",
              "ISC", "Zlib", "Unlicense", "CC0-1.0", "BSL-1.0", "Unicode-3.0", "Unicode-DFS-2016", "WTFPL"}
# Bibliotecas C com LGPL que seriam ligadas estaticamente: libssh (patch 0223), e libgit2 com a xdiff (0224).
BLOCKED = {"libssh-rs", "libssh-rs-sys", "git2", "libgit2-sys"}
COPYLEFT = re.compile(
    rb"GNU\s+(LESSER\s+|LIBRARY\s+|AFFERO\s+)?GENERAL\s+PUBLIC\s+LICENSE|Mozilla\s+Public\s+License|Eclipse\s+Public\s+License"
    rb"|COMMON\s+DEVELOPMENT\s+AND\s+DISTRIBUTION\s+LICENSE|Server\s+Side\s+Public\s+License",
    re.I,
)
C_SOURCE = (".c", ".h", ".cc", ".cpp", ".hpp", ".s", ".asm")
# Aprovadas uma a uma, com o motivo. Nome novo aqui só depois de ler a licença e atualizar THIRD-PARTY-NOTICES.md.
APPROVED = {
    "github.com/go-sql-driver/mysql": "MPL-2.0, sem alteração, com SOURCE.txt",
    "github.com/hashicorp/yamux": "MPL-2.0, sem alteração, com SOURCE.txt",
    "zstd-sys": "zstd é BSD-3-Clause ou GPL-2.0: usamos pela BSD",
}
# Textos que só existem nos programas que levam uma biblioteca de BLOCKED.
BLOCKED_MARKS = (b"SSH-2.0-libssh_", b"libssh-rs", b"libgit2")
forbidden = []
missing = []
index = []
TAB = chr(9)
NL = chr(10)


def safe(name):
    return re.sub(r"[^A-Za-z0-9._@-]+", "_", name)


def permissive(expr):
    """Uma expressão SPDX (ou a forma antiga "MIT/Apache-2.0") só pede o aviso?"""
    expr = expr.replace("/", " OR ").strip()
    depth, parts, op = 0, [""], None
    for tok in re.findall(r"\(|\)|[^\s()]+", expr):
        depth += {"(": 1, ")": -1}.get(tok, 0)
        if depth == 0 and tok in ("OR", "AND") and op in (None, tok):
            op = tok
            parts.append("")
            continue
        if depth == 0 and tok in ("OR", "AND"):  # sem parênteses, AND prende mais que OR
            return any(permissive(p) for p in re.split(r"\sOR\s", expr))
        parts[-1] += f" {tok}"
    if op:
        return (any if op == "OR" else all)(permissive(p) for p in parts)
    one = parts[0].strip()
    if one.startswith("(") and one.endswith(")"):
        return permissive(one[1:-1])
    return one in PERMISSIVE


def copy_licenses(kind, name, version, src_dir):
    """Copia também as licenças das pastas de dentro: um crate -sys traz ali a da biblioteca C."""
    dest = os.path.join(OUT, kind, safe(f"{name}-{version}"))
    found = False
    for root, dirs, files in os.walk(src_dir):
        dirs[:] = sorted(d for d in dirs if d.lower() not in SKIP_DIRS)
        for f in sorted(files):
            if not LIC.match(f) or f.lower().endswith(SKIP_EXT):
                continue
            to = os.path.join(dest, os.path.relpath(root, src_dir))
            os.makedirs(to, exist_ok=True)
            shutil.copyfile(os.path.join(root, f), os.path.join(to, f))
            found = found or root == src_dir
    check_copyleft(kind, name, version, src_dir)
    index.append(f"{kind}\t{name}\t{version}\t{'ok' if found else 'SEM LICENÇA'}")
    if not found:
        missing.append(f"{kind}: {name} {version}")


def check_copyleft(kind, name, version, src_dir):
    if name in APPROVED:
        return
    for root, dirs, files in os.walk(src_dir):
        dirs[:] = [d for d in dirs if d.lower() not in SKIP_DIRS]
        for f in files:
            if not (f.lower().endswith(C_SOURCE) or LIC.match(f) and not f.lower().endswith(SKIP_EXT)):
                continue
            with open(os.path.join(root, f), "rb") as fh:
                m = COPYLEFT.search(fh.read())
            if m:
                rel = os.path.relpath(os.path.join(root, f), src_dir)
                forbidden.append(f"{kind}: {name} {version}: {b' '.join(m.group(0).split()).decode()} em {rel}")
                return


def run(cmd, cwd, env=None):
    e = dict(os.environ)
    e.update(env or {})
    return subprocess.run(cmd, cwd=cwd, env=e, check=True, capture_output=True, text=True, encoding="utf-8", errors="replace").stdout


def go(package=".", env=None):
    d = os.path.join(ROOT, "bethstudio-web")
    out = run(["go", "list", "-deps", "-f", "{{with .Module}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}", package], d, env)
    seen = set()
    for line in out.splitlines():
        parts = (line.strip().split("|") + ["", "", ""])[:3]
        mod, ver, dr = parts
        if not dr or mod == "bethstudio-web" or mod in seen:
            continue
        seen.add(mod)
        copy_licenses("go", mod, ver, dr)
        write_go_source(mod, ver, os.path.join(OUT, "go", safe(f"{mod}-{ver}")))
    # a biblioteca padrão do Go (BSD-3-Clause) entra em todo programa
    version = run(["go", "env", "GOVERSION"], d).strip()
    dest = os.path.join(OUT, "go", safe(f"go-stdlib-{version}"))
    os.makedirs(dest)
    shutil.copyfile(os.path.join(run(["go", "env", "GOROOT"], d).strip(), "LICENSE"), os.path.join(dest, "LICENSE"))
    index.append(TAB.join(["go", "go-stdlib", version, "ok"]))


def write_go_source(mod, ver, dest):
    """Módulo MPL-2.0: diz a quem recebe o programa onde está a fonte (seção 3.2)."""
    text = ""
    for f in sorted(os.listdir(dest)) if os.path.isdir(dest) else []:
        if os.path.isfile(os.path.join(dest, f)):
            text += open(os.path.join(dest, f), encoding="utf-8", errors="replace").read()
    if "Mozilla Public License" in text:
        # módulo no proxy do Go: letra maiúscula vira "!" + minúscula
        path = re.sub(r"[A-Z]", lambda m: "!" + m.group(0).lower(), mod)
        with open(os.path.join(dest, "SOURCE.txt"), "w", encoding="utf-8") as f:
            f.write(
                f"{mod} {ver} is used unmodified, under the Mozilla Public License 2.0." + NL
                + "Its source code form is available, free of charge, at:" + NL
                + f"  https://proxy.golang.org/{path}/@v/{ver}.zip" + NL
                + f"  https://{mod}" + NL
            )


def npm():
    fe = os.path.join(ROOT, "bethstudio-web", "frontend")
    pkg = json.load(open(os.path.join(fe, "package.json"), encoding="utf-8"))
    store = os.path.join(fe, "node_modules", ".pnpm")
    todo = list(pkg.get("dependencies", {}))
    seen = set()

    def locate(name):
        # pnpm: .pnpm/<name>@<ver>/node_modules/<name>  (@scope/x vira @scope+x)
        key = name.replace("/", "+") + "@"
        for e in sorted(os.listdir(store)):
            if e.startswith(key):
                p = os.path.join(store, e, "node_modules", *name.split("/"))
                if os.path.isdir(p):
                    return p
        p = os.path.join(fe, "node_modules", *name.split("/"))
        return p if os.path.isdir(p) else None

    while todo:
        name = todo.pop()
        if name in seen:
            continue
        seen.add(name)
        p = locate(name)
        if not p:
            missing.append(f"npm: {name} (não instalado: rode pnpm install)")
            continue
        meta = json.load(open(os.path.join(p, "package.json"), encoding="utf-8"))
        copy_licenses("npm", name, meta.get("version", "?"), p)
        if not permissive(str(meta.get("license") or "?")):
            forbidden.append(f"npm: {name} {meta.get('version')} ({meta.get('license')})")
        todo.extend(meta.get("dependencies", {}))


def rust():
    d = os.path.join(ROOT, "upstream-wezterm")
    host = re.search(r"^host: (\S+)", run(["rustc", "+nightly", "-vV"], d), re.M).group(1)
    meta = json.loads(run(["cargo", "+nightly", "metadata", "--format-version", "1", "--filter-platform", host], d))
    pk = {p["id"]: p for p in meta["packages"]}
    nodes = {n["id"]: n for n in meta["resolve"]["nodes"]}
    wanted = {"wezterm", "wezterm-mux-server", "bethstudio-setup"}
    st = [p["id"] for p in meta["packages"] if p["name"] in wanted]
    seen = set()
    while st:
        i = st.pop()
        if i in seen:
            continue
        seen.add(i)
        for dep in nodes[i]["deps"]:
            if any(k["kind"] in (None, "build") for k in dep["dep_kinds"]):
                st.append(dep["pkg"])
    ws = set(meta["workspace_members"])
    for i in sorted(seen):
        p = pk[i]
        if i in ws:  # código do próprio WezTerm/nosso: coberto pelo LICENSE.md
            continue
        if p["name"] in BLOCKED or not permissive(p.get("license") or "?"):
            forbidden.append(f"rust: {p['name']} {p['version']} ({p.get('license')})")
        crate_dir = os.path.dirname(p["manifest_path"])
        copy_licenses("rust", p["name"], p["version"], crate_dir)
        # crates que não trazem arquivo de licença: registra o que o Cargo.toml declara
        key = TAB.join(["rust", p["name"], p["version"], "SEM LICENÇA"])
        if key in index and p.get("license"):
            index.remove(key)
            missing.remove(f"rust: {p['name']} {p['version']}")
            dest = os.path.join(OUT, "rust", safe(f"{p['name']}-{p['version']}"))
            os.makedirs(dest, exist_ok=True)
            authors = ", ".join(p.get("authors") or []) or "(sem autores no Cargo.toml)"
            lines = [
                f"{p['name']} {p['version']}",
                f"License (SPDX, declared in Cargo.toml): {p['license']}",
                f"Authors: {authors}",
                f"Repository: {p.get('repository') or p.get('homepage') or '-'}",
                "The crate ships no license file; the license text is the standard text of the SPDX id above.",
            ]
            open(os.path.join(dest, "LICENSE-DECLARED.txt"), "w", encoding="utf-8").write(NL.join(lines) + NL)
            index.append(TAB.join(["rust", p["name"], p["version"], f"declarada ({p['license']})"]))
    # a biblioteca padrão do Rust (MIT OR Apache-2.0) entra em todo programa
    sysroot = run(["rustc", "+nightly", "--print", "sysroot"], d).strip()
    version = run(["rustc", "+nightly", "-V"], d).split()[1]
    dest = os.path.join(OUT, "rust", safe(f"rust-std-{version}"))
    os.makedirs(dest)
    for f in ("MIT.txt", "Apache-2.0.txt"):
        shutil.copyfile(os.path.join(sysroot, "share", "doc", "rust", "licenses", f), os.path.join(dest, f"LICENSE-{f}"))
    index.append(TAB.join(["rust", "rust-std", version, "ok"]))


def assets():
    """Arquivos de terceiros que vão no pacote sem vir de um gerenciador de dependências."""
    src = os.path.join(ROOT, "tools", "third-party-licenses")
    for name in sorted(os.listdir(src)):
        shutil.copytree(os.path.join(src, name), os.path.join(OUT, "assets", name))
        index.append(TAB.join(["assets", name, "-", "ok"]))


def write_index():
    open(os.path.join(OUT, "index.txt"), "w", encoding="utf-8").write("\n".join(sorted(index)) + "\n")
    # um arquivo só, para o instalador (que extrai arquivos soltos) e para o proxy
    with open(os.path.join(OUT, "THIRD-PARTY-LICENSES.txt"), "w", encoding="utf-8") as agg:
        agg.write("Licenses of third-party software in Beth Studio. Summary: THIRD-PARTY-NOTICES.md" + NL + NL)
        for root, _dirs, files in sorted(os.walk(OUT)):
            for f in sorted(files):
                if f in ("index.txt", "THIRD-PARTY-LICENSES.txt"):
                    continue
                rel = os.path.relpath(os.path.join(root, f), OUT).replace(chr(92), "/")
                agg.write("=" * 78 + NL + rel + NL + "=" * 78 + NL)
                agg.write(open(os.path.join(root, f), encoding="utf-8", errors="replace").read().rstrip() + NL + NL)


def finish():
    if missing:
        print("SEM ARQUIVO DE LICENÇA:\n  " + "\n  ".join(missing), file=sys.stderr)
    if forbidden:
        print("LICENÇA NÃO APROVADA:\n  " + "\n  ".join(forbidden), file=sys.stderr)
    if missing or forbidden:
        sys.exit(1)


def new_out(path):
    global OUT
    OUT = os.path.abspath(path)
    if os.path.isdir(OUT):
        shutil.rmtree(OUT)
    os.makedirs(OUT)


def proxy(bins, out):
    """bethstudio-proxy-linux-<arch>.tar.gz: o programa, a nossa licença e as de terceiros."""
    with tempfile.TemporaryDirectory() as tmp:
        new_out(os.path.join(tmp, "licenses"))
        go("./cmd/bethstudio-proxy", {"GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "0"})
        write_index()
        finish()
        texts = {
            "LICENSE.md": os.path.join(ROOT, "LICENSE.md"),
            "THIRD-PARTY-LICENSES.txt": os.path.join(OUT, "THIRD-PARTY-LICENSES.txt"),
        }
        for arch in ("amd64", "arm64"):
            name = f"bethstudio-proxy-linux-{arch}"
            dest = os.path.join(out, name + ".tar.gz")
            with tarfile.open(dest, "w:gz") as tar:
                for inside, path, mode in [("bethstudio-proxy", os.path.join(bins, name), 0o755)] + [
                    (n, p, 0o644) for n, p in texts.items()
                ]:
                    info = tar.gettarinfo(path, f"{name}/{inside}")
                    info.mode, info.uid, info.gid, info.uname, info.gname = mode, 0, 0, "root", "root"
                    with open(path, "rb") as fh:
                        tar.addfile(info, fh)
            print(dest)


def read_package(path):
    if path.endswith(".zip"):
        with zipfile.ZipFile(path) as z:
            for n in z.namelist():
                if not n.endswith(("/", chr(92))):
                    yield n.replace(chr(92), "/"), z.read(n)
    else:
        with tarfile.open(path, "r:gz") as t:
            for m in t:
                if m.isfile():
                    yield m.name, t.extractfile(m).read()


def check(packages):
    """Confere o pacote pronto: pega também um programa antigo reaproveitado (release.ps1 -SkipHost)."""
    for pkg in packages:
        label = os.path.basename(pkg)
        names = set()
        for name, data in read_package(pkg):
            inside = name.split("/", 1)[-1]  # sem a pasta do pacote
            names.add(inside)
            base = inside.rsplit("/", 1)[-1]
            if data[:2] == b"MZ" or data[:4] == b"\x7fELF":
                for mark in BLOCKED_MARKS:
                    if mark in data:
                        forbidden.append(f"{label}: {inside} leva uma biblioteca proibida ({mark.decode()})")
            elif inside.startswith("licenses/") and base not in ("index.txt", "THIRD-PARTY-LICENSES.txt"):
                parts = inside.split("/")
                crate = parts[2] if len(parts) > 3 else ""
                if any(re.match(re.escape(b) + r"-v?\d", crate) for b in BLOCKED):
                    forbidden.append(f"{label}: {crate}")
                elif COPYLEFT.search(data) and not any(crate.startswith(safe(a) + "-") for a in APPROVED):
                    forbidden.append(f"{label}: licença copyleft não aprovada em {inside}")
        need = ["LICENSE.md", "THIRD-PARTY-LICENSES.txt"]
        if label.endswith(".zip"):
            need = ["LICENSE.md", "NOTICE.md", "THIRD-PARTY-NOTICES.md", "licenses/WezTerm-LICENSE.md", "licenses/index.txt",
                    "licenses/THIRD-PARTY-LICENSES.txt"]
        missing.extend(f"{label}: falta {n}" for n in need if n not in names)
        print(f"{label}: {len(names)} arquivos conferidos")


if __name__ == "__main__":
    args = sys.argv[1:]
    if args[:1] == ["--check"] and len(args) > 1:
        check(args[1:])
    elif args[:1] == ["--proxy"] and len(args) == 3:
        proxy(args[1], args[2])
    elif len(args) == 1 and not args[0].startswith("-"):
        new_out(args[0])
        go()
        npm()
        rust()
        assets()
        write_index()
        print(f"{len(index)} dependências; licenças em {OUT}")
    else:
        sys.exit(__doc__)
    finish()
