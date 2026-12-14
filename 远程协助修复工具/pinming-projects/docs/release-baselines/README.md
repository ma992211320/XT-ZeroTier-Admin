# 项目管理双端测试版构建基线

截至 2026-12-03，项目管理的两个测试端分别发布。下表中的 SHA-256 来自测试渠道的 Windows 安装包。

| 组件 | 发布版本 | 安装包字节数 | 已发布安装包 SHA-256 |
| --- | --- | ---: | --- |
| 储存端 | CS1.0.49 | 9297707 | `eca47989978d9702e1a89389819ed082bbf0c32fcedfb23496f57f1cd0bcfa6f` |
| 用户端 | CS1.0.51 | 9480896 | `f06f1969d84bf9a278dbc21c83cd5b7e6ce6bdbcec3608ae3734bd2db9d23eaa` |

主干的 `cmd/storaged` 和 `cmd/client` 分别对应表中版本。两次发布使用的部分共享库不同。每份补丁把主干共享库还原到相应版本实际编译时的内容。随附校验清单记录该端用到的项目内 Go 源文件、界面资源、模块声明、图标以及安装脚本。出库时已将示例名称和地址改为演示数据，输入清单按仓库内脱敏版本计算。

两份原始源码归档清单的 SHA-256 分别为储存端 `387d2be52b364deb1ff309cc71fee6a4a5b108c9fa0550eb70b05ab069cec844`、用户端 `e9c299d2ee1189e386e8439141083898e2c4cc4d2fcbe084048813c0a7bce800`。

## 复建一个端

在仓库根目录选择这份说明所在的提交。以下命令使用 Bash、GNU patch、sha256sum、Go 1.25.0 和 go-winres v0.3.3。示例构建储存端。构建用户端时，在独立的临时目录执行同一流程，将开头两行变量替换成 `target=client`、`version=CS1.0.51`。

```bash
target=storaged
version=CS1.0.49
project='远程协助修复工具/pinming-projects'
scratch=$(mktemp -d)
set -euo pipefail
git archive HEAD -- "$project" | tar -x -C "$scratch"
cd "$scratch/$project"
patch --batch -p1 < "docs/release-baselines/$target-$version.patch"
sha256sum --quiet --check "docs/release-baselines/$target-$version.sha256"

case "$target" in
    storaged) product=Storage ;;
    client) product=Client ;;
esac
(cd "cmd/$target" && go-winres make --product-version "$version" --file-version "${version#CS}.0")
mkdir -p bin
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags desktop,production \
    -ldflags="-w -s -H windowsgui -X main.AppVersion=$version" \
    -o "bin/PinmingProjects${product}.exe" "./cmd/$target"
```

## 安装器

在同一临时目录准备 Inno Setup 6 和微软 WebView2 Evergreen 引导程序。历史构建使用的引导程序路径为 `installer/redist/MicrosoftEdgeWebview2Setup.exe`，SHA-256 为 `94314d8b20c8a370df81c5cc3d8d7a3e23fe5de14ef5e988229ff3208e449146`。引导程序由构建环境单独提供。

储存端使用 `installer/storage-setup.iss`，用户端使用 `installer/client-setup.iss`。向 ISCC 传入 `/DMyAppVersion=CS1.0.49` 和 `/DMyFileVersion=1.0.49.0`，用户端相应使用 `CS1.0.51` 与 `1.0.51.0`。产物位于 `installer/Output`。源码校验与安装包校验分别进行，后者还取决于构建工具和签名等条件。
