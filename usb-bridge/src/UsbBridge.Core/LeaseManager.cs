namespace UsbBridge.Core;

public sealed class LeaseManager(IUsbHost usb, IDataFence fence, IStateStore store, Func<string> selected,
    Func<bool> enabled, Func<string> clientIp, Func<DateTimeOffset>? clock = null)
{
    readonly SemaphoreSlim gate = new(1, 1);
    HostState state = store.Read();
    DateTimeOffset Now => (clock ?? (() => DateTimeOffset.UtcNow))();
    public HostState Snapshot => state;
    void Save(HostState next) { store.Write(next); state = next; }
    UsbDevice? Find(IReadOnlyList<UsbDevice> devices, string id) => devices.SingleOrDefault(d => d.InstanceId == id);
    public async Task RecoverStartup()
    {
        await gate.WaitAsync();
        try
        {
            var device = Find(await usb.List(), selected());
            if (state.Lease != null || device?.Shared == true || device?.ClientIPAddress != null)
            {
                Save(state with { Phase = Phase.Recovery, Error = "服务重启：正在确认并清理旧 USB 会话" });
                // Only a persisted project lease authorizes recovery of an existing export.
                if (state.Lease != null) await ReleaseCore();
                else Save(state with { Phase = Phase.Faulted, Error = "设备已被外部程序共享；请人工解除共享后刷新，未接管" });
            }
            else Save(state with { Phase = device?.BusId == null ? Phase.Missing : Phase.Idle, Error = "" });
        }
        finally { gate.Release(); }
    }
    public async Task<HostState> Acquire(string owner, string request)
    {
        if (!Guid.TryParse(request, out _)) throw new BridgeError(400, "请求 ID 必须为 GUID");
        await gate.WaitAsync();
        try
        {
            if (state.Lease is { } old)
            {
                if (old.Owner == owner && old.RequestId == request && state.Phase is Phase.Attaching or Phase.Attached) return state;
                throw new BridgeError(409, "设备忙碌或正在恢复，旧会话尚未确认结束");
            }
            if (state.LastOwner == owner && state.LastRequest == request) throw new BridgeError(409, "该请求已结束，请发起新的连接");
            if (!enabled()) throw new BridgeError(409, "A 尚未启用共享");
            if (state.Phase is Phase.Faulted or Phase.Recovery) throw new BridgeError(409, state.Error);
            var all = await usb.List();
            var d = Find(all, selected());
            if (d?.BusId == null || !d.Target) { Save(state with { Phase = Phase.Missing }); throw new BridgeError(503, "指定锁不在位，或 USB 身份已变化，请在 A 重新选择"); }
            if (all.Any(x => x.Shared || x.ClientIPAddress != null)) throw new BridgeError(409, "发现已有 USB 共享；测试版不接管或影响其他共享设备");
            var lease = new Lease(Guid.NewGuid().ToString(), request, owner, d.InstanceId, d.BusId, Now, Now);
            Save(new(Phase.Preparing, lease, "", state.LastRequest, state.LastOwner));
            try
            {
                await fence.Permit(); // Access restrictions must exist before bind.
                await usb.Bind(d.BusId);
                var actual = Find(await usb.List(), d.InstanceId);
                if (actual?.Shared != true) throw new IOException("共享命令返回后未确认设备共享，不能判定成功");
                Save(state with { Phase = Phase.Attaching });
                return state;
            }
            catch (Exception e)
            {
                Save(state with { Phase = Phase.Recovery, Error = "导出失败：" + e.Message });
                try { await ReleaseCore(); } catch { /* ReleaseCore persists Faulted. */ }
                throw new BridgeError(503, "导出失败，请在 A 查看状态；不得开始业务操作");
            }
        }
        finally { gate.Release(); }
    }
    public async Task<HostState> Heartbeat(string owner, string id)
    {
        await gate.WaitAsync();
        try
        {
            CheckOwner(owner, id);
            if (state.Phase is not (Phase.Attaching or Phase.Attached)) throw new BridgeError(409, "会话正在释放或恢复");
            Save(state with { Lease = state.Lease! with { Heartbeat = Now } });
            return state;
        }
        finally { gate.Release(); }
    }
    void CheckOwner(string owner, string id)
    {
        if (state.Lease?.Owner != owner || state.Lease.Id != id) throw new BridgeError(403, "该会话不属于当前证书");
    }
    public async Task Release(string owner, string id)
    {
        await gate.WaitAsync();
        try
        {
            if (state.Lease == null) return;
            CheckOwner(owner, id);
            await ReleaseCore();
        }
        finally { gate.Release(); }
    }
    public async Task AdminRelease()
    {
        await gate.WaitAsync();
        try { await ReleaseCore(); }
        finally { gate.Release(); }
    }
    async Task ReleaseCore()
    {
        var lease = state.Lease;
        Save(state with { Phase = Phase.Releasing });
        try
        {
            if (lease == null)
            {
                var existing = Find(await usb.List(), selected());
                if (existing?.Shared == true || existing?.ClientIPAddress != null) throw new IOException("没有本项目持久会话，拒绝解除外部共享");
                Save(state with { Phase = existing?.BusId == null ? Phase.Missing : Phase.Idle, Error = "" });
                return; // No owned session: do not create rules that could affect another USB/IP user.
            }
            // Do not remove a fence if an operation fails. An old session stays occupied.
            await fence.Deny();
            var all = await usb.List();
            var id = lease?.InstanceId ?? selected();
            var d = Find(all, id);
            if (lease == null && d?.Shared == true) throw new IOException("没有本项目持久会话，拒绝解除外部共享");
            if (d != null && (d.Shared || d.ClientIPAddress != null)) await usb.Unbind(d);
            d = Find(await usb.List(), id);
            if (d?.Shared == true || d?.ClientIPAddress != null) throw new IOException("实际 USB 会话尚未结束");
            Save(new(d?.BusId == null ? Phase.Missing : Phase.Idle, null, "", lease?.RequestId ?? state.LastRequest, lease?.Owner ?? state.LastOwner));
        }
        catch (Exception e)
        {
            Save(state with { Phase = Phase.Faulted, Error = "释放未确认：" + e.Message });
            throw new BridgeError(503, state.Error);
        }
    }
    public async Task Tick()
    {
        await gate.WaitAsync();
        try
        {
            if (state.Lease is not { } lease) return;
            var d = Find(await usb.List(), lease.InstanceId);
            bool wrongPeer = d?.ClientIPAddress != null && d.ClientIPAddress != clientIp();
            bool timeout = Now - lease.Heartbeat > TimeSpan.FromSeconds(20) ||
                (state.Phase == Phase.Attaching && Now - lease.Created > TimeSpan.FromSeconds(30));
            if (d?.BusId == null || wrongPeer || timeout)
            {
                Save(state with { Phase = Phase.Recovery, Error = wrongPeer ? "USB 数据连接来源异常" : "连接超时或设备拔出，正在确认释放" });
                await ReleaseCore();
            }
            else if (d.ClientIPAddress == clientIp() && state.Phase == Phase.Attaching) Save(state with { Phase = Phase.Attached });
        }
        finally { gate.Release(); }
    }
}
