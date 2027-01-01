#!/bin/sh
set -eu
cd "$(dirname "$0")"
if ! getent passwd pc-center >/dev/null; then
    useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin pc-center
fi
install -d -o root -g pc-center -m 0750 /etc/pc-center
install -d -o pc-center -g pc-center -m 0700 /var/lib/pc-center
if [ ! -d /var/lib/pc-center-key ]; then
    install -d -o pc-center -g pc-center -m 2700 /var/lib/pc-center-key
fi
install -o root -g root -m 0755 dist/pc-relay pc-center /usr/local/bin/
install -o root -g root -m 0644 pc-center.service /etc/systemd/system/
/usr/local/bin/pc-center init
systemctl daemon-reload
systemctl enable pc-center.service
systemctl restart pc-center.service
