#!/usr/bin/env python3
"""Imports client records from a backup of the ASTX platform into Multica (FORK).

Reads the Postgres dump as text; nothing in it is executed. Brand files are not
in a database dump, so logos and fonts have to be uploaded on the client page.

  import-astx.py DUMP --list
  import-astx.py DUMP --client ASTX --client "Other"            # shows what it would send
  MULTICA_TOKEN=... import-astx.py DUMP --client ASTX --apply \
      --url https://multica.example.com --workspace <workspace-slug>
"""
import argparse
import gzip
import json
import os
import re
import sys
import urllib.error
import urllib.request

SERVICES = {"social_media", "seo", "branding", "website"}


def read_dump(path):
    """Returns {table: [row]} for every COPY block of a plain-text dump."""
    opener = gzip.open if path.endswith(".gz") else open
    tables, columns, rows = {}, None, None
    with opener(path, "rt", encoding="utf-8") as dump:
        for line in dump:
            line = line.rstrip("\n")
            if rows is not None:
                if line == "\\.":
                    rows = None
                else:
                    rows.append(dict(zip(columns, map(unescape, line.split("\t")))))
                continue
            found = re.match(r"COPY public\.(\w+) \((.*)\) FROM stdin;", line)
            if found:
                columns = [c.strip('" ') for c in found[2].split(",")]
                rows = tables.setdefault(found[1], [])
    return tables


def unescape(value):
    """Decodes one field of the COPY text format."""
    if value == "\\N":
        return None
    return re.sub(r"\\(.)", lambda m: {"n": "\n", "t": "\t", "r": "\r"}.get(m[1], m[1]), value)


def build(tables, workspace):
    """Turns one platform workspace into the requests that recreate it."""
    wid = workspace["id"]

    def of(table):
        return [r for r in tables.get(table, []) if r.get("workspace_id") == wid]

    def one(table):
        return (of(table) or [{}])[0]

    def parsed(row, key, default):
        return json.loads(row[key]) if row.get(key) else default

    profile = one("brand_profiles")
    identity = parsed(profile, "identity", {})
    fonts = parsed(profile, "fonts", {})
    design = parsed(profile, "design_source", {})
    font_text = "; ".join(
        f"{label}: {fonts[key]['family']} {fonts[key].get('weight', '')}".strip()
        for key, label in (("heading", "Título"), ("body", "Texto"))
        if fonts.get(key)
    )
    raw_services = profile.get("services") or ""
    services = [s for s in re.findall(r"\w+", raw_services) if s in SERVICES]
    record = {
        "name": workspace["name"],
        "project_id": one("multica_projects").get("multica_project_id") or "",
        "document": one("billing_profiles").get("tax_document") or "",
        "services": services,
        "catalog_style": one("brand_catalogs").get("style_text") or "",
        "brand": {
            "segment": identity.get("segment", ""),
            "site": identity.get("site", ""),
            "tagline": identity.get("tagline", ""),
            "palette": [{k: c.get(k, "") for k in ("hex", "role", "name")} for c in parsed(profile, "palette", [])],
            "fonts": font_text,
            "voice": "",
            "rules": parsed(profile, "rules", []),
            "figma_url": design.get("figma") or "",
            "figma_page": design.get("page") or "",
        },
    }
    folders = [{k: f[k] for k in ("kind", "drive_folder_id", "label")} for f in of("workspace_media_folders")]
    catalog = [{k: i[k] for k in ("code", "name", "format", "figma_node_id")} for i in of("brand_catalog_items")]
    files = [a["name"] for a in of("brand_assets") if a.get("is_current") == "t" and not a.get("deleted_at")]
    return record, folders, catalog, files


class Multica:
    def __init__(self, url, token, workspace):
        self.url, self.token, self.workspace = url.rstrip("/"), token, workspace

    def call(self, method, path, body=None):
        request = urllib.request.Request(
            self.url + "/api/ext" + path,
            data=None if body is None else json.dumps(body).encode(),
            method=method,
            headers={
                "Authorization": "Bearer " + self.token,
                "X-Workspace-Slug": self.workspace,
                "Content-Type": "application/json",
                "User-Agent": "import-astx",
            },
        )
        try:
            with urllib.request.urlopen(request, timeout=30) as response:
                raw = response.read()
                return response.status, json.loads(raw) if raw else None
        except urllib.error.HTTPError as error:
            return error.code, error.read().decode(errors="replace")[:200]


def send(multica, record, folders, catalog):
    status, saved = multica.call("POST", "/clients", record)
    if status == 400 and record["project_id"] and "projeto" in str(saved):
        print("  projeto da plataforma não existe neste workspace; criando sem projeto")
        status, saved = multica.call("POST", "/clients", {**record, "project_id": ""})
    if status != 201:
        sys.exit(f"  falha ao criar o cliente: {status} {saved}")
    base = "/clients/" + saved["id"]
    for method, path, items in (("POST", "/folders", folders), ("PUT", "/catalog", catalog)):
        for item in items:
            status, detail = multica.call(method, base + path, item)
            if status >= 300:
                print(f"  ignorado {item.get('code') or item.get('label')}: {status} {detail}")


def main():
    args = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    args.add_argument("dump")
    args.add_argument("--list", action="store_true", help="lists the platform workspaces")
    args.add_argument("--client", action="append", default=[], help="exact name; repeatable")
    args.add_argument("--apply", action="store_true", help="sends; without it nothing leaves this machine")
    args.add_argument("--url", help="Multica server address")
    args.add_argument("--workspace", help="Multica workspace slug")
    options = args.parse_args()

    tables = read_dump(options.dump)
    workspaces = tables.get("workspaces", [])
    if options.list:
        for w in workspaces:
            print(w["name"])
        return
    chosen = [w for w in workspaces if w["name"] in options.client]
    missing = set(options.client) - {w["name"] for w in chosen}
    if missing or not chosen:
        sys.exit(f"cliente não encontrado no backup: {', '.join(sorted(missing)) or 'use --client'}")

    multica = None
    existing = set()
    if options.apply:
        token = os.environ.get("MULTICA_TOKEN")
        if not (token and options.url and options.workspace):
            sys.exit("--apply exige --url, --workspace e a variável MULTICA_TOKEN")
        multica = Multica(options.url, token, options.workspace)
        status, listed = multica.call("GET", "/clients")
        if status != 200:
            sys.exit(f"não consegui listar os clientes: {status} {listed}")
        existing = {c["name"] for c in listed}

    for workspace in chosen:
        record, folders, catalog, files = build(tables, workspace)
        print(f"{record['name']}: {len(folders)} pasta(s), {len(catalog)} modelo(s), serviços {record['services']}")
        if files:
            print(f"  enviar pela tela ({len(files)} arquivo(s) fora do backup): {', '.join(files[:8])}{'…' if len(files) > 8 else ''}")
        if record["name"] in existing:
            print("  já existe no Multica; nada foi alterado")
        elif multica:
            send(multica, record, folders, catalog)


if __name__ == "__main__":
    main()
