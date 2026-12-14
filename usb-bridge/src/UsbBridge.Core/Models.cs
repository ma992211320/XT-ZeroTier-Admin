using System.Text.Json;
using System.Text.RegularExpressions;

namespace UsbBridge.Core;

public record UsbDevice(string InstanceId, string Description, string? BusId, string? PersistedGuid, string? ClientIPAddress, bool IsForced)
{
    public bool Target => InstanceId.Contains("VID_5448&PID_0003", StringComparison.OrdinalIgnoreCase);
    public bool Shared => PersistedGuid != null;
}
public enum Phase { Missing, Idle, Preparing, Attaching, Attached, Releasing, Recovery, Faulted }
public record Lease(string Id, string RequestId, string Owner, string InstanceId, string? BusId, DateTimeOffset Created, DateTimeOffset Heartbeat);
public record HostState(Phase Phase = Phase.Idle, Lease? Lease = null, string Error = "", string? LastRequest = null, string? LastOwner = null);
public sealed class BridgeError(int status, string message) : Exception(message) { public int Status { get; } = status; }
public interface IUsbHost
{
    Task<IReadOnlyList<UsbDevice>> List();
    Task Bind(string busId);
    Task Unbind(UsbDevice device);
}
public interface IDataFence { Task Permit(); Task Deny(); }
public interface IStateStore { HostState Read(); void Write(HostState state); }

public static class Protocol
{
    public const string UsbipdVersion = "5.3.0";
    public const string UsbipVersion = "0.9.8.1";
    public static IReadOnlyList<UsbDevice> ParseHost(string json)
    {
        using var doc = JsonDocument.Parse(json);
        if (!doc.RootElement.TryGetProperty("Devices", out var devices) || devices.ValueKind != JsonValueKind.Array)
            throw new InvalidDataException("usbipd state 格式不兼容，已停止操作");
        return devices.EnumerateArray().Select(d => new UsbDevice(
            d.GetProperty("InstanceId").GetString() ?? "", d.GetProperty("Description").GetString() ?? "",
            Text(d, "BusId"), Text(d, "PersistedGuid"), Text(d, "ClientIPAddress"), d.GetProperty("IsForced").GetBoolean())).ToArray();
    }
    static string? Text(JsonElement d, string key) => d.GetProperty(key).ValueKind == JsonValueKind.Null ? null : d.GetProperty(key).GetString();
    public record Port(int Number, string Host, string BusId);
    public static IReadOnlyList<Port> ParsePorts(string text)
    {
        // Fixed usbip-win2 0.9.8.1 port.cpp format. Never infer a device from VID/PID alone.
        var ports = new List<Port>();
        foreach (Match block in Regex.Matches(text, @"(?ms)^Port\s+(\d+):.*?(?=^Port\s+\d+:|\z)"))
        {
            var url = Regex.Match(block.Value, @"usbip://(?<host>[0-9.]+):3240/(?<bus>[0-9]+-[0-9]+)");
            if (!url.Success || !int.TryParse(block.Groups[1].Value, out int port) || port <= 0)
                throw new InvalidDataException("客户端端口格式不兼容，拒绝卸载未知设备");
            ports.Add(new(port, url.Groups["host"].Value, url.Groups["bus"].Value));
        }
        if (text.Contains("Port ", StringComparison.Ordinal) && ports.Count == 0)
            throw new InvalidDataException("无法识别客户端挂载端口");
        return ports;
    }
}
