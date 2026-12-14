"""Read the event topics and sample notifications from an XT camera."""

import argparse
from contextlib import closing, contextmanager
from getpass import getpass
import json
import os
from pathlib import Path
import socket
import sqlite3
import sys
import time
from urllib.parse import urlsplit

from onvif import Camera, DEVICE, OnvifConnectionError, OnvifXmlError
from onvif_discovery import camera_ip, camera_url
from recorder import protect

EVENTS = "http://www.onvif.org/ver10/events/wsdl"
NOTIFICATION = "http://docs.oasis-open.org/wsn/b-2"


def event_endpoint(camera):
    try:
        result = camera.soap(camera.endpoint, DEVICE, "GetServices", "<m:IncludeCapability>false</m:IncludeCapability>")
        for service in result.findall(".//{*}Service"):
            if service.findtext("{*}Namespace") == EVENTS:
                return camera_url(service.findtext("{*}XAddr"), camera.address, pin=True)
    except ValueError:
        pass
    result = camera.soap(camera.endpoint, DEVICE, "GetCapabilities", "<m:Category>Events</m:Category>")
    return camera_url(result.findtext(".//{*}Events/{*}XAddr"), camera.address, pin=True)


def topic_descriptions(parent, path=""):
    if parent is None:
        return
    for node in parent:
        name = node.tag.rsplit("}", 1)[-1]
        topic = f"{path}/{name}" if path else name
        description = node.find("{*}MessageDescription")
        if description is not None or node.get("{http://docs.oasis-open.org/wsn/t-1}topic") in ("true", "1"):
            data = node.findall("{*}MessageDescription/{*}Data/*")
            yield {"topic": topic, "data": {field.get("Name", ""): field.get("Type", "") for field in data}}
        if name != "MessageDescription":
            yield from topic_descriptions(node, topic)


def tcp_check(endpoint):
    url = urlsplit(endpoint)
    port = url.port or (443 if url.scheme == "https" else 80)
    result = {"port": port}
    try:
        with socket.create_connection((url.hostname, port), timeout=3):
            result["reachable"] = True
    except OSError as error:
        result.update(reachable=False, error=type(error).__name__,
                      code=getattr(error, "winerror", None) or error.errno)
    return result


@contextmanager
def subscription(camera, endpoint, seconds, report):
    response = camera.soap(endpoint, EVENTS, "CreatePullPointSubscription",
                           f"<m:InitialTerminationTime>PT{seconds + 30}S</m:InitialTerminationTime>",
                           action=f"{EVENTS}/EventPortType/CreatePullPointSubscriptionRequest")
    reference = response.find(".//{*}SubscriptionReference")
    if reference is None:
        raise ValueError("摄像机没有返回事件订阅地址")
    address = camera_url(reference.findtext("{*}Address"), camera.address, pin=True)
    parameters = reference.findall("{*}ReferenceParameters/*")
    advertised = urlsplit(address)
    event_service = urlsplit(endpoint)
    report("subscription", {"service_port": event_service.port, "pull_port": advertised.port,
                            "pull_scheme": advertised.scheme, "reference_parameters": len(parameters)})
    try:
        yield address, parameters
    finally:
        try:
            camera.soap(address, NOTIFICATION, "Unsubscribe", reference_parameters=parameters,
                        action="http://docs.oasis-open.org/wsn/bw-2/SubscriptionManager/UnsubscribeRequest")
        except ValueError as error:
            report("unsubscribe_error", str(error))


def notifications(camera, endpoint, parameters):
    response = camera.soap(endpoint, EVENTS, "PullMessages",
                           "<m:Timeout>PT3S</m:Timeout><m:MessageLimit>32</m:MessageLimit>",
                           action=f"{EVENTS}/PullPointSubscription/PullMessagesRequest",
                           reference_parameters=parameters, timeout=15)
    for notification in response.findall(".//{*}NotificationMessage"):
        message = notification.find("{*}Message/{*}Message")
        if message is None:
            continue
        data = message.findall("{*}Data/{*}SimpleItem")
        elements = message.findall("{*}Data/{*}ElementItem")
        yield {"topic": notification.findtext("{*}Topic", "").strip(),
               "utc": message.get("UtcTime"), "operation": message.get("PropertyOperation"),
               "data": {item.get("Name", "")[:100]: item.get("Value", "")[:100] for item in data},
               "element_data": [item.get("Name", "")[:100] for item in elements]}


def saved_camera(address):
    directory = Path(os.environ.get("LOCALAPPDATA", Path.home())) / "XTMonitor"
    with closing(sqlite3.connect((directory / "monitor.sqlite3").as_uri() + "?mode=ro", uri=True)) as db:
        rows = db.execute("SELECT endpoint, secret FROM camera WHERE ip=? LIMIT 2", (address,)).fetchall()
    if len(rows) != 1:
        raise ValueError("XT 监控助手中应当有一台使用此 IP 的摄像机")
    endpoint, secret = rows[0]
    _, username, password = json.loads(protect(secret, decrypt=True))
    return Camera(endpoint, address, username, password)


def probe(camera, seconds, report):
    camera.synchronize_clock()
    try:
        info = camera.soap(camera.endpoint, DEVICE, "GetDeviceInformation")
        report("device", {field: info.findtext(f".//{{*}}{field}", "")[:100]
                          for field in ("Manufacturer", "Model", "FirmwareVersion")})
    except ValueError as error:
        report("device_query_error", str(error))
    endpoint = event_endpoint(camera)
    try:
        result = camera.soap(endpoint, EVENTS, "GetEventProperties",
                             action=f"{EVENTS}/EventPortType/GetEventPropertiesRequest")
        report("topics", list(topic_descriptions(result.find(".//{*}TopicSet"))))
    except OnvifXmlError as error:
        report("topics_query_error", str(error))
        report("unparsed_person_hints", error.person_hints)
    except ValueError as error:
        report("topics_query_error", str(error))
    count = 0
    with subscription(camera, endpoint, seconds, report) as (address, parameters):
        print(f"事件订阅已建立。请在接下来 {seconds} 秒内让人经过摄像机画面。", flush=True)
        deadline = time.monotonic() + seconds
        failures = 0
        while time.monotonic() < deadline:
            started = time.monotonic()
            try:
                for notification in notifications(camera, address, parameters):
                    report("notification", notification)
                    count += 1
            except OnvifConnectionError as error:
                report("pull_error", str(error))
                if failures == 0:
                    report("pull_tcp", tcp_check(address))
                    report("service_tcp", tcp_check(endpoint))
                failures += 1
                if failures == 3 or time.monotonic() >= deadline:
                    raise
                time.sleep(1)
                continue
            failures = 0
            time.sleep(max(0, 0.25 - (time.monotonic() - started)))
    report("complete", {"notifications": count})


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--ip", required=True)
    parser.add_argument("--ask-credentials", action="store_true")
    parser.add_argument("--output", type=Path, default=Path("XT-ONVIF-events-v3.jsonl"))
    args = parser.parse_args()
    with args.output.open("w", encoding="utf-8") as output:
        def report(kind, data):
            print(json.dumps({"kind": kind, "data": data}, ensure_ascii=False), file=output, flush=True)

        try:
            address = str(camera_ip(args.ip))
            if args.ask_credentials:
                if not sys.stdin.isatty():
                    raise ValueError("请在交互式终端运行，以便隐藏密码输入")
                username = input("ONVIF username: ")
                password = getpass("ONVIF password: ")
                camera = Camera(f"http://{address}:2020/onvif/device_service", address, username, password)
            else:
                camera = saved_camera(address)
            probe(camera, 60, report)
        except (OSError, ValueError, sqlite3.Error) as error:
            print(f"检测中止。{error}", file=sys.stderr)
            report("error", str(error))
            return 1
    print(f"检测完成。请发送 {args.output.resolve()}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
