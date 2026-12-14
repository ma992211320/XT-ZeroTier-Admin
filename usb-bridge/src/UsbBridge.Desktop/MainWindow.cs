using System.Diagnostics;
using System.IO.Pipes;
using System.Security.Principal;
using System.Text;
using System.Text.Json;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Media;
using System.Windows.Threading;
using UsbBridge.Core;

namespace UsbBridge;

public sealed class MainWindow : Window
{
    readonly TextBox own = new() { IsReadOnly = true }, output = new() { IsReadOnly = true, AcceptsReturn = true, TextWrapping = TextWrapping.Wrap, Height = 220, VerticalScrollBarVisibility = ScrollBarVisibility.Auto };
    readonly TextBlock account = new() { VerticalAlignment = VerticalAlignment.Center, FontSize = 14 }, headline = new() { FontSize = 20, FontWeight = FontWeights.SemiBold, TextWrapping = TextWrapping.Wrap },
        hint = new() { TextWrapping = TextWrapping.Wrap, Foreground = Brushes.DimGray, Margin = new Thickness(0, 4, 0, 0) },
        message = new() { TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0, 8, 0, 0) }, listTitle = new() { FontSize = 15, FontWeight = FontWeights.SemiBold, Margin = new Thickness(0, 16, 0, 6) };
    readonly Button login = new() { Content = "用 XT盒子账号登录", Padding = new Thickness(12, 5, 12, 5), Margin = new Thickness(12, 0, 0, 0) },
        logout = new() { Content = "退出登录", Padding = new Thickness(10, 4, 10, 4), Margin = new Thickness(12, 0, 0, 0) };
    readonly StackPanel peers = new();
    readonly Border card = new() { CornerRadius = new CornerRadius(8), Padding = new Thickness(16), Margin = new Thickness(0, 12, 0, 0) };
    bool busy, triedBox;
    string peerKey = "";
    public MainWindow()
    {
        Title = "USB 锁远程 · " + (Product.IsHost ? "服务端（插锁的电脑）" : "用户端") + " · " + Product.Version + " 测试版";
        Width = 720; Height = 720; MinWidth = 560; MinHeight = 480;
        var root = new StackPanel { Margin = new Thickness(20) };
        Content = new ScrollViewer { Content = root, VerticalScrollBarVisibility = ScrollBarVisibility.Auto };
        root.Children.Add(new TextBlock { Text = Title, FontSize = 22 });
        var bar = new StackPanel { Orientation = Orientation.Horizontal, Margin = new Thickness(0, 12, 0, 0) };
        bar.Children.Add(account); bar.Children.Add(login); bar.Children.Add(logout); root.Children.Add(bar);
        login.Click += async (_, _) => await Run(LoginWithBox);
        logout.Click += async (_, _) => await Run(() => Confirm("退出后这台电脑会从账号的配对名单里去掉。确认退出？", async () => { await Request(new("logout")); BoxLogin.OptOut(); }));
        var inner = new StackPanel(); inner.Children.Add(headline); inner.Children.Add(hint); card.Child = inner; root.Children.Add(card);
        root.Children.Add(message);
        listTitle.Text = Product.IsHost ? "同账号下可以用这把锁的电脑" : "同账号下的锁";
        root.Children.Add(listTitle); root.Children.Add(peers);
        root.Children.Add(Advanced());
        Loaded += async (_, _) => await Refresh();
        var timer = new DispatcherTimer { Interval = TimeSpan.FromSeconds(3) }; timer.Tick += async (_, _) => { if (!busy) await Refresh(); }; timer.Start();
    }
    Expander Advanced()
    {
        var panel = new StackPanel { Margin = new Thickness(0, 8, 0, 0) };
        var buttons = new WrapPanel { Margin = new Thickness(0, 0, 0, 8) }; panel.Children.Add(buttons);
        Button(buttons, "安装 / 检查 USB 共享组件", () => { Elevated("--install-dependency"); return Task.CompletedTask; });
        Button(buttons, "检查环境", async () => MessageBox.Show(JsonSerializer.Serialize(await Request(new("environment")), Product.Json), "环境检查结果"));
        if (Product.IsHost)
        {
            Button(buttons, "停止共享", () => Confirm("停止共享会断开正在使用的锁，之后不会自动开启。确认没有业务操作正在进行？", () => Request(new("disable"))));
            Button(buttons, "恢复共享", () => Request(new("enable")));
            Button(buttons, "强制断开当前使用者", () => Confirm("这会移除对方正在使用的 USB 锁。确认继续？", () => Request(new("release"))));
        }
        else Button(buttons, "断开并清理旧连接", () => Confirm("请先关闭原厂软件的业务操作。确认断开？", () => Request(new("disconnect"))));
        Button(buttons, "导出诊断", async () => { var result = await Request(new("diagnostic")); Process.Start(new ProcessStartInfo("explorer.exe", Path.GetDirectoryName(result.GetProperty("path").GetString()!)!) { UseShellExecute = true }); });
        Button(buttons, "人工确认原厂识别", () => Manual("原厂识别成功"));
        Button(buttons, Product.IsHost ? "人工确认本机恢复" : "人工确认测试签名及验签", () => Manual(Product.IsHost ? "A本机恢复使用成功" : "测试签名及验签成功"));
        panel.Children.Add(new TextBlock { Text = "本机证书指纹", Margin = new Thickness(0, 4, 0, 2) }); own.Padding = new Thickness(4); panel.Children.Add(own);
        panel.Children.Add(new TextBlock { Text = "详细状态", Margin = new Thickness(0, 8, 0, 2) }); panel.Children.Add(output);
        return new Expander { Header = "高级", Content = panel, Margin = new Thickness(0, 18, 0, 0) };
    }
    async Task Run(Func<Task> action)
    {
        if (busy) return; busy = true; message.Text = "正在处理…";
        try { await action(); message.Text = ""; }
        catch (Exception e) { message.Text = e.Message; }
        finally { busy = false; peerKey = ""; await Refresh(); }
    }
    void Button(Panel panel, string text, Func<Task> action)
    {
        var button = new Button { Content = text, Padding = new Thickness(10, 5, 10, 5), Margin = new Thickness(0, 0, 8, 7) }; panel.Children.Add(button);
        button.Click += async (_, _) => await Run(action);
    }
    static async Task<JsonElement> Request(LocalRequest request)
    {
        using var pipe = new NamedPipeClientStream(".", Product.Service, PipeDirection.InOut, PipeOptions.Asynchronous, TokenImpersonationLevel.Impersonation);
        using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(120));
        await pipe.ConnectAsync(3000, timeout.Token);
        byte[] data = Encoding.UTF8.GetBytes(JsonSerializer.Serialize(request, Product.Wire) + "\n"); await pipe.WriteAsync(data, timeout.Token); await pipe.FlushAsync(timeout.Token);
        using var reader = new StreamReader(pipe); string json = await reader.ReadToEndAsync(timeout.Token);
        var response = JsonSerializer.Deserialize<LocalResponse>(json, Product.Json) ?? throw new IOException("本机服务未返回结果");
        if (!response.Ok) throw new IOException(response.Error); return response.Data;
    }
    async Task LoginWithBox()
    {
        var session = await BoxLogin.Handoff() ?? throw new IOException("XT盒子还没登录。请先打开 XT盒子 登录账号，再点这里。");
        await Request(new("login", Value: session.Token, Extra: session.Username));
        BoxLogin.OptIn();
    }
    void Show(string title, string detail, Color color)
    {
        headline.Text = title; hint.Text = detail;
        card.Background = new SolidColorBrush(Color.FromArgb(28, color.R, color.G, color.B)); headline.Foreground = new SolidColorBrush(color);
    }
    static readonly Color Green = Color.FromRgb(22, 128, 61), Blue = Color.FromRgb(37, 99, 235), Amber = Color.FromRgb(180, 83, 9), Red = Color.FromRgb(185, 28, 28);
    async Task Refresh()
    {
        JsonElement r;
        try { r = await Request(new("status")); }
        catch (Exception e)
        {
            Show("后台服务没有运行", "请重新运行安装包，或重启电脑。（" + e.Message + "）", Red);
            account.Text = ""; login.Visibility = logout.Visibility = Visibility.Collapsed; return;
        }
        bool loggedIn = r.GetProperty("loggedIn").GetBoolean();
        if (!loggedIn && !triedBox && !BoxLogin.OptedOut && !busy)
        {
            // First open: borrow the XT Box login silently; a failure just leaves the login button.
            triedBox = true;
            try { var s = await BoxLogin.Handoff(); if (s != null) { await Request(new("login", Value: s.Value.Token, Extra: s.Value.Username)); r = await Request(new("status")); loggedIn = true; } }
            catch (Exception e) { message.Text = "自动登录失败：" + e.Message; }
        }
        account.Text = loggedIn ? "账号：" + r.GetProperty("account").GetString() : "未登录";
        login.Visibility = loggedIn ? Visibility.Collapsed : Visibility.Visible; logout.Visibility = loggedIn ? Visibility.Visible : Visibility.Collapsed;
        own.Text = r.GetProperty("fingerprint").GetString();
        output.Text = JsonSerializer.Serialize(r, Product.Json);
        var list = r.GetProperty("peers").Deserialize<Peer[]>(Product.Json) ?? [];
        string cloudError = r.GetProperty("cloudError").GetString() ?? "";
        var state = r.GetProperty("state");
        if (r.GetProperty("restartNeeded").GetBoolean()) Show("请重启电脑", "USB 共享组件已装好，需要重启 Windows 一次才能用。", Amber);
        else if (!r.GetProperty("dependency").GetBoolean()) Show("USB 共享组件没装好", "打开下面「高级」，点「安装 / 检查 USB 共享组件」。", Amber);
        else if (!loggedIn) Show("请先登录", cloudError.Length > 0 ? cloudError : "两台电脑登录同一个账号就会自动配对。先在 XT盒子 登录，再点上面的「用 XT盒子账号登录」。", Amber);
        else if (Product.IsHost) HostStatus(r, state, list);
        else ClientStatus(state, list);
        if (loggedIn && cloudError.Length > 0) hint.Text += "\n" + cloudError;
        RenderPeers(list, state, loggedIn);
    }
    void HostStatus(JsonElement r, JsonElement state, Peer[] list)
    {
        string phase = state.GetProperty("Phase").GetString() ?? "", auto = r.GetProperty("auto").GetString() ?? "", user = r.GetProperty("inUseName").GetString() ?? "";
        string error = state.GetProperty("Error").GetString() ?? "";
        if (phase is "Attaching" or "Attached") Show("锁正在被「" + (user.Length > 0 ? user : "用户端") + "」使用", "这时本机的原厂软件读不到锁。对方用完点「断开」就会还回来。", Blue);
        else if (phase is "Recovery" or "Faulted" or "Releasing") Show("正在收回锁", error.Length > 0 ? error : "请稍等。", Amber);
        else if (auto.Length > 0) Show(auto.StartsWith("还没有") ? "锁已共享，等待用户端" : auto, auto.StartsWith("还没有") ? auto : "", auto.StartsWith("还没有") || auto.StartsWith("已停止") ? Blue : Amber);
        else Show("锁已共享，等待用户端连接", "保持这台电脑开机、ZeroTier 在线即可，不用做别的操作。", Green);
    }
    void ClientStatus(JsonElement state, Peer[] list)
    {
        string phase = state.GetProperty("Phase").GetString() ?? "", error = state.GetProperty("Error").GetString() ?? "";
        string host = list.FirstOrDefault(p => p.ZtIp == state.GetProperty("Host").GetString())?.Name ?? "服务端";
        if (phase == "Attached") Show("已连上「" + host + "」的锁", "现在可以打开原厂软件签章了。用完请点「断开」，把锁还给别人。", Green);
        else if (phase is "Preparing" or "Attaching") Show("正在连接…", "", Blue);
        else if (phase is "Recovery" or "Releasing") Show("上次的连接没有正常结束", (error.Length > 0 ? error + "\n" : "") + "点下面的「断开」清理后再连。", Amber);
        else if (list.Length == 0) Show("这个账号下还没有锁", "在插锁的电脑上安装「USB锁远程 服务端」并登录同一个账号。", Amber);
        else Show("选一把锁，点「连接」", "连接前请关闭原厂软件。", Blue);
    }
    void RenderPeers(Peer[] list, JsonElement state, bool loggedIn)
    {
        string phase = state.GetProperty("Phase").GetString() ?? "";
        string connected = Product.IsHost ? "" : (state.GetProperty("Request").ValueKind == JsonValueKind.String ? state.GetProperty("Host").GetString() ?? "" : "");
        string key = JsonSerializer.Serialize(list) + phase + connected + loggedIn;
        if (key == peerKey) return; peerKey = key;
        peers.Children.Clear();
        listTitle.Visibility = loggedIn ? Visibility.Visible : Visibility.Collapsed;
        if (!loggedIn) return;
        if (list.Length == 0) { peers.Children.Add(new TextBlock { Text = "（暂无）", Foreground = Brushes.Gray }); return; }
        foreach (var p in list)
        {
            var row = new DockPanel { Margin = new Thickness(0, 0, 0, 6) };
            var border = new Border { Child = row, BorderBrush = Brushes.LightGray, BorderThickness = new Thickness(1), CornerRadius = new CornerRadius(6), Padding = new Thickness(12, 8, 12, 8), Margin = new Thickness(0, 0, 0, 6) };
            string status = !p.Online ? "离线" : Product.IsHost ? "在线" :
                !p.LockPresent ? "在线 · 锁没插" : p.InUseBy.Length > 0 ? "在线 · " + (p.InUseBy == own.Text ? "本机正在使用" : "「" + p.InUseName + "」正在使用") : "在线 · 空闲";
            if (!Product.IsHost)
            {
                bool mine = connected.Length > 0 && connected == p.ZtIp;
                var action = new Button { Content = mine ? "断开" : "连接", Padding = new Thickness(16, 4, 16, 4), MinWidth = 80, IsEnabled = mine || (connected.Length == 0 && p.Online && p.LockPresent && p.InUseBy.Length == 0) };
                DockPanel.SetDock(action, Dock.Right); row.Children.Add(action);
                string pin = p.Fingerprint;
                action.Click += async (_, _) => await Run(mine
                    ? () => Confirm("请先关闭原厂软件的业务操作，再断开。确认断开？", () => Request(new("disconnect")))
                    : () => Request(new("connect", Value: pin)));
            }
            var text = new StackPanel();
            text.Children.Add(new TextBlock { Text = p.Name.Length > 0 ? p.Name : p.ZtIp, FontSize = 15 });
            text.Children.Add(new TextBlock { Text = status + (p.ZtIp.Length > 0 ? " · " + p.ZtIp : ""), Foreground = p.Online ? Brushes.DimGray : Brushes.Gray });
            row.Children.Add(text);
            peers.Children.Add(border);
        }
    }
    async Task Manual(string value) => await Confirm("只有你已经在原厂工具中亲自完成对应测试，才能记录：" + value + "。确认记录？", async () => { await Request(new("manual", Value: value)); });
    static async Task Confirm(string text, Func<Task> operation) { if (MessageBox.Show(text, "确认操作", MessageBoxButton.YesNo, MessageBoxImage.Question) == MessageBoxResult.Yes) await operation(); }
    static void Elevated(string argument) { var start = new ProcessStartInfo(Environment.ProcessPath!) { UseShellExecute = true, Verb = "runas" }; start.ArgumentList.Add(argument); Process.Start(start); }
}
