#!/usr/bin/env bash
set -euo pipefail
umask 077

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd -- "$script_dir/../.." && pwd)"

if [[ -z "${HOME:-}" || "$HOME" == "/" || "$HOME" != /* ]]; then
  echo "refusing to create a demo workspace without an absolute private HOME" >&2
  exit 2
fi

require_private_dir() {
  local path="$1"
  local label="$2"
  local owner mode

  if [[ ! -d "$path" ]]; then
    echo "$label is not a directory: $path" >&2
    exit 2
  fi
  owner="$(stat -c '%u' -- "$path")"
  mode="$(stat -c '%a' -- "$path")"
  if [[ "$owner" != "$(id -u)" ]] || (( (8#$mode & 022) != 0 )); then
    echo "refusing shared demo parent: $label must be owned by the current user and not group/other-writable: $path" >&2
    exit 2
  fi
}

require_private_dir "$HOME" "HOME"
cache_dir="$HOME/.cache"
mkdir -p "$cache_dir"
if [[ -L "$cache_dir" ]]; then
  echo "refusing symlinked demo cache: $cache_dir" >&2
  exit 2
fi
require_private_dir "$cache_dir" "demo cache"

demo_root="$(mktemp -d "$cache_dir/c4-demo.XXXXXXXX")"
demo_complete=false

cleanup_failed_setup() {
  if [[ "$demo_complete" != true ]]; then
    rm -rf -- "$demo_root"
  fi
}
trap cleanup_failed_setup EXIT

home_dir="$demo_root/home"
bin_dir="$demo_root/bin"
provider_dir="$home_dir/.c4/providers"
mkdir -p "$bin_dir" "$provider_dir"

(
  cd "$repo_root"
  go build -o "$bin_dir/c4" .
  go build -o "$bin_dir/range-c2" ./docs/demo/rangec2
)

port_in_use() {
  local port="$1"
  (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null
}

port=""
for candidate in $(seq 18080 18119); do
  if ! port_in_use "$candidate"; then
    port="$candidate"
    break
  fi
done
if [[ -z "$port" ]]; then
  echo "no loopback demo port available in 18080-18119" >&2
  exit 1
fi

cat > "$provider_dir/range-c2.yaml" <<EOF
type: exec
name: range-c2
start: "$bin_dir/range-c2 $port"
health:
  http: "http://127.0.0.1:$port/health"
timeout: 2
EOF
chmod 0600 "$provider_dir/range-c2.yaml"

cat > "$demo_root/env.sh" <<EOF
export HOME="$home_dir"
export PATH="$bin_dir:\$PATH"
export C4_DEMO_ROOT="$demo_root"
EOF
chmod 0600 "$demo_root/env.sh"

demo_complete=true
echo "Demo environment ready: $demo_root" >&2
echo "Selected loopback port: $port" >&2
printf '%s\n' "$demo_root/env.sh"
