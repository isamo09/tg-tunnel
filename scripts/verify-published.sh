#!/usr/bin/env bash
# Compare every staged file, including the checksum manifest, with GitHub's stored digest.
set -euo pipefail
metadata=$(mktemp)
trap 'rm -f "$metadata"' EXIT
gh api "repos/$GITHUB_REPOSITORY/releases/tags/$1" > "$metadata"
python3 - "$metadata" "$2" <<'PY'
import hashlib, json, pathlib, sys
assets = {a["name"]: a for a in json.load(open(sys.argv[1]))["assets"]}
for path in sorted(pathlib.Path(sys.argv[2]).iterdir()):
    if not path.is_file():
        continue
    asset = assets[path.name]
    with path.open("rb") as f:
        digest = "sha256:" + hashlib.file_digest(f, "sha256").hexdigest()
    if asset.get("digest") != digest or asset["size"] != path.stat().st_size:
        sys.exit(f"Published file differs: {path.name}")
    print(path.name, asset["size"], digest)
PY
