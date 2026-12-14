using System.IO.Pipes;
using System.Net;
using System.Security.AccessControl;
using System.Security.Authentication;
using System.Security.Cryptography.X509Certificates;
using System.Security.Principal;
using System.Text;
using System.Text.Json;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Server.Kestrel.Https;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging;
using UsbBridge.Core;

namespace UsbBridge;

public record LocalRequest(string Action, Settings? Config = null, string? Value = null, string? Extra = null);
public record LocalResponse(bool Ok, JsonElement Data, string Error = "");
public sealed class BridgeService : BackgroundService
{
    readonly Config config = new();
    readonly UsbHost usb = new();
    readonly ClientBridge client;
    readonly LeaseManager host;
    readonly Cloud cloud = new();
    WebApplication? web;
    string webAddress = "", fenceAddresses = "";
    string error = "", auto = "";
    bool lockPresent;
    DateTimeOffset lastAuto;
    public BridgeService()
    {
        client = new(config);
        host = new(usb, new Fence(() => config.Value.HostIp, () => PeerIp(host?.Snapshot.Lease?.Owner)), new HostStore(), () => config.Value.DeviceId, () => config.Value.Enabled, () => PeerIp(host?.Snapshot.Lease?.Owner));
    }
    /// <summary>Client certificates the host accepts: same-account clients from the website, plus a manual pairing if one was saved.</summary>
    IEnumerable<Peer> Allowed()
    {
        foreach (var p in cloud.Peers) if (p.Fingerprint.Length == 64 && IPAddress.TryParse(p.ZtIp, out _)) yield return p;
        var c = config.Value;
        if (c.PeerFingerprint.Length == 64 && c.ClientIp.Length > 0 && !cloud.Peers.Any(p => p.Fingerprint == c.PeerFingerprint)) yield return new(c.PeerFingerprint, "手动配对", c.ClientIp);
    }
    Peer? AllowedPeer(string? pin) => pin == null ? null : Allowed().FirstOrDefault(p => p.Fingerprint == pin);
    string PeerIp(string? pin) => AllowedPeer(pin)?.ZtIp ?? "";
    protected override async Task ExecuteAsync(CancellationToken stop)
    {
        Product.Event("service-start", Product.Version);
        var pipe = PipeLoop(stop);
        var sync = SyncLoop(stop);
        ClearRestartFlag();
        try { if (Product.IsHost) await host.RecoverStartup(); else await client.RecoverStartup(); }
        catch (Exception e) { error = e.Message; }
        while (!stop.IsCancellationRequested)
        {
            try
            {
                if (Product.IsHost) { await AutoHost(); await UpdateHttps(stop); await host.Tick(); }
                else await client.Tick();
            }
            catch (Exception e) { error = e.Message; }
            try { await Task.Delay(1000, stop); } catch (OperationCanceledException) { }
        }
        if (web != null) await web.StopAsync(CancellationToken.None);
        // No optimistic clearing at shutdown: startup recovery verifies the device and persisted lease.
        try { await pipe; } catch (OperationCanceledException) { }
        try { await sync; } catch (OperationCanceledException) { }
    }
    async Task SyncLoop(CancellationToken stop)
    {
        while (!stop.IsCancellationRequested)
        {
            try { await cloud.Sync(Report()); } catch (Exception e) { Product.Event("cloud-sync", e.GetType().Name); }
            try { await Task.Delay(TimeSpan.FromSeconds(15), stop); } catch (OperationCanceledException) { }
        }
    }
    object Report()
    {
        string pin = Certificates.Pin(Certificates.Get(config));
        if (Product.IsHost)
            return new { role = "host", fingerprint = pin, name = Environment.MachineName, zt_ip = config.Value.HostIp, lock_present = lockPresent,
                phase = host.Snapshot.Phase.ToString(), in_use_by = host.Snapshot.Lease?.Owner ?? "", version = Product.Version };
        var s = client.Snapshot;
        return new { role = "client", fingerprint = pin, name = Environment.MachineName, zt_ip = Config.ZeroTierAddresses().FirstOrDefault() ?? "",
            lock_present = s.VirtualDevice, phase = s.Phase, in_use_by = s.Request != null ? config.Value.PeerFingerprint : "", version = Product.Version };
    }
    static void ClearRestartFlag()
    {
        // The dependency installer may ask for a reboot; once Windows has restarted since then the flag is stale.
        string flag = Product.File("restart-needed");
        if (File.Exists(flag) && File.GetLastWriteTimeUtc(flag) < DateTime.UtcNow - TimeSpan.FromMilliseconds(Environment.TickCount64)) File.Delete(flag);
    }
    /// <summary>
    /// Host self-configuration: listen on this machine's ZeroTier address, pick the lock when exactly one is
    /// plugged in and open sharing. Never picks between several identical locks and never touches a live session.
    /// </summary>
    async Task AutoHost()
    {
        if (DateTimeOffset.UtcNow - lastAuto < TimeSpan.FromSeconds(5)) return;
        lastAuto = DateTimeOffset.UtcNow;
        if (!File.Exists(Commands.Dependency)) { auto = "USB 共享组件未安装，请在「高级」里点安装"; lockPresent = false; return; }
        var addresses = Config.ZeroTierAddresses();
        if (addresses.Length == 0) { auto = "ZeroTier 未连接，请先打开 XT盒子 加入网络"; return; }
        if (host.Snapshot.Lease != null) { auto = ""; return; }
        if (!addresses.Contains(config.Value.HostIp)) { config.Update(c => c with { HostIp = addresses[0] }); Product.Event("auto", "host-address"); }
        var targets = (await usb.List()).Where(d => d.Target).ToArray();
        var present = targets.Where(d => d.BusId != null).ToArray();
        lockPresent = present.Any(d => d.InstanceId == config.Value.DeviceId);
        if (present.Length == 0) { auto = "请把 USB 锁插到这台电脑"; return; }
        if (!lockPresent)
        {
            if (present.Length > 1) { auto = "插了多把同型号的锁，请只留一把"; return; }
            config.Update(c => c with { DeviceId = present[0].InstanceId }); lockPresent = true; Product.Event("auto", "device-selected");
            await host.RecoverStartup();
        }
        if (host.Snapshot.Phase == Phase.Missing) await host.RecoverStartup();
        if (config.Value.Paused) { auto = "已停止共享（在「高级」里恢复）"; return; }
        if (!config.Value.Enabled)
        {
            if ((await usb.List()).Any(d => d.Shared)) { auto = "这台电脑已有别的 USB 共享，未自动开启"; return; }
            await new Fence(() => config.Value.HostIp, () => "").Deny(); config.Enabled(true); Product.Event("auto", "enabled");
        }
        auto = Allowed().Any() ? "" : "还没有同账号的用户端，请在要用锁的电脑上安装「USB锁远程 用户端」并登录同一个账号";
    }
    async Task UpdateHttps(CancellationToken stop)
    {
        string desired = config.Value.HostIp;
        string addresses = string.Join(",", Allowed().Select(p => p.ZtIp).Distinct().Order());
        if (desired == webAddress && addresses == fenceAddresses) return;
        if (desired != webAddress && web != null) { await web.StopAsync(stop); await web.DisposeAsync(); web = null; }
        if (desired.Length == 0) { webAddress = desired; return; }
        // Control port only from known clients; with none yet, keep it closed.
        if (addresses.Length == 0) await Commands.Ps("ControlDeny");
        else await Commands.Ps("ControlFence", "-HostIp", desired, "-ClientIp", addresses);
        fenceAddresses = addresses;
        if (desired == webAddress) return;
        var builder = WebApplication.CreateSlimBuilder();
        builder.Logging.ClearProviders(); // Do not enable HTTP request-body/access logging.
        builder.WebHost.ConfigureKestrel(o => o.Listen(IPAddress.Parse(desired), 3241, listen => listen.UseHttps(new HttpsConnectionAdapterOptions
        {
            ServerCertificate = Certificates.Get(config), SslProtocols = SslProtocols.Tls12 | SslProtocols.Tls13,
            ClientCertificateMode = ClientCertificateMode.RequireCertificate,
            ClientCertificateValidation = (cert, _, _) => AllowedPeer(Certificates.Pin(cert)) != null && DateTime.Now >= cert.NotBefore && DateTime.Now <= cert.NotAfter
        })));
        web = builder.Build();
        web.Use(async (context, next) =>
        {
            var certificate = await context.Connection.GetClientCertificateAsync();
            var peer = certificate == null ? null : AllowedPeer(Certificates.Pin(certificate));
            if (peer == null || context.Connection.RemoteIpAddress?.MapToIPv4().ToString() != peer.ZtIp)
            { context.Response.StatusCode = 403; return; }
            try { await next(context); }
            catch (BridgeError e) { context.Response.StatusCode = e.Status; await context.Response.WriteAsJsonAsync(new { error = e.Message }); }
            catch { context.Response.StatusCode = 503; await context.Response.WriteAsJsonAsync(new { error = "操作未确认，请查看 A 状态" }); }
        });
        string Owner(HttpContext c) => Certificates.Pin(c.Connection.ClientCertificate!);
        web.MapGet("/api/v1/health", () => Results.Json(new { version = Product.Version, host = config.Value.HostIp, enabled = config.Value.Enabled, state = host.Snapshot.Phase, originalTool = "未验证", signing = "未验证" }, Product.Json));
        web.MapGet("/api/v1/devices", async () => Results.Json((await usb.List()).Where(d => d.InstanceId == config.Value.DeviceId), Product.Json));
        web.MapGet("/api/v1/session", () => Results.Json(host.Snapshot, Product.Json));
        web.MapPost("/api/v1/session/acquire", async (HttpContext c) =>
        {
            using var body = await JsonDocument.ParseAsync(c.Request.Body);
            var result = await host.Acquire(Owner(c), body.RootElement.GetProperty("requestId").GetString() ?? "");
            return Results.Json(result, Product.Json);
        });
        web.MapPost("/api/v1/session/heartbeat", async (HttpContext c) =>
        {
            using var body = await JsonDocument.ParseAsync(c.Request.Body);
            return Results.Json(await host.Heartbeat(Owner(c), body.RootElement.GetProperty("sessionId").GetString() ?? ""), Product.Json);
        });
        web.MapPost("/api/v1/session/release", async (HttpContext c) =>
        {
            using var body = await JsonDocument.ParseAsync(c.Request.Body);
            await host.Release(Owner(c), body.RootElement.GetProperty("sessionId").GetString() ?? "");
            return Results.Json(new { released = true });
        });
        await web.StartAsync(stop); webAddress = desired;
    }
    async Task<object> Dispatch(LocalRequest r)
    {
        switch (r.Action)
        {
            case "status":
                return new { version = Product.Version, role = Product.Role, config = config.Value, fingerprint = Certificates.Pin(Certificates.Get(config)), state = Product.IsHost ? (object)host.Snapshot : client.Snapshot, heartbeatError = client.HeartbeatError, serviceError = error,
                    originalTool = Product.Read("manual.json", new Dictionary<string, string>()),
                    account = cloud.Login.Username, loggedIn = cloud.Login.Token.Length > 0, cloudError = cloud.Error, peers = cloud.Peers,
                    lockPresent, auto, dependency = File.Exists(Commands.Dependency), restartNeeded = File.Exists(Product.File("restart-needed")),
                    inUseName = Product.IsHost ? AllowedPeer(host.Snapshot.Lease?.Owner)?.Name ?? "" : "" };
            case "login":
                cloud.SignIn(r.Value ?? "", r.Extra ?? ""); await cloud.Sync(Report()); return new { account = cloud.Login.Username };
            case "logout":
                if (host.Snapshot.Lease != null || client.Snapshot.Request != null) throw new IOException("请先断开正在使用的锁，再退出登录");
                await cloud.SignOut(Certificates.Pin(Certificates.Get(config))); return new { loggedIn = false };
            case "environment":
                await Commands.CheckDependency(); error = "";
                return new { version = Product.Version, os = Environment.OSVersion.VersionString, addresses = Config.ZeroTierAddresses(), dependency = Commands.Dependency,
                    drivers = JsonSerializer.Deserialize<JsonElement>(await Commands.Ps("EnvironmentInventory")),
                    devices = Product.IsHost ? (object)(await usb.List()).Where(d => d.Target).ToArray() : Protocol.ParsePorts(await Commands.Run(Commands.Dependency, ["port"])) };
            case "configure":
                if (host.Snapshot.Lease != null || config.Value.Enabled || client.Snapshot.Request != null) throw new IOException("请先停止共享或断开连接，再修改配置");
                config.Save(r.Config ?? throw new IOException("配置为空")); error = "";
                if (Product.IsHost) await host.RecoverStartup();
                Product.Event("configure", "saved"); return new { saved = true };
            case "enable" when Product.IsHost:
                config.Update(c => c with { Paused = false }); lastAuto = default;
                await Commands.CheckDependency();
                var devices = await usb.List();
                if (!devices.Any(d => d.Target && d.InstanceId == config.Value.DeviceId && d.BusId != null)) throw new IOException("请明确选择并确认在位的指定锁");
                if (devices.Any(d => d.Shared)) throw new IOException("发现既有 USB 共享，拒绝接管");
                if (web == null) throw new IOException("ZeroTier 地址还没准备好，请稍后再试");
                await new Fence(() => config.Value.HostIp, () => "").Deny(); config.Enabled(true); return new { enabled = true };
            case "disable" when Product.IsHost:
                config.Update(c => c with { Paused = true }); config.Enabled(false); await host.AdminRelease(); return new { enabled = false };
            case "release" when Product.IsHost:
                await host.AdminRelease(); return host.Snapshot;
            case "connect" when !Product.IsHost:
                if (Environment.OSVersion.Version.Build < 18362) throw new IOException("用户端要求 Windows 10 1903 或更新版本（建议 Win10 22H2 / Win11）");
                if (r.Value is { Length: 64 } pick)
                {
                    // Pick a same-account host: its pin and address come from the website, the local address from the matching ZeroTier network.
                    if (client.Snapshot.Request != null) throw new IOException("请先断开当前的锁");
                    var target = cloud.Peers.FirstOrDefault(p => p.Fingerprint == pick) ?? throw new IOException("找不到这台服务端，请刷新");
                    if (!target.Online) throw new IOException("这台服务端不在线");
                    string local = Config.LocalFor(target.ZtIp);
                    if (local.Length == 0) throw new IOException("这台电脑和服务端不在同一个 ZeroTier 网络，请在 XT盒子里加入同一个网络");
                    config.Update(c => c with { HostIp = target.ZtIp, ClientIp = local, PeerFingerprint = target.Fingerprint });
                }
                await client.Connect(); return client.Snapshot;
            case "disconnect" when !Product.IsHost:
                await client.Disconnect(); return client.Snapshot;
            case "manual":
                if (r.Value is not ("原厂识别成功" or "测试签名及验签成功" or "A本机恢复使用成功")) throw new IOException("不支持的测试记录类型");
                var checks = Product.Read("manual.json", new Dictionary<string, string>());
                checks[r.Value] = "人工确认 " + DateTimeOffset.Now.ToString("O"); Product.Save("manual.json", checks); Product.Event("manual-confirmation", r.Value); return checks;
            case "diagnostic": return await Diagnostic();
            default: throw new IOException("不支持的本机操作");
        }
    }
    async Task<object> Diagnostic()
    {
        // Export only a whitelist; public.cer, config, private keys and command output are excluded.
        string target = Product.File("diagnostic.json");
        object environment;
        try { environment = await Dispatch(new("environment")); } catch (Exception e) { environment = new { error = e.Message }; }
        Product.Save("diagnostic.json", new { created = DateTimeOffset.UtcNow, version = Product.Version, role = Product.Role, environment,
            host = Product.IsHost ? host.Snapshot : null, client = Product.IsHost ? null : client.Snapshot,
            verification = Product.Read("manual.json", new Dictionary<string, string>()), automaticHardwareTests = "未执行：构建环境无实体锁与 Windows 原厂驱动", events = System.IO.File.Exists(Product.File("events.jsonl")) ? System.IO.File.ReadLines(Product.File("events.jsonl")).TakeLast(200).ToArray() : [] });
        return new { path = target };
    }
    async Task PipeLoop(CancellationToken stop)
    {
        var security = new PipeSecurity();
        security.AddAccessRule(new(new SecurityIdentifier(WellKnownSidType.NetworkSid, null), PipeAccessRights.FullControl, AccessControlType.Deny));
        foreach (var sid in new[] { config.Value.AllowedSid, "S-1-5-18", "S-1-5-32-544" }.Where(s => s.Length > 0))
            security.AddAccessRule(new(new SecurityIdentifier(sid), sid is "S-1-5-18" or "S-1-5-32-544" ? PipeAccessRights.FullControl : PipeAccessRights.ReadWrite, AccessControlType.Allow));
        while (!stop.IsCancellationRequested)
        {
            var pipe = NamedPipeServerStreamAcl.Create(Product.Service, PipeDirection.InOut, 8, PipeTransmissionMode.Byte, PipeOptions.Asynchronous, 32768, 32768, security);
            try { await pipe.WaitForConnectionAsync(stop); }
            catch { pipe.Dispose(); throw; }
            _ = HandlePipe(pipe, stop);
        }
    }
    async Task HandlePipe(NamedPipeServerStream pipe, CancellationToken stop)
    {
        using (pipe)
        {
            try
            {
                string? sid = null; bool admin = false;
                pipe.RunAsClient(() => { var id = WindowsIdentity.GetCurrent(); sid = id.User?.Value; admin = new WindowsPrincipal(id).IsInRole(WindowsBuiltInRole.Administrator); });
                if (sid != config.Value.AllowedSid && sid != "S-1-5-18" && !admin) return;
                using var timeout = CancellationTokenSource.CreateLinkedTokenSource(stop); timeout.CancelAfter(TimeSpan.FromSeconds(10));
                var bytes = new List<byte>(); byte[] buffer = new byte[1];
                while (bytes.Count < 16384)
                { int count = await pipe.ReadAsync(buffer, timeout.Token); if (count == 0 || buffer[0] == 10) break; bytes.Add(buffer[0]); }
                if (bytes.Count >= 16384) return;
                var request = JsonSerializer.Deserialize<LocalRequest>(bytes.ToArray(), Product.Json) ?? throw new IOException("请求为空");
                object response;
                try { response = new { ok = true, data = await Dispatch(request), error = "" }; }
                catch (Exception e) { response = new { ok = false, data = new { }, error = e.Message }; }
                byte[] reply = Encoding.UTF8.GetBytes(JsonSerializer.Serialize(response, Product.Wire) + "\n");
                await pipe.WriteAsync(reply, stop); await pipe.FlushAsync(stop);
            }
            catch (Exception e) when (e is not OperationCanceledException) { Product.Event("local-request", e.GetType().Name); }
        }
    }
}
