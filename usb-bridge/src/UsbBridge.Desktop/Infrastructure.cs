using System.Diagnostics;
using System.Net;
using System.Net.NetworkInformation;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;
using System.Security.Principal;
using System.Text.Json;
using System.Text.Json.Serialization;
using UsbBridge.Core;

namespace UsbBridge;

public static class Product
{
#if HOST
    public const bool IsHost = true;
    public const string Role = "Host";
#else
    public const bool IsHost = false;
    public const string Role = "Client";
#endif
    public const string Version = "0.2.2";
    public static string Service => "UsbBridge" + Role;
    public static string Dir => Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.CommonApplicationData), Service);
    public static readonly JsonSerializerOptions Json = new() { WriteIndented = true, PropertyNameCaseInsensitive = true, Converters = { new JsonStringEnumConverter() } };
    public static readonly JsonSerializerOptions Wire = new(Json) { WriteIndented = false };
    public static string File(string name) => Path.Combine(Dir, name);
    public static T Read<T>(string name, T fallback) => System.IO.File.Exists(File(name)) ? JsonSerializer.Deserialize<T>(System.IO.File.ReadAllText(File(name)), Json)! : fallback;
    public static void Save<T>(string name, T value)
    {
        string path = File(name), tmp = path + ".tmp";
        using (var f = new FileStream(tmp, FileMode.Create, FileAccess.Write, FileShare.None, 4096, FileOptions.WriteThrough))
        { JsonSerializer.Serialize(f, value, Json); f.Flush(true); }
        System.IO.File.Move(tmp, path, true);
    }
    public static void Event(string action, string result = "", string? session = null)
    {
        // Structured metadata only: never log process output, certificate bodies or USB payloads.
        string line = JsonSerializer.Serialize(new { time = DateTimeOffset.UtcNow, action, result, session });
        System.IO.File.AppendAllText(File("events.jsonl"), line + "\n");
    }
}
public record Settings(string AllowedSid = "", string Certificate = "", string HostIp = "", string ClientIp = "", string PeerFingerprint = "", string DeviceId = "", bool Enabled = false, bool Paused = false);
public sealed class Config
{
    public Settings Value { get; private set; } = Product.Read("config.json", new Settings());
    public void Save(Settings input)
    {
        if (!IPAddress.TryParse(input.HostIp, out var host) || host.AddressFamily != System.Net.Sockets.AddressFamily.InterNetwork ||
            !IPAddress.TryParse(input.ClientIp, out var peer) || peer.AddressFamily != System.Net.Sockets.AddressFamily.InterNetwork || host.Equals(peer))
            throw new IOException("请填写 A、B 两个不同的 ZeroTier IPv4 地址");
        string local = Product.IsHost ? input.HostIp : input.ClientIp;
        if (!ZeroTierAddresses().Contains(local)) throw new IOException("本机地址必须是已连接的 ZeroTier 网卡 IPv4 地址");
        string pin = NormalizePin(input.PeerFingerprint);
        if (pin.Length != 64 || pin.Any(c => !Uri.IsHexDigit(c))) throw new IOException("请核对另一端的完整 SHA-256 证书指纹（64 位）");
        input = input with { Certificate = Value.Certificate, AllowedSid = Value.AllowedSid, PeerFingerprint = pin, Enabled = Value.Enabled };
        Product.Save("config.json", input); Value = input;
    }
    public void Enabled(bool enabled) { var next = Value with { Enabled = enabled }; Product.Save("config.json", next); Value = next; }
    /// <summary>Automatic pairing writes addresses learned from the account, without the manual-entry checks.</summary>
    public void Update(Func<Settings, Settings> change) { var next = change(Value); if (next == Value) return; Product.Save("config.json", next); Value = next; }
    public static string NormalizePin(string text) => text.Replace(":", "").Replace(" ", "").Replace("-", "").Trim().ToUpperInvariant();
    static UnicastIPAddressInformation[] ZeroTierUnicast() => NetworkInterface.GetAllNetworkInterfaces().Where(n =>
        n.OperationalStatus == OperationalStatus.Up && (n.Name.Contains("ZeroTier", StringComparison.OrdinalIgnoreCase) || n.Description.Contains("ZeroTier", StringComparison.OrdinalIgnoreCase)))
        .SelectMany(n => n.GetIPProperties().UnicastAddresses).Where(a => a.Address.AddressFamily == System.Net.Sockets.AddressFamily.InterNetwork).ToArray();
    public static string[] ZeroTierAddresses() => ZeroTierUnicast().Select(a => a.Address.ToString()).ToArray();
    /// <summary>Local ZeroTier address on the same network as <paramref name="remote"/>; empty when none matches.</summary>
    public static string LocalFor(string remote)
    {
        if (!IPAddress.TryParse(remote, out var peer)) return "";
        byte[] r = peer.GetAddressBytes();
        foreach (var a in ZeroTierUnicast())
        {
            byte[] l = a.Address.GetAddressBytes(), m = a.IPv4Mask.GetAddressBytes();
            if (Enumerable.Range(0, 4).All(i => (l[i] & m[i]) == (r[i] & m[i]))) return a.Address.ToString();
        }
        return "";
    }
}
public static class Commands
{
    public static async Task<string> Run(string exe, IEnumerable<string> args, int timeout = 30)
    {
        var start = new ProcessStartInfo(exe) { UseShellExecute = false, CreateNoWindow = true, RedirectStandardOutput = true, RedirectStandardError = true };
        foreach (string arg in args) start.ArgumentList.Add(arg);
        using var process = Process.Start(start) ?? throw new IOException("无法启动依赖程序");
        var stdout = process.StandardOutput.ReadToEndAsync(); var stderr = process.StandardError.ReadToEndAsync();
        using var cancel = new CancellationTokenSource(TimeSpan.FromSeconds(timeout));
        try { await process.WaitForExitAsync(cancel.Token); }
        catch (OperationCanceledException) { try { process.Kill(true); } catch { } throw new IOException("命令超时，实际状态需重新检查；未自动重试"); }
        string result = await stdout; string error = await stderr;
        Product.Event("command", $"{Path.GetFileName(exe)} exit={process.ExitCode}");
        if (process.ExitCode != 0) throw new IOException($"{Path.GetFileName(exe)} 返回错误 {process.ExitCode}：{Clean(error)}");
        return result;
    }
    static string Clean(string text) => string.Concat(text.Take(300).Where(c => !char.IsControl(c) || c == ' '));
    public static Task<string> Ps(string operation, params string[] parameters) => Run(
        Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.System), @"WindowsPowerShell\v1.0\powershell.exe"),
        new[] { "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", Path.Combine(AppContext.BaseDirectory, "windows.ps1"), "-Operation", operation }.Concat(parameters), 45);
    public static string Dependency => Product.IsHost ? Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), @"usbipd-win\usbipd.exe") : Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), @"USBip\usbip.exe");
    public static async Task CheckDependency()
    {
        if (!System.IO.File.Exists(Dependency)) throw new IOException("请先点安装目录中的依赖安装程序，完成后重新检查环境");
        string version = FileVersionInfo.GetVersionInfo(Dependency).ProductVersion ?? "";
        string expected = Product.IsHost ? Protocol.UsbipdVersion : Protocol.UsbipVersion;
        if (!(version == expected || version.StartsWith(expected + ".") || version.StartsWith(expected + "+"))) throw new IOException($"需要固定版本 {expected}，实际版本 {version}，已停止操作");
        await Ps("VerifyInstalled", "-Binary", Dependency);
    }
}
public static class Certificates
{
    public static string Pin(X509Certificate2 certificate) => Convert.ToHexString(SHA256.HashData(certificate.RawData));
    public static X509Certificate2 Get(Config config)
    {
        using var store = new X509Store(StoreName.My, StoreLocation.LocalMachine); store.Open(OpenFlags.ReadOnly);
        var found = store.Certificates.Find(X509FindType.FindByThumbprint, config.Value.Certificate, false);
        return found.Count == 1 && found[0].HasPrivateKey ? found[0] : throw new IOException("服务证书丢失，请修复安装");
    }
    public static async Task Provision()
    {
        if (!new WindowsPrincipal(WindowsIdentity.GetCurrent()).IsInRole(WindowsBuiltInRole.Administrator)) throw new IOException("安装操作需要管理员权限");
        Directory.CreateDirectory(Product.Dir);
        string sid = WindowsIdentity.GetCurrent().User!.Value;
        await Commands.Ps("Provision", "-DataDirectory", Product.Dir, "-AllowedSid", sid);
        if (System.IO.File.Exists(Product.File("config.json"))) return;
        using RSA key = RSA.Create(3072);
        var request = new CertificateRequest("CN=" + Product.Service, key, HashAlgorithmName.SHA256, RSASignaturePadding.Pkcs1);
        request.CertificateExtensions.Add(new X509BasicConstraintsExtension(false, false, 0, true));
        request.CertificateExtensions.Add(new X509KeyUsageExtension(X509KeyUsageFlags.DigitalSignature | X509KeyUsageFlags.KeyEncipherment, true));
        request.CertificateExtensions.Add(new X509EnhancedKeyUsageExtension(new OidCollection { new("1.3.6.1.5.5.7.3.1"), new("1.3.6.1.5.5.7.3.2") }, true));
        using var generated = request.CreateSelfSigned(DateTimeOffset.UtcNow.AddMinutes(-5), DateTimeOffset.UtcNow.AddYears(3));
        byte[] pfx = generated.Export(X509ContentType.Pfx);
        using var cert = X509CertificateLoader.LoadPkcs12(pfx, null, X509KeyStorageFlags.MachineKeySet | X509KeyStorageFlags.PersistKeySet);
        CryptographicOperations.ZeroMemory(pfx);
        using var store = new X509Store(StoreName.My, StoreLocation.LocalMachine); store.Open(OpenFlags.ReadWrite); store.Add(cert);
        Product.Save("config.json", new Settings(sid, cert.Thumbprint));
        System.IO.File.WriteAllBytes(Product.File("public.cer"), cert.Export(X509ContentType.Cert));
        Product.Event("provision", "certificate-created");
    }
}
public sealed class HostStore : IStateStore
{
    public HostState Read() => Product.Read("host-state.json", new HostState());
    public void Write(HostState state) { Product.Save("host-state.json", state); Product.Event("host-state", state.Phase.ToString(), state.Lease?.Id); }
}
public sealed class UsbHost : IUsbHost
{
    public async Task<IReadOnlyList<UsbDevice>> List() { await Commands.CheckDependency(); return Protocol.ParseHost(await Commands.Run(Commands.Dependency, ["state"])); }
    public async Task Bind(string busId) { await Commands.Run(Commands.Dependency, ["bind", "--busid", busId]); }
    public async Task Unbind(UsbDevice device)
    {
        if (!device.Target || device.PersistedGuid == null) throw new IOException("拒绝解除非指定设备");
        await Commands.Run(Commands.Dependency, ["unbind", "--guid", device.PersistedGuid]);
    }
}
public sealed class Fence(Func<string> hostIp, Func<string> clientIp) : IDataFence
{
    public async Task Permit()
    {
        string client = clientIp();
        if (client.Length == 0) throw new IOException("找不到申请方的 ZeroTier 地址");
        await Commands.Ps("FencePermit", "-HostIp", hostIp(), "-ClientIp", client);
    }
    public async Task Deny() => await Commands.Ps("FenceDeny");
}
