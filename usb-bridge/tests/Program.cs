using UsbBridge.Core;

static void Check(bool ok, string message) { if (!ok) throw new Exception(message); }
static async Task Reject(Func<Task> action, int status)
{
    try { await action(); } catch (BridgeError e) { Check(e.Status == status, $"Expected {status}, got {e.Status}"); return; }
    throw new Exception("Unsafe operation accepted");
}
const string identity = @"USB\VID_5448&PID_0003\LOCK-1";
const string other = @"USB\VID_1234&PID_5678\OTHER";
var usb = new FakeUsb(identity, other); var fence = new FakeFence(); var store = new MemoryStore();
var now = DateTimeOffset.UtcNow;
LeaseManager Manager() => new(usb, fence, store, () => identity, () => true, () => "192.168.42.20", () => now);
var manager = Manager();
await manager.RecoverStartup();
Check(manager.Snapshot.Phase == Phase.Idle, "initial state");
string request = Guid.NewGuid().ToString();
var results = await Task.WhenAll(Enumerable.Range(0, 20).Select(_ => manager.Acquire("B", request)));
Check(results.Select(r => r.Lease!.Id).Distinct().Count() == 1 && usb.Binds == 1, "idempotent acquire exported twice");
Check(fence.Permitted && fence.BeforeBind, "access restrictions were not installed before export");
await Reject(() => manager.Acquire("C", Guid.NewGuid().ToString()), 409);
await Reject(() => manager.Release("C", manager.Snapshot.Lease!.Id), 403);
usb.Client = "192.168.42.20"; await manager.Tick();
Check(manager.Snapshot.Phase == Phase.Attached, "actual attach not observed");
now = now.AddSeconds(21); usb.FailUnbind = true;
await Reject(() => manager.Tick(), 503);
Check(manager.Snapshot.Phase == Phase.Faulted && manager.Snapshot.Lease != null && !fence.Permitted, "timeout falsely freed a live device");
await Reject(() => manager.Acquire("B", Guid.NewGuid().ToString()), 409);
usb.FailUnbind = false;
await manager.AdminRelease();
Check(manager.Snapshot.Phase == Phase.Idle && manager.Snapshot.Lease == null && usb.OtherUnbinds == 0, "release touched other device");
await Reject(() => manager.Acquire("B", request), 409); // completed request must not create a new lease.
await manager.Acquire("B", Guid.NewGuid().ToString());
usb.Client = "192.168.42.20";
var restarted = Manager(); await restarted.RecoverStartup();
Check(restarted.Snapshot.Lease == null && usb.Client == null, "restart skipped actual-session recovery");
usb.ExternalShared = true;
await Reject(() => restarted.Acquire("B", Guid.NewGuid().ToString()), 409);
usb.ExternalShared = false;
usb.Shared = true; // no persisted project lease: never take over third-party export.
await restarted.RecoverStartup();
Check(restarted.Snapshot.Phase == Phase.Faulted && usb.Shared, "external export was taken over");
usb.Shared = false;
await restarted.RecoverStartup();
usb.Bus = null;
await Reject(() => restarted.Acquire("B", Guid.NewGuid().ToString()), 503);
usb.Bus = "2-9"; await restarted.RecoverStartup();
await restarted.Acquire("B", Guid.NewGuid().ToString());
Check(usb.LastBus == "2-9", "stale USB bus id reused");
await restarted.AdminRelease();
usb.MissingIdentity = true;
await Reject(() => restarted.Acquire("B", Guid.NewGuid().ToString()), 503);
Check(usb.Binds == 3, "same VID/PID replacement silently bound");
var parsed = Protocol.ParseHost("""{"Devices":[{"InstanceId":"USB\\VID_5448&PID_0003\\LOCK-1","Description":"lock","BusId":"2-9","PersistedGuid":null,"ClientIPAddress":null,"IsForced":false}]}""");
Check(parsed.Count == 1 && parsed[0].Target, "pinned state parser");
var ports = Protocol.ParsePorts("""
Imported USB devices
====================
Port 01: device in use at full-speed
 lock
 -> usbip://192.168.42.62:3240/2-9
 -> remote bus/dev: 002/009
 -> serial:
 -> mode: zero-copy
Port 02: device in use at full-speed
 other
 -> usbip://192.168.42.99:3240/1-3
""");
Check(ports.Count == 2 && ports[0].Number == 1 && ports[0].BusId == "2-9", "port parser mixed devices");
try { Protocol.ParsePorts("Port 01: changed output\n -> strange://bad"); throw new Exception("unknown output accepted"); } catch (InvalidDataException) { }
Console.WriteLine("PASS: concurrent/idempotent acquire; non-holder release denied; heartbeat timeout retains occupancy on failed detach; explicit access fence before bind; startup recovery; missing/replaced device; bus-id refresh; no unrelated unbind; fixed-version state/port parsing.");
Console.WriteLine("NOT EXECUTED: Windows drivers, physical USB export/import, native CA recognition, signing/verification, C device firewall penetration, actual unplug/reboot recovery.");

sealed class MemoryStore : IStateStore { HostState state = new(); public HostState Read() => state; public void Write(HostState next) => state = next; }
sealed class FakeFence : IDataFence
{
    public bool Permitted, BeforeBind;
    public Task Permit() { Permitted = true; BeforeBind = true; return Task.CompletedTask; }
    public Task Deny() { Permitted = false; return Task.CompletedTask; }
}
sealed class FakeUsb(string identity, string other) : IUsbHost
{
    public bool Shared, ExternalShared, FailUnbind, MissingIdentity;
    public string? Client, Bus = "1-2", LastBus;
    public int Binds, OtherUnbinds;
    public Task<IReadOnlyList<UsbDevice>> List() => Task.FromResult<IReadOnlyList<UsbDevice>>([
        new(MissingIdentity ? identity + "-replacement" : identity, "lock", Bus, Shared ? "guid1" : null, Client, false),
        new(other, "other", "1-3", ExternalShared ? "guid2" : null, null, false)]);
    public Task Bind(string bus) { Binds++; LastBus = bus; Shared = true; return Task.CompletedTask; }
    public Task Unbind(UsbDevice device)
    {
        if (device.InstanceId != identity) OtherUnbinds++;
        if (FailUnbind) throw new IOException("simulated kernel detach failure");
        Shared = false; Client = null; return Task.CompletedTask;
    }
}
