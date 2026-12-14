using System.Diagnostics;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;
using System.ServiceProcess;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Hosting;

namespace UsbBridge;

public static class Program
{
    [STAThread]
    public static int Main(string[] args)
    {
        try
        {
            if (System.Runtime.InteropServices.RuntimeInformation.OSArchitecture != System.Runtime.InteropServices.Architecture.X64)
                throw new IOException("本测试版仅支持 Windows x64，不支持 ARM64 或 32 位系统");
            if (args.Contains("--provision")) { Certificates.Provision().GetAwaiter().GetResult(); return 0; }
            if (args.Contains("--stop-service")) { StopService(); return 0; }
            if (args.Contains("--install-dependency")) { InstallDependency(args.Contains("--quiet")).GetAwaiter().GetResult(); return 0; }
            if (args.Contains("--cleanup")) { Cleanup().GetAwaiter().GetResult(); return 0; }
            if (args.Contains("--remove-dependency")) return RemoveDependency().GetAwaiter().GetResult();
            if (args.Contains("--service"))
            {
                var builder = Host.CreateApplicationBuilder();
                builder.Services.AddWindowsService(o => o.ServiceName = Product.Service);
                builder.Services.AddHostedService<BridgeService>();
                builder.Build().Run(); return 0;
            }
            new System.Windows.Application().Run(new MainWindow()); return 0;
        }
        catch (Exception e)
        {
            if (!args.Contains("--service") && !args.Contains("--quiet")) System.Windows.MessageBox.Show(e.Message, "USB 锁远程测试版", System.Windows.MessageBoxButton.OK, System.Windows.MessageBoxImage.Error);
            return 1;
        }
    }
    static async Task InstallDependency(bool quiet)
    {
        if (System.IO.File.Exists(Commands.Dependency))
        {
            await Commands.CheckDependency();
            if (!quiet) System.Windows.MessageBox.Show("固定版本依赖已安装且签名验证通过，无需重复安装。");
            return;
        }
        string file = Product.IsHost ? "usbipd-win_5.3.0_x64.msi" : "USBip-0.9.8.1-x64.exe";
        string expected = Product.IsHost ? "1C984914AEC944DE19B64EFF232421439629699F8138E3DDC29301175BC6D938" : "38CAD6D4432B52D5BB9409D9AD03B72FDFFC4ADA4CD3A48FBECA1A2752A8518A";
        string path = Path.Combine(AppContext.BaseDirectory, "vendor", file);
        if (Convert.ToHexString(SHA256.HashData(await System.IO.File.ReadAllBytesAsync(path))) != expected) throw new IOException("依赖安装包 SHA-256 不匹配，已停止");
        await Commands.Ps("VerifyInstalled", "-Binary", path);
        var start = Product.IsHost ? new ProcessStartInfo("msiexec.exe") : new ProcessStartInfo(path);
        start.UseShellExecute = true;
        if (Product.IsHost) { start.ArgumentList.Add("/i"); start.ArgumentList.Add(path); }
        // Called by our own installer with --quiet: no wizard, the reboot request is recorded instead of forced.
        if (quiet)
        {
            if (Product.IsHost) { start.ArgumentList.Add("/qn"); start.ArgumentList.Add("/norestart"); }
            else foreach (string a in new[] { "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/RESTARTEXITCODE=3010" }) start.ArgumentList.Add(a);
        }
        using var process = Process.Start(start) ?? throw new IOException("无法打开依赖安装程序");
        await process.WaitForExitAsync();
        if (process.ExitCode is not (0 or 3010)) throw new IOException("依赖安装返回 " + process.ExitCode);
        if (process.ExitCode == 3010) System.IO.File.WriteAllText(Product.File("restart-needed"), DateTimeOffset.UtcNow.ToString("O"));
        Product.Event("dependency-install", "exit=" + process.ExitCode);
        if (quiet) return;
        System.Windows.MessageBox.Show(process.ExitCode == 3010 ? "依赖要求重启 Windows，请保存工作后重启，再检查环境。" : "依赖安装结束，请检查环境；驱动安装可能需要重启 Windows。", "USB 锁远程测试版");
    }
    /// <summary>Uninstall also removes the USB/IP component we installed; 0 = removed or absent, 3010 = reboot needed.</summary>
    static async Task<int> RemoveDependency()
    {
        if (!System.IO.File.Exists(Commands.Dependency)) return 0;
        ProcessStartInfo start;
        if (Product.IsHost)
        {
            start = new ProcessStartInfo("msiexec.exe");
            foreach (string a in new[] { "/x", Path.Combine(AppContext.BaseDirectory, "vendor", "usbipd-win_5.3.0_x64.msi"), "/qn", "/norestart" }) start.ArgumentList.Add(a);
        }
        else
        {
            string uninstaller = Path.Combine(Path.GetDirectoryName(Commands.Dependency)!, "unins000.exe");
            if (!System.IO.File.Exists(uninstaller)) throw new IOException("找不到 USBip 的卸载程序");
            start = new ProcessStartInfo(uninstaller);
            foreach (string a in new[] { "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART" }) start.ArgumentList.Add(a);
        }
        start.UseShellExecute = false; start.CreateNoWindow = true;
        using var process = Process.Start(start) ?? throw new IOException("无法启动 USB 共享组件卸载");
        await process.WaitForExitAsync();
        if (process.ExitCode is not (0 or 3010)) throw new IOException("USB 共享组件卸载返回 " + process.ExitCode);
        return process.ExitCode;
    }
    static void StopService()
    {
        if (!ServiceController.GetServices().Any(s => s.ServiceName == Product.Service)) return;
        using var service = new ServiceController(Product.Service);
        if (service.Status != ServiceControllerStatus.Stopped) { service.Stop(); service.WaitForStatus(ServiceControllerStatus.Stopped, TimeSpan.FromSeconds(45)); }
    }
    static async Task Cleanup()
    {
        var config = new Config();
        if (Product.IsHost)
        {
            config.Enabled(false);
            var manager = new UsbBridge.Core.LeaseManager(new UsbHost(), new Fence(() => config.Value.HostIp, () => config.Value.ClientIp), new HostStore(), () => config.Value.DeviceId, () => false, () => config.Value.ClientIp);
            if (manager.Snapshot.Lease != null) await manager.AdminRelease();
            else if (System.IO.File.Exists(Commands.Dependency) && (await new UsbHost().List()).Any(d => d.InstanceId == config.Value.DeviceId && d.Shared)) throw new IOException("设备仍有外部共享，卸载已停止，请先解除共享");
            await Commands.Ps("CleanupRules");
        }
        else if (new ClientBridge(config).Snapshot.Request != null) await new ClientBridge(config).Disconnect();
        try { await new Cloud().SignOut(Certificates.Pin(Certificates.Get(config))); } catch { /* Offline uninstall: the website entry goes offline on its own. */ }
        using var store = new X509Store(StoreName.My, StoreLocation.LocalMachine); store.Open(OpenFlags.ReadWrite);
        foreach (var cert in store.Certificates.Find(X509FindType.FindByThumbprint, config.Value.Certificate, false)) store.Remove(cert);
        Product.Event("cleanup", "confirmed");
        Directory.Delete(Product.Dir, true);
    }
}
