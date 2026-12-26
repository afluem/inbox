#!/usr/bin/env bash
# Installs or upgrades inbox as a systemd service on this Linux server.
set -euo pipefail

version="0.12.1" # x-release-please-version
repository="https://github.com/afluem/inbox"
archive=""
settings=/etc/inbox/inbox.env

usage() {
  cat <<EOF
Install or upgrade inbox $version as a systemd service.

  sudo INBOX_HOSTNAME=inbox.example.com ./install.sh

Every INBOX_ variable in the environment is stored in $settings, and
the ones already there stay. Mail is stored in /var/lib/inbox.

  --version X.Y.Z   another version
  --archive FILE    a release archive on this server, instead of a download
  --help            this text

Settings: $repository/blob/main/docs/configuration.md
EOF
}

fail() {
  echo "install.sh: $*" >&2
  exit 1
}

while [ $# -gt 0 ]; do
  case "$1" in
    --version) version="${2:?--version needs a value}"; version="${version#v}"; shift 2 ;;
    --archive) archive="${2:?--archive needs a file}"; shift 2 ;;
    --help | -h) usage; exit 0 ;;
    *) fail "unknown option $1; see --help" ;;
  esac
done

[ "$(uname -s)" = Linux ] || fail "this installs on Linux with systemd; on other systems run the binary or the container"
[ "$(id -u)" = 0 ] || fail "run it as root: sudo INBOX_HOSTNAME=inbox.example.com ./install.sh"
[ -d /run/systemd/system ] || fail "systemd does not run here; use the container"
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64) arch=arm64 ;;
  *) fail "there is no release for $(uname -m)" ;;
esac

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

if [ -z "$archive" ]; then
  name="inbox_${version}_linux_${arch}.tar.gz"
  archive="$work/$name"
  for file in "$name" checksums.txt; do
    curl --fail --silent --show-error --location --proto '=https' --retry 5 --retry-all-errors \
      --output "$work/$file" "$repository/releases/download/v$version/$file" ||
      fail "could not download $file of version $version"
  done
  (cd "$work" && grep -F "  $name" checksums.txt | sha256sum --check --quiet -) ||
    fail "$name does not match its checksum"
fi
tar -xzf "$archive" -C "$work" inbox

install -d -m 755 /etc/inbox
touch "$settings"
chmod 600 "$settings"
while IFS='=' read -r -d '' key value; do
  case "$key" in
    INBOX_DATA_DIR) fail "mail is in /var/lib/inbox; mount another disk there instead of setting INBOX_DATA_DIR" ;;
    INBOX_*) ;;
    *) continue ;;
  esac
  case "$value" in *$'\n'*) fail "$key has a line break" ;; esac
  # systemd and bash read the same escapes inside double quotes.
  escaped="$(printf '%s' "$value" | sed 's/[\\"$`]/\\&/g')"
  grep -v "^$key=" "$settings" > "$work/settings" || true
  printf '%s="%s"\n' "$key" "$escaped" >> "$work/settings"
  cat "$work/settings" > "$settings"
done < <(env -0)
grep -q '^INBOX_HOSTNAME=' "$settings" ||
  fail "set the name of the server: sudo INBOX_HOSTNAME=inbox.example.com ./install.sh"

# The program that listens on a port, if one does.
holder() {
  local line
  line="$(ss -Hltnp "sport = :$1" 2> /dev/null | head -n 1)" || true
  case "$line" in
    "") ;;
    *'(("'*) line="${line#*\(\(\"}"; echo "${line%%\"*}" ;;
    *) echo "another program" ;;
  esac
}
if ! systemctl is-active --quiet inbox; then
  if ! grep -q '^INBOX_SMTP_ADDR=' "$settings"; then
    by="$(holder 25)"
    [ -z "$by" ] || fail "$by uses port 25; stop it, or set INBOX_SMTP_ADDR"
  fi
  if ! grep -q '^INBOX_TLS="off"' "$settings"; then
    for port in 80 443; do
      by="$(holder "$port")"
      [ -z "$by" ] || fail "$by uses port $port; stop it, or let it pass requests to inbox: $repository/blob/main/docs/install.md#behind-a-proxy"
    done
  fi
fi

id inbox > /dev/null 2>&1 ||
  useradd --system --user-group --no-create-home --home-dir /var/lib/inbox --shell /usr/sbin/nologin inbox

cat > /etc/systemd/system/inbox.service <<'EOF'
[Unit]
Description=Email inboxes for agents
Documentation=https://github.com/afluem/inbox
Wants=network-online.target
After=network-online.target
RequiresMountsFor=/var/lib/inbox

[Service]
ExecStart=/usr/local/bin/inbox
Environment=INBOX_DATA_DIR=/var/lib/inbox
EnvironmentFile=/etc/inbox/inbox.env
User=inbox
Group=inbox
StateDirectory=inbox
StateDirectoryMode=0700
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
Restart=on-failure
RestartSec=5
TimeoutStopSec=30

[Install]
WantedBy=multi-user.target
EOF

install -m 755 "$work/inbox" /usr/local/bin/inbox.new
mv /usr/local/bin/inbox.new /usr/local/bin/inbox
systemctl daemon-reload
systemctl enable --quiet inbox
systemctl restart inbox

restarts() { systemctl show --property NRestarts --value inbox; }
before="$(restarts)"
answers() (
  set -a
  # shellcheck source=/dev/null
  . "$settings"
  /usr/local/bin/inbox healthcheck > /dev/null 2>&1
)
for second in $(seq 180); do
  if answers; then
    journalctl --unit inbox --output cat --no-pager "_SYSTEMD_INVOCATION_ID=$(systemctl show --property InvocationID --value inbox)"
    if command -v ufw > /dev/null && [[ "$(ufw status)" == *"Status: active"* ]]; then
      echo "The firewall of this server is on. Open the ports: ufw allow 25,80,443/tcp"
    fi
    exit 0
  fi
  if [ "$(restarts)" != "$before" ]; then
    journalctl --unit inbox --output cat --no-pager --lines 30 >&2
    fail "inbox does not start; its log is above"
  fi
  [ "$second" != 10 ] || echo "Waiting for inbox to answer. The first start of a new version can take minutes with much mail."
  sleep 1
done
journalctl --unit inbox --output cat --no-pager --lines 30 >&2
fail "inbox runs and did not answer in 3 minutes; its log is above, and it may still be starting: journalctl --unit inbox --follow"
