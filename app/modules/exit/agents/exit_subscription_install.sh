#!/bin/bash
set -eu
umask 077
PANEL_BASE=__PANEL_BASE__
SERVER_ID="${1:-}"
AGENT_KEY="${2:-}"
[[ "$SERVER_ID" =~ ^[0-9]+$ ]] && [[ "$AGENT_KEY" =~ ^[a-f0-9]{48}$ ]] || exit 1
[ "$(id -u)" -eq 0 ] || exit 1
CONFIG="$(curl -fsS --connect-timeout 10 --max-time 20 -H "X-Agent-Key: $AGENT_KEY" "$PANEL_BASE/api/server-agent/exit-subscription/config?server_id=$SERVER_ID")"
if ! printf '%s' "$CONFIG" | grep -q '"enabled":true'; then
    rm -f /run/zt-panel-agent/subscription-version
    if systemctl cat xt-exit-subscription.service >/dev/null 2>&1; then
        systemctl disable --now xt-exit-subscription.service >/dev/null 2>&1
    fi
    exit 0
fi
command -v python3 >/dev/null
command -v openssl >/dev/null
VERSION="$(printf '%s' "$CONFIG" | python3 -c 'import json,sys; print(json.load(sys.stdin)["agent_version"])')"
[[ "$VERSION" =~ ^[0-9A-Za-z.]+$ ]] || exit 1
CONGESTION="$(printf '%s' "$CONFIG" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("tcp_congestion_control", ""))')"
if [ "$CONGESTION" = bbr ]; then
    if ! grep -qw bbr /proc/sys/net/ipv4/tcp_available_congestion_control && command -v modprobe >/dev/null 2>&1; then
        modprobe tcp_bbr >/dev/null 2>&1 || true
    fi
    if grep -qw bbr /proc/sys/net/ipv4/tcp_available_congestion_control; then
        if sysctl -w net.ipv4.tcp_congestion_control=bbr >/dev/null; then
            install -d -m 755 /etc/sysctl.d
            printf '%s\n' 'net.ipv4.tcp_congestion_control=bbr' > /etc/sysctl.d/99-xt-exit-bbr.conf
            chmod 644 /etc/sysctl.d/99-xt-exit-bbr.conf
            echo 'TCP congestion control configured: bbr'
        else
            echo 'The host denied the BBR setting; proxy upgrade will continue' >&2
        fi
    else
        echo 'BBR is unavailable in the running kernel' >&2
    fi
fi
CURRENT_PORT="$(sed -n "s/^EXIT_PORT='\([0-9]*\)'/\1/p" /etc/xt-exit-subscription/agent.conf 2>/dev/null || true)"
CURRENT_TRANSPORT="$(sed -n "s/^EXIT_TRANSPORT='\([a-z-]*\)'/\1/p" /etc/xt-exit-subscription/agent.conf 2>/dev/null || true)"
TRANSPORT=http
if [[ "$CURRENT_PORT" =~ ^(443|80)$ ]] && systemctl is-active --quiet xt-exit-subscription.service; then
    PORT="$CURRENT_PORT"
else
PORT="$(python3 - <<'PORT_PROBE'
import socket
for port in (443, 80):
    probe = socket.socket()
    try:
        probe.bind(('0.0.0.0', port))
        print(port)
        break
    except OSError:
        pass
    finally:
        probe.close()
else:
    print(18443)
PORT_PROBE
)"
fi
NGINX="$(command -v nginx || true)"
[ -n "$NGINX" ] || { [ ! -x /www/server/nginx/sbin/nginx ] || NGINX=/www/server/nginx/sbin/nginx; }
NGINX_DIR=''
if { [ "$PORT" = 18443 ] || [ "$CURRENT_TRANSPORT" = vless-ws ]; } && [ -n "$NGINX" ]; then
    if "$NGINX" -T 2>/dev/null | grep -Fq '/etc/nginx/conf.d/*.conf'; then
        NGINX_DIR=/etc/nginx/conf.d
    elif "$NGINX" -T 2>/dev/null | grep -Fq '/www/server/panel/vhost/nginx/*.conf'; then
        NGINX_DIR=/www/server/panel/vhost/nginx
    else
        INCLUDE_PATH="$("$NGINX" -T 2>/dev/null | sed -nE 's/^[[:space:]]*include[[:space:]]+([^;]*\*\.conf);.*/\1/p' | grep -E '/(conf.d|vhost)/' | head -1)"
        if [ -n "$INCLUDE_PATH" ] && [ -d "$(dirname "$INCLUDE_PATH")" ]; then
            NGINX_DIR="$(dirname "$INCLUDE_PATH")"
        fi
    fi
    if [ -n "$NGINX_DIR" ]; then
        TRANSPORT=vless-ws
        PORT=443
        if ! python3 -c 'import websockets' 2>/dev/null; then
            command -v apt-get >/dev/null
            apt-get -o Acquire::http::Proxy=DIRECT -o Acquire::https::Proxy=DIRECT update -qq
            DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::http::Proxy=DIRECT -o Acquire::https::Proxy=DIRECT install -y python3-websockets
        fi
    fi
fi
install -d -m 700 /etc/xt-exit-subscription /var/lib/xt-exit-subscription
install -d -m 755 /usr/local/lib/zt-panel-agent
cat > /etc/xt-exit-subscription/agent.conf <<EOF
PANEL_BASE='$PANEL_BASE'
SERVER_ID='$SERVER_ID'
AGENT_KEY='$AGENT_KEY'
EXIT_PORT='$PORT'
EXIT_TRANSPORT='$TRANSPORT'
EOF
if [ ! -s /etc/xt-exit-subscription/server.key ] || [ ! -s /etc/xt-exit-subscription/server.crt ]; then
    openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -sha256 -nodes -days 3650 \
        -subj /CN=XT-Exit -keyout /etc/xt-exit-subscription/server.key \
        -out /etc/xt-exit-subscription/server.crt >/dev/null 2>&1
fi
WORKER="$(mktemp /usr/local/lib/zt-panel-agent/.subscription.XXXXXX)"
cat > "$WORKER" <<'SUBSCRIPTION_PYTHON'
__SUBSCRIPTION_PROXY__
SUBSCRIPTION_PYTHON
chmod 700 "$WORKER"
mv -f "$WORKER" /usr/local/lib/zt-panel-agent/exit_subscription.py
cat > /etc/systemd/system/xt-exit-subscription.service <<'SUBSCRIPTION_UNIT'
[Unit]
Description=XT authenticated TLS exit for Clash subscriptions
After=network-online.target
Wants=network-online.target
[Service]
Type=simple
EnvironmentFile=/etc/xt-exit-subscription/agent.conf
ExecStart=/usr/bin/python3 /usr/local/lib/zt-panel-agent/exit_subscription.py
Restart=always
RestartSec=5
UMask=0077
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ReadWritePaths=/var/lib/xt-exit-subscription
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
LimitNOFILE=2048
MemoryMax=192M
TasksMax=32
[Install]
WantedBy=multi-user.target
SUBSCRIPTION_UNIT
if command -v ufw >/dev/null 2>&1 && LC_ALL=C ufw status | grep -q '^Status: active'; then
    for public_port in 443 80 18443; do
        ufw allow "$public_port/tcp" comment 'XT Clash subscription' >/dev/null
    done
fi
systemctl daemon-reload
systemctl enable xt-exit-subscription.service >/dev/null 2>&1
systemctl restart xt-exit-subscription.service
systemctl is-active --quiet xt-exit-subscription.service
if [ "$TRANSPORT" = vless-ws ]; then
    VHOST="$NGINX_DIR/xt-exit-subscription.conf"
    if [ -f "$VHOST" ] && ! grep -Fq '# XT managed subscription' "$VHOST"; then
        echo 'Subscription virtual host path is already in use' >&2
        exit 1
    fi
    BACKUP="$(mktemp)"
    [ ! -f "$VHOST" ] || cp -p "$VHOST" "$BACKUP"
    cat > "$VHOST" <<'SUBSCRIPTION_NGINX'
# XT managed subscription
server {
    listen 443 ssl;
    server_name xt-exit-subscription.invalid;
    ssl_certificate /etc/xt-exit-subscription/server.crt;
    ssl_certificate_key /etc/xt-exit-subscription/server.key;
    access_log off;
    location = /xt-clash {
        proxy_pass http://127.0.0.1:18444;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_read_timeout 600s;
        proxy_send_timeout 600s;
    }
    location / { return 404; }
}
SUBSCRIPTION_NGINX
    if ! "$NGINX" -t; then
        if [ -s "$BACKUP" ]; then cp -p "$BACKUP" "$VHOST"; else rm -f "$VHOST"; fi
        rm -f "$BACKUP"
        exit 1
    fi
    "$NGINX" -s reload
    rm -f "$BACKUP"
fi
install -d -m 755 /run/zt-panel-agent
printf '%s\n' "$VERSION" > /run/zt-panel-agent/subscription-version
echo 'Clash subscription exit installed'
