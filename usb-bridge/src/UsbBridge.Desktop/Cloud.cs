using System.Net.Http;
using System.Net.Http.Json;
using System.Runtime.InteropServices;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace UsbBridge;

/// <summary>A machine of the other role under the same account, as reported by the website.</summary>
public record Peer(string Fingerprint = "", string Name = "", string ZtIp = "", bool Online = false, bool LockPresent = false, string Phase = "", string InUseBy = "", string InUseName = "");
public record CloudLogin(string Token = "", string Username = "");

/// <summary>
/// Same-account pairing through the website: the service reports its own certificate pin and ZeroTier
/// address and receives the other role's machines. Pins still gate every TLS connection; the account only
/// replaces copying addresses and fingerprints by hand.
/// </summary>
public sealed class Cloud
{
    public const string Api = "https://zero.kj1001.top";
    public static readonly JsonSerializerOptions Snake = new(JsonSerializerDefaults.Web) { PropertyNamingPolicy = JsonNamingPolicy.SnakeCaseLower, DefaultIgnoreCondition = JsonIgnoreCondition.Never };
    public CloudLogin Login { get; private set; } = Product.Read("cloud.json", new CloudLogin());
    public Peer[] Peers { get; private set; } = Product.Read("peers.json", Array.Empty<Peer>());
    public string Error { get; private set; } = "";
    public DateTimeOffset LastSync { get; private set; }
    static HttpClient Http(string token)
    {
        var http = new HttpClient { BaseAddress = new Uri(Api), Timeout = TimeSpan.FromSeconds(10) };
        http.DefaultRequestHeaders.Authorization = new("Bearer", token);
        http.DefaultRequestHeaders.UserAgent.ParseAdd("UsbBridge-" + Product.Role + "/" + Product.Version);
        return http;
    }
    public void SignIn(string token, string username)
    {
        if (token.Length is < 20 or > 200) throw new IOException("登录令牌无效");
        Login = new(token, username); Product.Save("cloud.json", Login); Error = ""; LastSync = default;
        Product.Event("cloud-login", "saved");
    }
    public async Task SignOut(string pin)
    {
        if (Login.Token.Length > 0)
            try { using var http = Http(Login.Token); await http.PostAsJsonAsync("/api/desktop/usb/forget", new { fingerprint = pin }); } catch { /* Offline sign-out still forgets locally. */ }
        Login = new(); Peers = []; Product.Save("cloud.json", Login); Product.Save("peers.json", Peers); Error = "";
        Product.Event("cloud-logout", "done");
    }
    public async Task Sync(object report)
    {
        if (Login.Token.Length == 0) return;
        try
        {
            using var http = Http(Login.Token);
            using var response = await http.PostAsJsonAsync("/api/desktop/usb/report", report, Snake);
            var body = await response.Content.ReadFromJsonAsync<JsonElement>();
            if (!body.TryGetProperty("ok", out var ok) || !ok.GetBoolean())
            {
                string code = body.TryGetProperty("code", out var c) ? c.GetString() ?? "" : "";
                if (code == "TOKEN_INVALID") { Login = new(); Product.Save("cloud.json", Login); Error = "登录已失效，请重新用 XT盒子账号登录"; return; }
                Error = body.TryGetProperty("message", out var m) ? m.GetString() ?? "网站返回错误" : "网站返回错误"; return;
            }
            var data = body.GetProperty("data");
            Peers = data.GetProperty("peers").Deserialize<Peer[]>(Snake) ?? [];
            Product.Save("peers.json", Peers);
            string name = data.GetProperty("username").GetString() ?? "";
            if (name != Login.Username) { Login = Login with { Username = name }; Product.Save("cloud.json", Login); }
            Error = ""; LastSync = DateTimeOffset.UtcNow;
        }
        catch (Exception e) when (e is HttpRequestException or TaskCanceledException or JsonException or KeyNotFoundException or InvalidOperationException)
        { Error = "连不上网站，暂用上次的配对名单"; }
    }
}

/// <summary>Borrow the XT Box login of the current Windows user (runs in the UI, never in the SYSTEM service).</summary>
public static class BoxLogin
{
    public static string AppKey => Product.IsHost ? "usbbridge-host" : "usbbridge-client";
    static string OptOutFile => Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData), "UsbBridge" + Product.Role, "boxsso-off");
    public static bool OptedOut => File.Exists(OptOutFile);
    public static void OptOut() { Directory.CreateDirectory(Path.GetDirectoryName(OptOutFile)!); File.WriteAllText(OptOutFile, "1"); }
    public static void OptIn() { try { File.Delete(OptOutFile); } catch { } }
    static string BoxToken()
    {
        string path = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData), "XTBox", "token.bin");
        if (!File.Exists(path)) return "";
        try { return System.Text.Encoding.UTF8.GetString(Unprotect(File.ReadAllBytes(path))).Trim(); } catch { return ""; }
    }
    /// <summary>Returns (token, username), or null when XT Box is not signed in.</summary>
    public static async Task<(string Token, string Username)?> Handoff()
    {
        string box = BoxToken();
        if (box.Length == 0) return null;
        using var http = new HttpClient { BaseAddress = new Uri(Cloud.Api), Timeout = TimeSpan.FromSeconds(15) };
        http.DefaultRequestHeaders.Authorization = new("Bearer", box);
        using var response = await http.PostAsJsonAsync("/api/box/handoff", new { app = AppKey, device_name = Environment.MachineName });
        var body = await response.Content.ReadFromJsonAsync<JsonElement>();
        if (!body.TryGetProperty("ok", out var ok) || !ok.GetBoolean())
        {
            if (body.TryGetProperty("code", out var code) && code.GetString() == "TOKEN_INVALID") return null;
            throw new IOException(body.TryGetProperty("message", out var m) ? m.GetString() : "网站返回错误");
        }
        var data = body.GetProperty("data");
        return (data.GetProperty("token").GetString() ?? "", data.GetProperty("user").GetProperty("username").GetString() ?? "");
    }
    [StructLayout(LayoutKind.Sequential)] struct Blob { public int Size; public IntPtr Data; }
    [DllImport("crypt32.dll", SetLastError = true)] static extern bool CryptUnprotectData(ref Blob input, IntPtr description, IntPtr entropy, IntPtr reserved, IntPtr prompt, int flags, ref Blob output);
    [DllImport("kernel32.dll")] static extern IntPtr LocalFree(IntPtr memory);
    // Same DPAPI (current user, no entropy) as XT Box's internal/boxsso.
    static byte[] Unprotect(byte[] data)
    {
        var handle = GCHandle.Alloc(data, GCHandleType.Pinned);
        try
        {
            var input = new Blob { Size = data.Length, Data = handle.AddrOfPinnedObject() }; var output = new Blob();
            if (!CryptUnprotectData(ref input, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero, 1, ref output)) throw new IOException("无法读取 XT盒子登录");
            try { var result = new byte[output.Size]; Marshal.Copy(output.Data, result, 0, output.Size); return result; }
            finally { LocalFree(output.Data); }
        }
        finally { handle.Free(); }
    }
}
