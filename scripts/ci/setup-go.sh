#!/usr/bin/env bash
set -euo pipefail

ver="${1:-}"
if [ -z "$ver" ]; then
  ver="$(awk '/^go[[:space:]]+[0-9]+/ { print $2; exit }' go.mod)"
fi
if [ -z "$ver" ]; then
  echo "Unable to determine Go version from go.mod" >&2
  exit 1
fi

version_ge() {
  [ "$(printf '%s\n%s\n' "$2" "$1" | sort -V | head -n1)" = "$2" ]
}

if command -v go >/dev/null 2>&1; then
  cur="$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null | sed 's/^go//' || true)"
  if [ -n "$cur" ] && version_ge "$cur" "$ver"; then
    echo "Using preinstalled Go ${cur} (requires >= ${ver})"
    if [ -n "${GITHUB_ENV:-}" ]; then
      echo "GOTOOLCHAIN=local" >> "$GITHUB_ENV"
      if [ -n "${RUNNER_TEMP:-}" ]; then
        echo "GOMODCACHE=${RUNNER_TEMP}/go-mod" >> "$GITHUB_ENV"
        echo "GOCACHE=${RUNNER_TEMP}/go-build" >> "$GITHUB_ENV"
      fi
    fi
    exit 0
  fi
fi

case "$(uname -s)" in
  Linux) os="linux" ;;
  Darwin) os="darwin" ;;
  *) echo "Unsupported OS for setup-go.sh: $(uname -s)" >&2; exit 1 ;;
esac

case "$(uname -m)" in
  x86_64|amd64) arch="amd64" ;;
  arm64|aarch64) arch="arm64" ;;
  *) echo "Unsupported arch for setup-go.sh: $(uname -m)" >&2; exit 1 ;;
esac

dest="${RUNNER_TEMP:-/tmp}/go-toolchain-${ver}"
if [[ "$ver" =~ ^[0-9]+\.[0-9]+$ ]] || [ ! -x "$dest/go/bin/go" ]; then
  # Resolve a minor version to its latest patch and look up the official archive digest.
  archive_info="$(curl -fsSL --retry 3 --proto '=https' --proto-redir '=https' 'https://go.dev/dl/?mode=json&include=all' | python3 -c '
import json, re, sys

version, os_name, arch = sys.argv[1:]
requested = "go" + version
minor = re.fullmatch(r"[0-9]+\.[0-9]+", version)
for release in json.load(sys.stdin):
    tag = release["version"]
    if tag != requested and not (minor and tag.startswith(requested + ".")):
        continue
    filename = f"{tag}.{os_name}-{arch}.tar.gz"
    for artifact in release["files"]:
        if artifact["filename"] != filename or artifact["kind"] != "archive":
            continue
        sha256 = artifact.get("sha256", "")
        if not re.fullmatch(r"[0-9a-f]{64}", sha256):
            sys.exit(f"Missing or invalid official SHA-256 for {filename}")
        print(tag[2:], filename, sha256)
        sys.exit(0)
    break
sys.exit(f"Official Go archive not found for {version} ({os_name}-{arch})")
' "$ver" "$os" "$arch")"
  read -r ver filename sha256 <<< "$archive_info"
  dest="${RUNNER_TEMP:-/tmp}/go-toolchain-${ver}"

  if [ ! -x "$dest/go/bin/go" ]; then
    workdir="$(mktemp -d "${RUNNER_TEMP:-/tmp}/go-download.XXXXXX")"
    trap 'rm -rf "$workdir"' EXIT
    url="https://dl.google.com/go/${filename}"
    echo "Downloading ${url}"
    curl -fsSL --retry 3 --retry-delay 1 --proto '=https' --proto-redir '=https' -o "$workdir/$filename" "$url"
    python3 - "$workdir/$filename" "$sha256" <<'PY'
import hashlib, sys

digest = hashlib.sha256()
with open(sys.argv[1], "rb") as archive:
    for chunk in iter(lambda: archive.read(1024 * 1024), b""):
        digest.update(chunk)
if digest.hexdigest() != sys.argv[2]:
    sys.exit("Go archive SHA-256 does not match the official value")
PY
    tar -xzf "$workdir/$filename" -C "$workdir"
    rm -rf "$dest"
    mkdir -p "$dest"
    mv "$workdir/go" "$dest/go"
  fi
fi

if [ -n "${GITHUB_PATH:-}" ]; then
  echo "$dest/go/bin" >> "$GITHUB_PATH"
fi
if [ -n "${GITHUB_ENV:-}" ]; then
  echo "GOTOOLCHAIN=local" >> "$GITHUB_ENV"
  if [ -n "${RUNNER_TEMP:-}" ]; then
    echo "GOMODCACHE=${RUNNER_TEMP}/go-mod" >> "$GITHUB_ENV"
    echo "GOCACHE=${RUNNER_TEMP}/go-build" >> "$GITHUB_ENV"
  fi
fi
export PATH="$dest/go/bin:$PATH"
export GOTOOLCHAIN=local
go version
