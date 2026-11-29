#!/bin/sh
# Install an extracted distribution. Never starts or enables a service.
set -eu
service_kind=
root=
source_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
while [ "$#" -gt 0 ]; do
 case "$1" in
  --service) service_kind=$2; shift 2 ;;
  --root) root=$2; shift 2 ;;
  --source) source_dir=$2; shift 2 ;;
  *) echo "usage: $0 --service systemd|sysvinit|openrc [--root staging-dir] [--source archive-dir]" >&2; exit 2 ;;
 esac
done
case "$service_kind" in systemd|sysvinit|openrc) ;; *) echo "select a service manager" >&2; exit 2 ;; esac
if [ -z "$root" ]; then
 [ "$(uname -s)" = Linux ] || { echo "Linux installation only" >&2; exit 1; }
 [ "$(id -u)" -eq 0 ] || { echo "root is required for installation" >&2; exit 1; }
 if ! id dccd >/dev/null 2>&1; then
  if command -v useradd >/dev/null 2>&1; then
   grep -q '^dccd:' /etc/group || groupadd --system dccd
   useradd --system --gid dccd --no-create-home --home-dir /var/lib/dccd --shell /usr/sbin/nologin dccd
  else
   grep -q '^dccd:' /etc/group || addgroup -S dccd
   adduser -S -D -H -h /var/lib/dccd -s /sbin/nologin -G dccd dccd
  fi
 fi
else
 case "$root" in /*) ;; *) echo "staging root must be absolute" >&2; exit 2 ;; esac
fi
for binary in dccd dccctl dcc-api-conformance trainpilot-bench; do
 [ -f "$source_dir/bin/$binary" ] || { echo "missing binary: $binary" >&2; exit 1; }
done
install -d -m 0755 "$root/usr/local/bin"
install -d -m 0750 "$root/etc/dccd" "$root/var/lib/dccd" "$root/var/log/dccd"
install -d -m 0755 "$root/etc/logrotate.d" "$root/usr/local/libexec"
install -m 0755 "$source_dir/deploy/dccd-reopen-logs" "$root/usr/local/libexec/dccd-reopen-logs"
if [ ! -e "$root/etc/logrotate.d/dccd" ]; then
 install -m 0644 "$source_dir/deploy/logrotate/dccd" "$root/etc/logrotate.d/dccd"
fi
printf '%s\n' "$service_kind" >"$root/etc/dccd/service-manager"
chmod 0644 "$root/etc/dccd/service-manager"
for binary in dccd dccctl dcc-api-conformance trainpilot-bench; do
 install -m 0755 "$source_dir/bin/$binary" "$root/usr/local/bin/$binary"
done
if [ ! -e "$root/etc/dccd/config.json" ]; then
 install -m 0640 "$source_dir/deploy/config.production.json" "$root/etc/dccd/config.json"
fi
case "$service_kind" in
 systemd)
  install -d -m 0755 "$root/etc/systemd/system"
  install -m 0644 "$source_dir/deploy/dccd.service" "$root/etc/systemd/system/dccd.service"
  ;;
 sysvinit|openrc)
  install -d -m 0755 "$root/etc/init.d"
  install -m 0755 "$source_dir/deploy/$service_kind/dccd" "$root/etc/init.d/dccd"
  ;;
esac
if [ -z "$root" ]; then
 chown root:dccd /etc/dccd /etc/dccd/config.json /etc/dccd/service-manager
 chown dccd:dccd /var/lib/dccd /var/log/dccd
fi
echo "Installed $service_kind service. Review configuration, then enable/start it explicitly."
