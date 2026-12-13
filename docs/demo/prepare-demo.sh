#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd -- "$script_dir/../.." && pwd)"

demo_root_input="${C4_DEMO_ROOT:-/tmp/c4-demo}"
demo_root="$(realpath -m -- "$demo_root_input")"
case "$demo_root" in
  /tmp/c4-demo|/tmp/c4-demo/*) ;;
  *)
    echo "refusing to remove demo root outside /tmp/c4-demo: $demo_root" >&2
    exit 2
    ;;
esac

home_dir="$demo_root/home"
bin_dir="$demo_root/bin"
provider_dir="$home_dir/.c4/providers"

rm -rf -- "$demo_root"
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

echo "Demo environment ready: $demo_root"
echo "Run: source '$demo_root/env.sh'"
echo "Selected loopback port: $port"
