using System.Net;
using System.Net.Http;
using System.Net.Http.Json;
using System.Net.Security;
using System.Net.Sockets;
using System.Security.Authentication;
using System.Security.Cryptography.X509Certificates;
using System.Text.Json;
using UsbBridge.Core;

namespace UsbBridge;

public record ClientState(string Phase = "Idle", string? Session = null, string? Request = null, string? Host = null, string? BusId = null, int? Port = null, string Error = "", bool VirtualDevice = false);
public sealed class ClientBridge(Config config)
{
    readonly SemaphoreSlim gate = new(1, 1);
    ClientState state = Product.Read("client-state.json", new ClientState());
    DateTimeOffset lastHeartbeat;
    public string HeartbeatError { get; private set; } = "";
    public ClientState Snapshot => state;
    void Save(ClientState value) { Product.Save("client-state.json", value); state = value; Product.Event("client-state", value.Phase, value.Session); }
    HttpClient Http()
    {
        var c = config.Value;
        if (c.HostIp.Length == 0 || c.PeerFingerprint.Length != 64) throw new IOException("请先填写并核对两端地址、证书指纹");
        var handler = new SocketsHttpHandler { UseProxy = false, ConnectTimeout = TimeSpan.FromSeconds(5) };
        handler.ConnectCallback = async (context, cancellation) =>
        {
            var socket = new Socket(AddressFamily.InterNetwork, SocketType.Stream, ProtocolType.Tcp);
            try { socket.Bind(new IPEndPoint(IPAddress.Parse(c.ClientIp), 0)); await socket.ConnectAsync(context.DnsEndPoint, cancellation); return new NetworkStream(socket, true); }
            catch { socket.Dispose(); throw; }
        };
        handler.SslOptions = new SslClientAuthenticationOptions
        {
            EnabledSslProtocols = SslProtocols.Tls12 | SslProtocols.Tls13,
            ClientCertificates = new X509CertificateCollection { Certificates.Get(config) },
            RemoteCertificateValidationCallback = (_, cert, _, _) => cert != null &&
                Certificates.Pin(new X509Certificate2(cert)) == c.PeerFingerprint &&
                DateTime.UtcNow >= cert.GetEffectiveDateString().ToDate() && DateTime.UtcNow <= cert.GetExpirationDateString().ToDate()
        };
        return new HttpClient(handler) { BaseAddress = new Uri($"https://{c.HostIp}:3241"), Timeout = TimeSpan.FromSeconds(40) };
    }
    async Task<T> Call<T>(string path, object? body = null)
    {
        using var http = Http();
        using var response = body == null ? await http.GetAsync(path) : await http.PostAsJsonAsync(path, body, Product.Json);
        if (!response.IsSuccessStatusCode) throw new IOException($"A 返回 {(int)response.StatusCode}，请检查配对、设备和会话状态");
        return await response.Content.ReadFromJsonAsync<T>(Product.Json) ?? throw new IOException("A 返回了空响应");
    }
    async Task<IReadOnlyList<Protocol.Port>> Ports() => Protocol.ParsePorts(await Commands.Run(Commands.Dependency, ["port"]));
    public async Task Connect()
    {
        await gate.WaitAsync();
        try
        {
            if (state.Session != null || state.Phase == "Recovery") throw new IOException("旧会话未清理，请先点击断开");
            await Commands.CheckDependency();
            if ((await Ports()).Any(p => p.Host == config.Value.HostIp)) throw new IOException("已有指向 A 的 USB 挂载，测试版不接管既有挂载");
            string request = Guid.NewGuid().ToString();
            // Persist the request before the network call: a lost acquire reply remains recoverable.
            Save(new("Preparing", Request: request, Host: config.Value.HostIp));
            HostState acquired;
            try { acquired = await Call<HostState>("/api/v1/session/acquire", new { requestId = request }); }
            catch { Save(state with { Phase = "Recovery", Error = "申请结果未确认；未开始挂载，请点击断开查询并清理" }); throw; }
            var lease = acquired.Lease ?? throw new IOException("A 未返回会话");
            Save(state with { Phase = "Attaching", Session = lease.Id, BusId = lease.BusId });
            if (string.IsNullOrEmpty(lease.BusId)) throw new IOException("A 未返回在位设备编号");
            try
            {
                // --once prevents automatic attach attempts. No persistent/auto reattach mode is used.
                await Commands.Run(Commands.Dependency, ["attach", "-r", state.Host!, "-b", lease.BusId, "--once"], 30);
                var ports = (await Ports()).Where(p => p.Host == state.Host && p.BusId == state.BusId).ToArray();
                if (ports.Length != 1) throw new IOException("命令结束但无法唯一确认本次虚拟 USB 挂载");
                Save(state with { Port = ports[0].Number });
                bool present = false;
                for (int i = 0; i < 10; i++)
                {
                    present = (await Commands.Ps("VirtualTarget")).Trim() == "True";
                    if (present) break;
                    await Task.Delay(1000);
                }
                if (!present) throw new IOException("USB/IP 端口已挂载，但未确认虚拟锁出现；请诊断或断开，不代表原厂识别成功");
                Save(state with { Phase = "Attached", VirtualDevice = true, Error = "" });
            }
            catch (Exception e) { Save(state with { Phase = "Recovery", Error = e.Message }); throw; }
        }
        finally { gate.Release(); }
    }
    public async Task Disconnect()
    {
        await gate.WaitAsync();
        try
        {
            if (state.Request == null) return;
            await Commands.CheckDependency();
            Save(state with { Phase = "Releasing" });
            try
            {
                if (state.Session == null)
                {
                    var remote = await Call<HostState>("/api/v1/session");
                    if (remote.Lease?.RequestId == state.Request)
                        Save(state with { Session = remote.Lease.Id, BusId = remote.Lease.BusId });
                }
                if (state.BusId != null)
                {
                    var matches = (await Ports()).Where(p => p.Host == state.Host && p.BusId == state.BusId).ToArray();
                    if (matches.Length > 1) throw new IOException("挂载端口不唯一，拒绝批量卸载");
                    if (matches.Length == 1)
                    {
                        if (state.Port != null && state.Port != matches[0].Number) throw new IOException("挂载端口已变化，拒绝卸载可能属于别人的设备");
                        Save(state with { Port = matches[0].Number });
                        await Commands.Run(Commands.Dependency, ["detach", "-p", matches[0].Number.ToString()], 15);
                    }
                    if ((await Ports()).Any(p => p.Host == state.Host && p.BusId == state.BusId)) throw new IOException("虚拟端口仍存在，释放尚未完成");
                }
                if (state.Session != null) await Call<JsonElement>("/api/v1/session/release", new { sessionId = state.Session });
                var check = await Call<HostState>("/api/v1/session");
                if (check.Lease?.Id == state.Session && state.Session != null) throw new IOException("A 仍保留旧 USB 会话");
                Save(new()); HeartbeatError = "";
            }
            catch (Exception e) { Save(state with { Phase = "Recovery", Error = "释放未确认：" + e.Message }); throw; }
        }
        finally { gate.Release(); }
    }
    public async Task Tick()
    {
        var current = state;
        if (current.Session == null || current.Phase is "Releasing" or "Recovery" || DateTimeOffset.UtcNow - lastHeartbeat < TimeSpan.FromSeconds(5)) return;
        lastHeartbeat = DateTimeOffset.UtcNow;
        try { await Call<HostState>("/api/v1/session/heartbeat", new { sessionId = current.Session }); HeartbeatError = ""; }
        catch { HeartbeatError = "控制心跳未确认，业务结果未知；不会自动重连或重试签名"; }
        // Refresh actual import state without racing an in-progress connect/disconnect command.
        if (current.Phase != "Attached" || !await gate.WaitAsync(0)) return;
        try
        {
            if (state.Session != current.Session || state.Phase != "Attached") return;
            var ports = await Ports();
            bool present = ports.Any(p => p.Host == state.Host && p.BusId == state.BusId && p.Number == state.Port);
            if (present) present = (await Commands.Ps("VirtualTarget")).Trim() == "True";
            if (!present) Save(state with { Phase = "Recovery", VirtualDevice = false, Error = "虚拟锁或本次挂载已消失；不会自动重连，请断开并清理旧会话" });
        }
        catch { Save(state with { Phase = "Recovery", VirtualDevice = false, Error = "本次虚拟设备状态未确认，请断开清理；未自动重连" }); }
        finally { gate.Release(); }
    }
    public async Task RecoverStartup()
    {
        if (state.Request == null) return;
        Save(state with { Phase = "Recovery", Error = "服务重启，正在确认旧挂载；不会自动重连" });
        try { await Disconnect(); } catch { /* Keep Recovery until explicitly retried. */ }
    }
    public async Task<object> RemoteEnvironment() => await Call<JsonElement>("/api/v1/health");
}
static class CertificateDates { public static DateTime ToDate(this string value) => DateTime.Parse(value).ToUniversalTime(); }
