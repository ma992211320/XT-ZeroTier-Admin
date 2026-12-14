# 项目管理双端测试版构建基线

每个版本的源码清单、差异补丁和安装包摘要独立保存。2026-12-07 的发布记录中，储存端测试版为 CS1.0.59，用户端测试版为 CS1.0.51。正式渠道的储存端为 1.0.81，用户端为 1.0.79。

| 组件 | 发布版本 | 安装包字节数 | 已发布安装包 SHA-256 |
| --- | --- | ---: | --- |
| 储存端 | CS1.0.59 | 9368443 | `2365bd31514d7bda9b7b663a623d632637f4b2fe57e809b47c8657b68043b6f1` |
| 储存端 | CS1.0.49 | 9297707 | `eca47989978d9702e1a89389819ed082bbf0c32fcedfb23496f57f1cd0bcfa6f` |
| 用户端 | CS1.0.51 | 9480896 | `f06f1969d84bf9a278dbc21c83cd5b7e6ce6bdbcec3608ae3734bd2db9d23eaa` |

储存端 CS1.0.59 支持查看项目及扫描文件的同步进度和数量，并改进了项目镜像同步和扫描后台调度。源码主干同时保留用户端使用的共享库。以下补丁将共享库调整为目标端构建时的版本。清单记录该端的 Go 源文件、内嵌界面、模块声明、图标和安装脚本，演示数据和示例地址均按仓库内版本校验。

## 复建一个端

在仓库根目录设置目标，使用 Bash、GNU patch、sha256sum、Go 1.25.0 和 go-winres v0.3.3。示例构建储存端 CS1.0.59。要复建旧储存端，将版本改为 CS1.0.49。要复建用户端，将目标改为 client、版本改为 CS1.0.51。

```bash
set -euo pipefail
target=storaged
version=CS1.0.59
project='远程协助修复工具/pinming-projects'
case "$target-$version" in
    storaged-CS1.0.59)
        rev=$(git log -1 --diff-filter=A --format=%H HEAD -- "$project/docs/release-baselines/storaged-CS1.0.59.sha256")
        product=Storage ;;
    storaged-CS1.0.49)
        rev=b4b45df3ac6a9d4fc9e5c9324342b2feba09ab9c
        product=Storage ;;
    client-CS1.0.51)
        rev=b4b45df3ac6a9d4fc9e5c9324342b2feba09ab9c
        product=Client ;;
    *) exit 1 ;;
esac
test -n "$rev"
scratch=$(mktemp -d)
git archive "$rev" -- "$project" | tar -x -C "$scratch"
cd "$scratch/$project"
patch --batch -p1 < "docs/release-baselines/$target-$version.patch"
sha256sum --quiet --check "docs/release-baselines/$target-$version.sha256"

(
    cd "cmd/$target"
    if [ "$target-$version" = storaged-CS1.0.59 ]; then
        go-winres make
    else
        go-winres make --product-version "$version" --file-version "${version#CS}.0"
    fi
)
mkdir -p bin
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags desktop,production \
    -ldflags="-w -s -H windowsgui -X main.AppVersion=$version" \
    -o "bin/PinmingProjects${product}.exe" "./cmd/$target"
```

## 安装器

在同一临时目录准备 Inno Setup 6 和微软 WebView2 Evergreen 引导程序。历史构建使用的引导程序路径为 `installer/redist/MicrosoftEdgeWebview2Setup.exe`，SHA-256 为 `94314d8b20c8a370df81c5cc3d8d7a3e23fe5de14ef5e988229ff3208e449146`。引导程序由构建环境单独提供。

储存端使用 `installer/storage-setup.iss`，用户端使用 `installer/client-setup.iss`。向 ISCC 传入对应的产品版本和文件版本。例如 CS1.0.59 使用 `/DMyAppVersion=CS1.0.59` 和 `/DMyFileVersion=1.0.59.0`。产物位于 `installer/Output`。源码校验与安装包校验分别进行，后者还取决于构建工具和签名等条件。
