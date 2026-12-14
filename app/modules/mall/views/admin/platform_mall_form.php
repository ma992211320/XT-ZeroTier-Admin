<?php
$isEdit = !empty($product);
$adminTitle = ($isEdit ? '编辑' : '添加') . '平台商品';
$adminPageHeading = $adminTitle;
include APP_DIR . '/modules/admin/views/admin/layout_start.php';
$action = $isEdit ? '/admin/platform-mall/edit/post' : '/admin/platform-mall/add/post';
?>

<div class="admin-card" style="max-width: 720px;">
    <h2><?php echo $isEdit ? '编辑商品' : '添加商品'; ?></h2>

    <form action="<?php echo $action; ?>" method="post">
        <input type="hidden" name="csrf_token" value="<?php echo $csrfToken; ?>">
        <?php if ($isEdit): ?>
            <input type="hidden" name="id" value="<?php echo (int) $product['id']; ?>">
        <?php endif; ?>

        <div class="form-group">
            <label for="product_type">商品类型</label>
            <select name="product_type" id="product_type" class="form-control" required>
                <option value="network" <?php echo ($product['product_type'] ?? '') === 'network' ? 'selected' : ''; ?>>网络（官方发布，所有用户可买，含开通与续费）</option>
                <option value="node" <?php echo ($product['product_type'] ?? '') === 'node' ? 'selected' : ''; ?>>节点授权（官方发布，所有用户可买）</option>
                <option value="storaged" <?php echo ($product['product_type'] ?? '') === 'storaged' ? 'selected' : ''; ?>>储存端使用权（官方发布，登录储存端后激活本机）</option>
                <option value="exit_traffic" <?php echo ($product['product_type'] ?? '') === 'exit_traffic' ? 'selected' : ''; ?>>出口流量（官方发布，XT组网助手走服务器出口用，按账号每月额度）</option>
                <option value="print_share" <?php echo ($product['product_type'] ?? '') === 'print_share' ? 'selected' : ''; ?>>收费打印共享端使用权（官方发布，XT远程打印收费版开启收款共享用；Ultra 会员不用买）</option>
            </select>
            <p class="help-text">官方网络：付款后按所选授权档位自动建网、配 IP 池与路由。官方节点：只能绑定管理员已开通的网络。储存端使用权：不建网，新版储存端登录激活后由服务自动对码。出口流量：按档位设每月流量和价格，有效期内每月 1 号重新计算，同时买多份额度相加；只管服务器出口，用户自己的路由器出口不计费。子管理员节点请走用户端「节点定价」。</p>
        </div>

        <div class="form-group">
            <label for="name">商品名称</label>
            <input type="text" id="name" name="name" class="form-control" required value="<?php echo htmlspecialchars($product['name'] ?? ''); ?>">
        </div>

        <div class="form-group">
            <label for="description">描述</label>
            <textarea id="description" name="description" class="form-control" rows="3"><?php echo htmlspecialchars($product['description'] ?? ''); ?></textarea>
        </div>

        <div class="form-group" id="price_field">
            <label for="price">价格（元）</label>
            <input type="number" step="0.01" min="0.01" id="price" name="price" class="form-control" value="<?php echo htmlspecialchars($product['price'] ?? ''); ?>">
        </div>

        <div class="form-group" id="tiers_field">
            <label id="tiers_label">授权档位（购买时选择最大授权数）</label>
            <p class="help-text" id="tiers_help">例如 50 个授权多少钱、100 个授权多少钱。授权 ≤254 时 IP 池 254 个；超过 254 时池子 = 授权数 × 2。</p>
            <div id="tier-rows">
                <?php
                $tierRows = !empty($tiers) ? $tiers : [['seats' => 50, 'price' => '']];
                foreach ($tierRows as $tier):
                ?>
                <div class="tier-row" style="display:flex;gap:8px;margin-bottom:8px;flex-wrap:wrap;align-items:center;">
                    <input type="number" name="tier_seats[]" class="form-control" min="1" placeholder="<?php echo ($product['product_type'] ?? '') === 'exit_traffic' ? '每月流量（GB）' : '授权数'; ?>" style="max-width:160px;" value="<?php echo (int) $tier['seats']; ?>">
                    <input type="number" name="tier_prices[]" class="form-control" step="0.01" min="0.01" placeholder="价格（元）" style="max-width:160px;" value="<?php echo $tier['price'] === '' ? '' : htmlspecialchars((string) $tier['price']); ?>">
                    <button type="button" class="btn btn-outline tier-remove">删除</button>
                </div>
                <?php endforeach; ?>
            </div>
            <button type="button" class="btn btn-outline" id="tier-add">增加一档</button>
        </div>

        <div class="form-group">
            <label for="duration_days">有效时长（天）</label>
            <input type="number" min="1" id="duration_days" name="duration_days" class="form-control" required value="<?php echo (int) ($product['duration_days'] ?? 30); ?>">
        </div>

        <div class="form-group" id="server_field">
            <label for="server_id">创建网络的服务器</label>
            <select name="server_id" id="server_id" class="form-control">
                <option value="">请选择服务器</option>
                <?php foreach ($servers as $server): ?>
                    <option value="<?php echo (int) $server['id']; ?>" <?php echo (int) ($product['server_id'] ?? 0) === (int) $server['id'] ? 'selected' : ''; ?>>
                        <?php echo htmlspecialchars($server['name'] . ' (' . $server['ip'] . ':' . $server['port'] . ')'); ?>
                    </option>
                <?php endforeach; ?>
            </select>
        </div>

        <div class="form-group" id="network_field">
            <label for="network_id">节点授权目标网络</label>
            <select name="network_id" id="network_id" class="form-control">
                <option value="">请选择网络</option>
                <?php foreach ($networks as $network): ?>
                    <option value="<?php echo (int) $network['id']; ?>" <?php echo (int) ($product['network_id'] ?? 0) === (int) $network['id'] ? 'selected' : ''; ?>>
                        <?php echo htmlspecialchars($network['name'] . ' (' . $network['network_id'] . ')'); ?>
                    </option>
                <?php endforeach; ?>
            </select>
        </div>

        <div class="form-group">
            <label for="sort_order">排序（越小越靠前）</label>
            <input type="number" id="sort_order" name="sort_order" class="form-control" value="<?php echo (int) ($product['sort_order'] ?? 0); ?>">
        </div>

        <div class="form-group">
            <label><input type="checkbox" name="is_active" value="1" <?php echo !isset($product['is_active']) || $product['is_active'] ? 'checked' : ''; ?>> 上架销售</label>
        </div>

        <div class="form-actions">
            <button type="submit" class="btn btn-primary">保存</button>
            <a href="/admin/platform-mall" class="btn btn-outline">返回</a>
        </div>
    </form>
</div>

<?php
$adminExtraScripts = <<<'HTML'
<script>
(function () {
    var typeEl = document.getElementById('product_type');
    var serverField = document.getElementById('server_field');
    var networkField = document.getElementById('network_field');
    var priceField = document.getElementById('price_field');
    var tiersField = document.getElementById('tiers_field');
    var priceInput = document.getElementById('price');
    var tierWord = function () { return typeEl.value === 'exit_traffic' ? '每月流量（GB）' : '授权数'; };
    function toggleFields() {
        var type = typeEl.value;
        var isNet = type === 'network';
        var hasTiers = isNet || type === 'exit_traffic';
        serverField.style.display = isNet ? 'block' : 'none';
        networkField.style.display = type === 'node' ? 'block' : 'none';
        priceField.style.display = hasTiers ? 'none' : 'block';
        tiersField.style.display = hasTiers ? 'block' : 'none';
        priceInput.required = !hasTiers;
        // 出口流量的档位是「每月多少 GB 卖多少钱」
        document.getElementById('tiers_label').textContent = isNet ? '授权档位（购买时选择最大授权数）' : '流量档位（购买时选择每月流量）';
        document.getElementById('tiers_help').textContent = isNet
            ? '例如 50 个授权多少钱、100 个授权多少钱。授权 ≤254 时 IP 池 254 个；超过 254 时池子 = 授权数 × 2。'
            : '例如每月 50 GB 多少钱、每月 200 GB 多少钱。上传和下载都算，有效期见下方「有效时长」。';
        document.querySelectorAll('#tier-rows input[name="tier_seats[]"]').forEach(function (el) { el.placeholder = tierWord(); });
    }
    typeEl.addEventListener('change', toggleFields);
    toggleFields();

    document.getElementById('tier-add').addEventListener('click', function () {
        var wrap = document.getElementById('tier-rows');
        var row = document.createElement('div');
        row.className = 'tier-row';
        row.style.cssText = 'display:flex;gap:8px;margin-bottom:8px;flex-wrap:wrap;align-items:center;';
        row.innerHTML = '<input type="number" name="tier_seats[]" class="form-control" min="1" placeholder="' + tierWord() + '" style="max-width:160px;">'
            + '<input type="number" name="tier_prices[]" class="form-control" step="0.01" min="0.01" placeholder="价格（元）" style="max-width:160px;">'
            + '<button type="button" class="btn btn-outline tier-remove">删除</button>';
        wrap.appendChild(row);
    });
    document.getElementById('tier-rows').addEventListener('click', function (e) {
        if (!e.target.classList.contains('tier-remove')) return;
        var rows = document.querySelectorAll('#tier-rows .tier-row');
        if (rows.length <= 1) return;
        e.target.closest('.tier-row').remove();
    });
})();
</script>
HTML;
include APP_DIR . '/modules/admin/views/admin/layout_end.php';
?>
