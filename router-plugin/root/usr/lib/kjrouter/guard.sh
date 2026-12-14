#!/bin/sh
# Rollback guard for risky plugin changes (exit firewall rules, online upgrade).
# The agent snapshots files into $G/files before a change and removes $G once the
# website is reachable again. If the router rebooted (crash, watchdog, power) before
# that, or the deadline passed without contact, restore the snapshot here.
# Kept in plain shell so a broken agent.py cannot prevent its own rollback.
G=/etc/kjrouter/guard
NOTE=/etc/kjrouter/last_rollback
CRASH=/etc/kjrouter/crash

check() {
    [ -f "$G/deadline" ] || return 0
    boot="$(cat /proc/sys/kernel/random/boot_id)"
    up="$(cut -d. -f1 /proc/uptime)"
    if [ "$(cat "$G/boot_id" 2>/dev/null)" != "$boot" ]; then
        reason="改动后路由器重启了（死机、看门狗或断电），未能确认改动安全"
    elif [ "$up" -gt "$(cat "$G/deadline")" ]; then
        reason="改动后 10 分钟内连不上网站"
    else
        return 0
    fi
    kind="$(cat "$G/kind" 2>/dev/null)"
    [ -d "$G/files" ] && cp -a "$G/files/." /
    {
        echo "time=$(date '+%Y-%m-%d %H:%M:%S')"
        echo "kind=$(echo $kind)"
        echo "reason=$reason"
        echo "version=$(cat "$G/version" 2>/dev/null)"
        echo "exit_signature=$(cat "$G/exit_signature" 2>/dev/null)"
        echo "started=$(cat "$G/started" 2>/dev/null)"
    } > "$NOTE.tmp" && mv "$NOTE.tmp" "$NOTE"
    # Kernel panic/oops text survives reboot only where the firmware enables pstore.
    if [ -d /sys/fs/pstore ] && [ -n "$(ls /sys/fs/pstore 2>/dev/null)" ]; then
        rm -rf "$CRASH"; mkdir -p "$CRASH"
        cp /sys/fs/pstore/* "$CRASH/" 2>/dev/null
    fi
    rm -rf "$G"
    logger -t kjrouter "guard rollback ($kind): $reason"
    case " $(echo $kind) " in *" firewall "*) /etc/init.d/firewall reload >/dev/null 2>&1 ;; esac
    case " $(echo $kind) " in *" update "*) (sleep 2; /etc/init.d/kjrouter restart; /etc/init.d/rpcd restart) >/dev/null 2>&1 & ;; esac
}

if [ "$1" = loop ]; then
    while true; do check; sleep 30; done
fi
check
