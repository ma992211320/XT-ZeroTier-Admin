#!/bin/bash
# Dedicated resolver provisioned by the existing panel agent, only on the identified regional server.
set -euo pipefail
port=__DNS_PORT__
addresses=(__DNS_ADDRESSES__)
subnets=(__DNS_SUBNETS__)
config=/etc/unbound/xt-exit-dns.conf
unit=xt-exit-dns.service
chain=XT_EXIT_DNS
ipt() { iptables -w 10 "$@"; }

firewall_off() {
    local address protocol
    for address in "${addresses[@]}"; do
        for protocol in tcp udp; do
            while ipt -C INPUT -d "$address" -p "$protocol" --dport "$port" -j "$chain" 2>/dev/null; do
                ipt -D INPUT -d "$address" -p "$protocol" --dport "$port" -j "$chain"
            done
        done
    done
    if ipt -nL "$chain" >/dev/null 2>&1; then
        ipt -F "$chain"
        ipt -X "$chain"
    fi
}

firewall_on() {
    local i iface
    firewall_off
    ipt -N "$chain"
    for i in "${!addresses[@]}"; do
        iface=$(ip -o -4 addr show | awk -v addr="${addresses[i]}/${subnets[i]##*/}" '$4==addr && $2 ~ /^zt[a-zA-Z0-9]+$/ { print $2 }')
        [ -n "$iface" ] || { firewall_off; return 1; }
        ipt -A "$chain" -i "$iface" -s "${subnets[i]}" -d "${addresses[i]}" -p tcp -j ACCEPT
    done
    ipt -A "$chain" -j DROP
    for i in "${!addresses[@]}"; do
        ipt -I INPUT -d "${addresses[i]}" -p tcp --dport "$port" -j "$chain"
        ipt -I INPUT -d "${addresses[i]}" -p udp --dport "$port" -j "$chain"
    done
}

if [ "${1:-}" = --firewall-on ]; then firewall_on; exit; fi
if [ "${1:-}" = --firewall-off ]; then firewall_off; exit; fi

exec 9>/run/lock/xt-exit-dns.lock
flock -n 9 || exit 0
[ "$(zerotier-cli info | awk '$1 == "200" && $2 == "info" {print $3}')"  = __ZT_NODE__ ] ||
    { echo 'ZeroTier identity does not match the registered regional resolver' >&2; exit 1; }
for i in "${!addresses[@]}"; do
    ip -o -4 addr show | awk -v addr="${addresses[i]}/${subnets[i]##*/}" '$4==addr && $2 ~ /^zt[a-zA-Z0-9]+$/ {found=1} END {exit !found}'
done
if systemctl is-active --quiet "$unit"; then exit 0; fi

if [ ! -x /usr/sbin/unbound ]; then
    command -v apt-get >/dev/null
    # Prevent package post-install from starting the distro DNS service or
    # pointing resolvconf at it. XT runs only the separate instance below.
    systemctl mask unbound.service unbound-resolvconf.service
    timeout 180 apt-get -o DPkg::Lock::Timeout=45 update -qq
    DEBIAN_FRONTEND=noninteractive timeout 240 apt-get -o DPkg::Lock::Timeout=45         install -y --no-install-recommends unbound dns-root-data
fi
test -r /usr/share/dns/root.key
route=$(ip -4 route get 198.41.0.4)
uplink=$(awk '{for(i=1;i<NF;i++) if($i=="dev") {print $(i+1); exit}}' <<<"$route")
source=$(awk '{for(i=1;i<NF;i++) if($i=="src") {print $(i+1); exit}}' <<<"$route")
[[ -n "$uplink" && "$uplink" != zt* && "$source" =~ ^[0-9]+(\.[0-9]+){3}$ ]]
{
    printf 'server:\n'
    printf '    interface: %s@'"$port"'\n' "${addresses[@]}"
    printf '    access-control: %s allow\n' "${subnets[@]}"
    cat <<'CONF'
    access-control: 0.0.0.0/0 refuse
    do-ip6: no
    # UDP remains available for recursion. Serve clients over TCP only.
    interface-automatic: no
    tcp-upstream: no
    chroot: ""
    directory: "/etc/unbound"
    pidfile: ""
    use-syslog: no
    hide-identity: yes
    hide-version: yes
    qname-minimisation: yes
    log-queries: no
    log-replies: no
    trust-anchor-file: "/usr/share/dns/root.key"
CONF
    printf '    outgoing-interface: %s\n' "$source"
} > "$config"

cat > /etc/systemd/system/xt-exit-dns.service <<'UNIT'
[Unit]
Description=XT regional recursive DNS
After=network-online.target zerotier-one.service
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
User=unbound
Group=unbound
ExecStartPre=+/bin/bash /etc/xt-exit-dns/provision.sh --firewall-on
ExecStart=/usr/sbin/unbound -d -c /etc/unbound/xt-exit-dns.conf
ExecStopPost=+/bin/bash /etc/xt-exit-dns/provision.sh --firewall-off
Restart=on-failure
RestartSec=15
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes

[Install]
WantedBy=multi-user.target
UNIT
/usr/sbin/unbound-checkconf "$config"
systemctl daemon-reload
systemctl enable --now "$unit"
