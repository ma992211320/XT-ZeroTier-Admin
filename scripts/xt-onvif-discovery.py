#!/usr/bin/env python3
"""List ONVIF cameras visible to this machine without camera addresses or credentials."""

import argparse
from contextlib import ExitStack
from ipaddress import IPv4Address, IPv4Network
import json
import select
import socket
import subprocess
import sys
import time
from urllib.parse import unquote, urlsplit
import uuid
import xml.etree.ElementTree as ET


DISCOVERY = "http://schemas.xmlsoap.org/ws/2005/04/discovery"
ADDRESSING = "http://schemas.xmlsoap.org/ws/2004/08/addressing"
GROUP = ("239.255.255.250", 3702)
SCOPE = "onvif://www.onvif.org/"


def probe(message_id, device_type):
    types = f"<d:Types>{device_type}</d:Types>" if device_type else ""
    return f'''<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"
        xmlns:a="{ADDRESSING}" xmlns:d="{DISCOVERY}"
        xmlns:dn="http://www.onvif.org/ver10/network/wsdl"
        xmlns:tds="http://www.onvif.org/ver10/device/wsdl">
      <s:Header>
        <a:Action>{DISCOVERY}/Probe</a:Action>
        <a:MessageID>{message_id}</a:MessageID>
        <a:To>urn:schemas-xmlsoap-org:ws:2005:04:discovery</a:To>
      </s:Header>
      <s:Body><d:Probe>{types}</d:Probe></s:Body>
    </s:Envelope>'''.encode()


def parse_matches(packet, message_ids, peer_ip):
    if b"<!" in packet or b"\x00" in packet:
        return
    try:
        envelope = ET.fromstring(packet)
    except ET.ParseError:
        return
    related = envelope.findtext(".//{*}RelatesTo")
    if related and related.strip() not in message_ids:
        return

    for match in envelope.findall(f".//{{{DISCOVERY}}}ProbeMatch"):
        scopes = match.findtext("{*}Scopes", "").split()
        types = match.findtext("{*}Types", "").split()
        if not (any(kind.split(":")[-1] == "NetworkVideoTransmitter" for kind in types)
                or any(scope.startswith(SCOPE) for scope in scopes)):
            continue
        addresses = []
        for address in match.findtext("{*}XAddrs", "").split():
            try:
                url = urlsplit(address)
                if url.scheme in ("http", "https") and url.hostname and url.username is None:
                    addresses.append(url._replace(query="", fragment="").geturl())
            except ValueError:
                continue
        if not addresses:
            continue
        endpoint = match.findtext("{*}EndpointReference/{*}Address", "").strip()
        name = next((unquote(scope[len(SCOPE + "name/"):]) for scope in scopes
                     if scope.startswith(SCOPE + "name/")), "")
        yield {"id": endpoint, "name": name, "reply_ip": peer_ip, "services": addresses}


def interface_addresses(prefix, *, networks=None, exact=False):
    if sys.platform == "win32":
        command = '''
            $ErrorActionPreference = 'Stop'
            [Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
            $connected = @(Get-NetIPInterface -AddressFamily IPv4 -ConnectionState Connected |
                Select-Object -ExpandProperty InterfaceIndex)
            $addresses = @(Get-NetIPAddress -AddressFamily IPv4 -AddressState Preferred |
                Where-Object { $_.InterfaceIndex -in $connected } |
                Select-Object InterfaceAlias, IPAddress, PrefixLength)
            ConvertTo-Json -Compress -InputObject $addresses
        '''
        result = subprocess.run(["powershell.exe", "-NoProfile", "-NonInteractive", "-Command", command],
                                check=True, capture_output=True, encoding="utf-8",
                                creationflags=subprocess.CREATE_NO_WINDOW, timeout=10)
        interfaces = [(row["InterfaceAlias"], row["IPAddress"], row["PrefixLength"])
                      for row in json.loads(result.stdout)]
    elif sys.platform.startswith("linux"):
        result = subprocess.run(["ip", "-j", "-4", "addr", "show", "up"],
                                check=True, capture_output=True, text=True)
        interfaces = [(interface["ifname"], address["local"], address["prefixlen"])
                      for interface in json.loads(result.stdout)
                      for address in interface["addr_info"]]
    else:
        return [] if prefix else [("default", "0.0.0.0")]

    selected = []
    for name, address, length in interfaces:
        matches = prefix is None or (name == prefix if exact else name.startswith(prefix))
        if matches and not IPv4Address(address).is_loopback:
            selected.append((name, address))
            if networks is not None:
                networks[address] = IPv4Network(f"{address}/{length}", strict=False)
    return selected


def discover(interfaces, timeout, verbose, *, normalize=None, limit=128):
    cameras = {}
    with ExitStack() as resources:
        sockets = {}
        for name, address in interfaces:
            try:
                client = resources.enter_context(socket.socket(socket.AF_INET, socket.SOCK_DGRAM))
                client.bind((address, 0))
                client.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_IF, socket.inet_aton(address))
                client.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_TTL, 1)
                message_ids = set()
                for device_type in ("dn:NetworkVideoTransmitter", "tds:Device", ""):
                    message_id = f"urn:uuid:{uuid.uuid4()}"
                    client.sendto(probe(message_id, device_type), GROUP)
                    message_ids.add(message_id)
            except OSError as error:
                print(f"ONVIF probes failed on {name} ({address}): {error}", file=sys.stderr)
                continue
            sockets[client] = (name, address, message_ids)
            if verbose:
                print(f"ONVIF probes sent on {name} ({address})", file=sys.stderr)
        if not sockets:
            raise OSError("no interface sent ONVIF probes")
        replies = dict.fromkeys(sockets, 0)
        deadline = time.monotonic() + timeout
        while (remaining := deadline - time.monotonic()) > 0:
            readable, _, _ = select.select(sockets, [], [], remaining)
            for client in readable:
                try:
                    packet, peer = client.recvfrom(65535)
                except ConnectionResetError:
                    continue
                replies[client] += 1
                for camera in parse_matches(packet, sockets[client][2], peer[0]):
                    if normalize:
                        camera = normalize(camera, sockets[client][1])
                        if camera is None:
                            continue
                    key = camera["id"] or camera["services"][0]
                    cameras[key] = camera
                    if len(cameras) >= limit:
                        return list(cameras.values())
        if verbose:
            for client, (name, address, _) in sockets.items():
                print(f"ONVIF responses on {name} ({address}): {replies[client]}", file=sys.stderr)
    return list(cameras.values())


LOCAL_NETWORKS = tuple(map(IPv4Network, ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10")))


def camera_ip(value):
    address = IPv4Address(value)
    if not any(address in network for network in LOCAL_NETWORKS):
        raise ValueError("摄像机需要使用私有 IPv4 地址")
    return address


def camera_url(value, address, schemes=("http", "https"), pin=False):
    if not isinstance(value, str) or len(value) > 2048 or any(ord(c) < 33 for c in value):
        raise ValueError("摄像机服务地址无效")
    url = urlsplit(value)
    if (url.scheme not in schemes or not url.hostname or url.username is not None
            or url.fragment or (not pin and url.hostname != address)
            or "\\" in value):
        raise ValueError("摄像机服务地址无效")
    port = url.port
    return url._replace(netloc=f"{address}:{port}" if port else address).geturl()


def trusted_camera(camera):
    address = str(camera_ip(camera["reply_ip"]))
    services = []
    for value in camera["services"][:8]:
        try:
            url = camera_url(value, address)
            if url not in services:
                services.append(url)
        except ValueError:
            continue
    if not services:
        raise ValueError("没有可用的 ONVIF 地址")
    return {"reply_ip": address, "services": services,
            "id": str(camera.get("id", ""))[:160],
            "name": "".join(c for c in str(camera.get("name", ""))[:100] if c.isprintable())}


def discover_lan(interface=None, timeout=4):
    networks = {}
    interfaces = interface_addresses(interface, networks=networks, exact=True)

    def normalize(camera, source):
        try:
            if source in networks and camera_ip(camera["reply_ip"]) in networks[source]:
                return trusted_camera(camera)
        except ValueError:
            return None
        return None

    return discover(interfaces, timeout, False, normalize=normalize, limit=64)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--interface-prefix", help="interface name prefix, for example br-lan or zt")
    parser.add_argument("--timeout", type=int, default=4, choices=range(1, 31), metavar="SECONDS")
    parser.add_argument("--verbose", action="store_true", help="show probe and response counts")
    args = parser.parse_args()
    try:
        interfaces = interface_addresses(args.interface_prefix)
        if not interfaces:
            parser.error("no active IPv4 interfaces match")
        print(json.dumps(discover(interfaces, args.timeout, args.verbose), ensure_ascii=True, indent=2))
    except (OSError, subprocess.CalledProcessError) as error:
        print(f"ONVIF discovery could not run: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
