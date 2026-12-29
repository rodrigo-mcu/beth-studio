#!/usr/bin/env python3
"""Firebase App Distribution helper for Beth Studio's Android APK.

Uses only the Python standard library and openssl: authenticates with a
service account JSON key (RS256 JWT, same flow as Google's OAuth docs) and
calls the public App Distribution REST API v1. Token, private key and key
file contents are never printed.

  firebase_distribute.py distribute --apk app.apk [--groups g1,g2]
      [--testers a@x,b@y] [--notes "text"] [--keep N]
  firebase_distribute.py releases
  firebase_distribute.py groups
  firebase_distribute.py prune --keep N [--dry-run]

Connection settings come from flags or environment variables:
  --key / FIREBASE_JSON_KEY          service account JSON key file
  --project-number / FIREBASE_PROJECT_NUMBER   numeric project id
  --app-id / FIREBASE_APP_ID         Android App ID (1:<number>:android:<hash>)

distribute --keep N deletes older releases of this app after distributing,
keeping the N newest (default 0: keeps everything).
"""
import argparse
import base64
import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

API = "https://firebaseappdistribution.googleapis.com"


def _b64url(raw: bytes) -> bytes:
    return base64.urlsafe_b64encode(raw).rstrip(b"=")


def _token(key_file: str) -> str:
    with open(key_file, encoding="utf-8") as fh:
        key = json.load(fh)
    now = int(time.time())
    header = _b64url(json.dumps({"alg": "RS256", "typ": "JWT"}).encode())
    claims = _b64url(
        json.dumps(
            {
                "iss": key["client_email"],
                "scope": "https://www.googleapis.com/auth/cloud-platform",
                "aud": key["token_uri"],
                "iat": now,
                "exp": now + 3000,
            }
        ).encode()
    )
    signing_input = header + b"." + claims
    fd, pem = tempfile.mkstemp()
    os.chmod(pem, 0o600)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as fh:
            fh.write(key["private_key"])
        proc = subprocess.run(
            ["openssl", "dgst", "-sha256", "-sign", pem],
            input=signing_input,
            capture_output=True,
        )
    finally:
        os.remove(pem)
    if proc.returncode != 0:
        sys.exit("erro: openssl nao assinou o JWT")
    assertion = (signing_input + b"." + _b64url(proc.stdout)).decode()
    form = urllib.parse.urlencode(
        {"grant_type": "urn:ietf:params:oauth:grant-type:jwt-bearer", "assertion": assertion}
    ).encode()
    try:
        with urllib.request.urlopen(urllib.request.Request(key["token_uri"], data=form), timeout=30) as resp:
            return json.load(resp)["access_token"]
    except urllib.error.HTTPError as exc:
        sys.exit("erro: autenticacao recusada (HTTP %s): %s" % (exc.code, exc.read().decode()[:200]))


def _req(token: str, method: str, url: str, body=None, raw=None, headers=None, timeout=120):
    hdrs = {"Authorization": "Bearer " + token}
    if body is not None:
        hdrs["Content-Type"] = "application/json"
    hdrs.update(headers or {})
    payload = raw if raw is not None else (json.dumps(body).encode() if body is not None else None)
    request = urllib.request.Request(url, method=method, data=payload, headers=hdrs)
    try:
        with urllib.request.urlopen(request, timeout=timeout) as resp:
            text = resp.read().decode()
            return resp.status, (json.loads(text) if text else {})
    except urllib.error.HTTPError as exc:
        text = exc.read().decode()
        try:
            data = json.loads(text)
        except ValueError:
            data = {"raw": text[:300]}
        return exc.code, data


def _message(data) -> str:
    return str((data.get("error") or {}).get("message", data))[:300]


def _app_path(args) -> str:
    return "projects/%s/apps/%s" % (args.project_number, args.app_id)


def _list_releases(token: str, args, page_size: int, max_pages=None):
    releases, page_token, pages = [], "", 0
    while True:
        url = "%s/v1/%s/releases?pageSize=%d" % (API, _app_path(args), page_size)
        if page_token:
            url += "&pageToken=" + urllib.parse.quote(page_token)
        status, data = _req(token, "GET", url)
        if status != 200:
            sys.exit("erro ao listar releases (HTTP %s): %s" % (status, _message(data)))
        releases.extend(data.get("releases", []))
        page_token = data.get("nextPageToken", "")
        pages += 1
        if not page_token or (max_pages is not None and pages >= max_pages):
            return releases


def _prune(token: str, args, keep: int, dry_run: bool):
    if keep < 1:
        sys.exit("erro: --keep deve ser pelo menos 1 para apagar releases.")
    releases = _list_releases(token, args, 100)
    prefix = _app_path(args) + "/releases/"
    if any(not r.get("name", "").startswith(prefix) for r in releases):
        sys.exit("erro: a lista trouxe release de outro app; nada foi apagado.")
    releases.sort(key=lambda r: r.get("createTime", ""), reverse=True)
    old = releases[keep:]
    if not old:
        print("nada a apagar (%d release(s), mantendo %d)." % (len(releases), keep))
        return
    for r in old:
        print("%s %s (%s)" % ("apagaria:" if dry_run else "apagando:", r.get("displayVersion", "?"), r.get("buildVersion", "?")))
    if dry_run:
        return
    for start in range(0, len(old), 25):
        chunk = old[start : start + 25]
        status, data = _req(
            token,
            "POST",
            "%s/v1/%s/releases:batchDelete" % (API, _app_path(args)),
            {"names": [r["name"] for r in chunk]},
        )
        if status != 200:
            print("aviso: falha ao apagar releases antigos (HTTP %s): %s" % (status, _message(data)))
            return
    print("%d release(s) antigo(s) apagado(s); mantidos %d." % (len(old), keep))


def cmd_distribute(token: str, args):
    if not os.path.isfile(args.apk):
        sys.exit("erro: APK nao encontrado: %s" % args.apk)
    app = _app_path(args)
    print("enviando %s (%.1f MB) ..." % (os.path.basename(args.apk), os.path.getsize(args.apk) / 1048576.0))
    with open(args.apk, "rb") as fh:
        apk_bytes = fh.read()
    status, data = _req(
        token,
        "POST",
        "%s/upload/v1/%s/releases:upload" % (API, app),
        raw=apk_bytes,
        timeout=1800,
        headers={
            "X-Goog-Upload-Protocol": "raw",
            "X-Goog-Upload-File-Name": os.path.basename(args.apk),
            "Content-Type": "application/octet-stream",
        },
    )
    if status != 200:
        sys.exit("erro no upload (HTTP %s): %s" % (status, _message(data)))
    operation = data.get("name")
    release = None
    for _ in range(60):
        status, data = _req(token, "GET", "%s/v1/%s" % (API, operation))
        if status != 200:
            sys.exit("erro ao consultar o processamento (HTTP %s): %s" % (status, _message(data)))
        if data.get("done"):
            if data.get("error"):
                sys.exit("erro no processamento: %s" % _message(data))
            release = (data.get("response") or {}).get("release") or {}
            break
        time.sleep(5)
    if not release.get("name"):
        sys.exit("erro: o Firebase nao devolveu o release (tempo esgotado?).")
    print("release %s (%s) processado." % (release.get("displayVersion", "?"), release.get("buildVersion", "?")))
    if args.notes:
        status, data = _req(
            token,
            "PATCH",
            "%s/v1/%s?updateMask=releaseNotes.text" % (API, release["name"]),
            {"releaseNotes": {"text": args.notes[:3000]}},
        )
        if status != 200:
            print("aviso: notas nao gravadas (HTTP %s): %s" % (status, _message(data)))
    targets = {}
    if args.testers:
        targets["testerEmails"] = [x.strip() for x in args.testers.split(",") if x.strip()]
    if args.groups:
        targets["groupAliases"] = [x.strip() for x in args.groups.split(",") if x.strip()]
    if not targets:
        print("sem testers/grupos: release criado, NAO distribuido (use --groups ou --testers).")
        return
    status, data = _req(token, "POST", "%s/v1/%s:distribute" % (API, release["name"]), targets)
    if status != 200:
        sys.exit("erro ao distribuir (HTTP %s): %s" % (status, _message(data)))
    print("DISTRIBUIDO para %s." % ", ".join(targets.get("groupAliases", []) + targets.get("testerEmails", [])))
    if release.get("firebaseConsoleUri"):
        print("console: %s" % release["firebaseConsoleUri"])
    if args.keep > 0:
        _prune(token, args, args.keep, False)


def cmd_releases(token: str, args):
    releases = _list_releases(token, args, 10, max_pages=1)
    if not releases:
        print("(nenhum release ainda)")
    for r in releases:
        print(
            "%s  %s (%s)  %s"
            % (
                r.get("createTime", "")[:16],
                r.get("displayVersion", "?"),
                r.get("buildVersion", "?"),
                r.get("name", "").split("/")[-1],
            )
        )


def cmd_groups(token: str, args):
    status, data = _req(
        token, "GET", "%s/v1/projects/%s/groups?pageSize=50" % (API, args.project_number)
    )
    if status != 200:
        sys.exit("erro ao listar grupos (HTTP %s): %s" % (status, _message(data)))
    groups = data.get("groups", [])
    if not groups:
        print("(nenhum grupo)")
    for g in groups:
        print(
            "grupo: %s  (%s)  testers=%s  releases=%s"
            % (g.get("name", "").split("/")[-1], g.get("displayName", ""), g.get("testerCount", 0), g.get("releaseCount", 0))
        )


def main():
    parser = argparse.ArgumentParser(description="Firebase App Distribution")
    parser.add_argument("--key", default=os.environ.get("FIREBASE_JSON_KEY"))
    parser.add_argument("--project-number", default=os.environ.get("FIREBASE_PROJECT_NUMBER"))
    parser.add_argument("--app-id", default=os.environ.get("FIREBASE_APP_ID"))
    sub = parser.add_subparsers(dest="cmd", required=True)
    dist = sub.add_parser("distribute")
    dist.add_argument("--apk", required=True)
    dist.add_argument("--groups", default="")
    dist.add_argument("--testers", default="")
    dist.add_argument("--notes", default="")
    dist.add_argument("--keep", type=int, default=0)
    sub.add_parser("releases")
    sub.add_parser("groups")
    prune = sub.add_parser("prune")
    prune.add_argument("--keep", type=int, required=True)
    prune.add_argument("--dry-run", action="store_true")
    args = parser.parse_args()
    if not args.key or not os.path.isfile(args.key):
        sys.exit("erro: informe a service account (--key ou FIREBASE_JSON_KEY).")
    if not args.project_number or not args.app_id:
        sys.exit("erro: informe --project-number e --app-id (ou FIREBASE_PROJECT_NUMBER / FIREBASE_APP_ID).")
    token = _token(args.key)
    if args.cmd == "distribute":
        cmd_distribute(token, args)
    elif args.cmd == "releases":
        cmd_releases(token, args)
    elif args.cmd == "groups":
        cmd_groups(token, args)
    else:
        _prune(token, args, args.keep, args.dry_run)


if __name__ == "__main__":
    main()
