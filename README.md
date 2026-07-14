# dnsproxy-unlock

基于 AdGuard dnsproxy 的 DNS 分流解锁管理工具。项目使用 Go 实现核心管理程序，支持一键安装、分级中文菜单、完整命令行、在线 Clash 规则转换、systemd 服务、系统 DNS 安全接管、自动更新和失败回滚。

> 本项目不提供解锁 DNS。实际效果取决于你配置的 DNS / DoH 服务商。

## 一键安装

```bash
curl -fsSL https://raw.githubusercontent.com/pjy02/dnsproxy-unlock/main/install.sh | sudo bash
```

安装指定版本：

```bash
curl -fsSL https://raw.githubusercontent.com/pjy02/dnsproxy-unlock/main/install.sh \
  | sudo bash -s -- --version v2.0.0
```

只安装程序、不立即进入配置向导：

```bash
curl -fsSL https://raw.githubusercontent.com/pjy02/dnsproxy-unlock/main/install.sh \
  | sudo bash -s -- --no-setup
```

没有 `curl` 时也可以使用：

```bash
wget -qO- https://raw.githubusercontent.com/pjy02/dnsproxy-unlock/main/install.sh | sudo bash
```

安装完成后运行：

```bash
sudo dns
# 完整命令仍然可用
sudo dnsproxy-unlock
```

安装器会安全创建 `/usr/local/bin/dns` 快捷命令；如果该路径已经属于其他程序，则不会覆盖，并提示继续使用 `dnsproxy-unlock`。

## 系统要求

- Linux
- systemd
- root 权限
- `curl` 或 `wget`、`tar` 和 SHA256 工具
- amd64、arm64、386、armv6 或 armv7

程序本身是静态单文件，不需要在服务器安装 Go、Python 或 Node.js。

## 主要功能

- 自动安装、更新和回滚 AdGuard dnsproxy
- GitHub Release SHA256 校验
- 美观的分级中文管理菜单
- 同一能力同时提供交互菜单和非交互 CLI
- 普通默认 DNS 与 Bootstrap DNS 独立配置
- 自定义 DoH、DoT、DoQ、H3、DNS Stamp、TCP、UDP 上游
- AKile DNS 和 GaiDNS 候选配置与测速
- YouTube、Netflix、Disney、TikTok、Telegram、OpenAI、Claude、Gemini、Spotify、Bahamut 内置规则
- 自定义 Clash 规则源
- 自定义分组可按名称自动推导 blackmatrix7 规则 URL
- 转换 `DOMAIN` 和 `DOMAIN-SUFFIX`
- 支持带引号的 YAML rule-provider 行
- 记录忽略规则和冲突域名
- 每个规则分组独立保存 last-known-good 缓存
- 部分规则源失败时沿用该分组旧缓存
- 空规则不会覆盖当前有效规则
- systemd 服务和自动更新 timer
- dnsproxy 启动和解析健康检查
- 健康检查成功后才允许接管系统 DNS
- `/etc/resolv.conf` 普通文件和符号链接备份/恢复
- 首次原始 DNS 备份不可被普通历史快照覆盖
- systemd-resolved 停用状态记录与恢复
- 接管失败自动恢复原始系统 DNS
- 旧版 `/opt/dnsproxy` 配置自动迁移
- 保留旧版 Bash 菜单作为兼容入口

## 菜单结构

```text
 1) 快速开始 / 一键配置
 2) DNS 服务管理
 3) 解锁上游管理
 4) 在线规则管理
 5) 系统 DNS 管理
 6) 自动更新与计划任务
 7) 测试、诊断与日志
 8) 备份与恢复
 9) 高级设置
10) 程序更新与卸载
 0) 退出
```

快速开始按照以下顺序执行：

```text
安装 dnsproxy
  → 配置解锁上游
  → 多选规则分组
  → 下载并转换规则
  → 安装 systemd 服务
  → 启动并测试 dnsproxy
  → 健康检查通过
  → 备份系统 DNS
  → 接管 /etc/resolv.conf
  → 二次解析验证
```

任何关键步骤失败都会停止后续操作，不会把系统 DNS 指向不可用的 dnsproxy。

## 常用命令

```bash
# 状态和诊断
sudo dnsproxy-unlock status
sudo dnsproxy-unlock status --json
sudo dnsproxy-unlock doctor

# 一键应用
sudo dnsproxy-unlock apply
sudo dnsproxy-unlock apply --no-takeover

# dnsproxy 二进制
sudo dnsproxy-unlock dnsproxy install
sudo dnsproxy-unlock dnsproxy update
sudo dnsproxy-unlock dnsproxy version
sudo dnsproxy-unlock dnsproxy rollback

# 规则
sudo dnsproxy-unlock rules list
sudo dnsproxy-unlock rules update
sudo dnsproxy-unlock rules add-builtin my-upstream YouTube Netflix OpenAI
sudo dnsproxy-unlock rules add MyGroup https://example.com/rules.list my-upstream
sudo dnsproxy-unlock rules add Netflix my-upstream  # 自动推导 URL
sudo dnsproxy-unlock rules preview
sudo dnsproxy-unlock rules ignored
sudo dnsproxy-unlock rules conflicts

# 上游
sudo dnsproxy-unlock upstream list
sudo dnsproxy-unlock upstream add my-upstream https://dns.example/doh custom
sudo dnsproxy-unlock upstream test https://dns.example/doh

# 服务
sudo dnsproxy-unlock service install
sudo dnsproxy-unlock service start
sudo dnsproxy-unlock service restart
sudo dnsproxy-unlock service logs --follow

# 系统 DNS
sudo dnsproxy-unlock dns show
sudo dnsproxy-unlock dns backup
sudo dnsproxy-unlock dns takeover
sudo dnsproxy-unlock dns restore
sudo dnsproxy-unlock dns fallback

# 自动更新
sudo dnsproxy-unlock timer enable
sudo dnsproxy-unlock timer status
sudo dnsproxy-unlock timer disable
```

## 配置与数据目录

```text
/etc/dnsproxy-unlock/config.json
/var/lib/dnsproxy-unlock/upstream.txt
/var/lib/dnsproxy-unlock/ignored-rules.log
/var/lib/dnsproxy-unlock/rule-conflicts.log
/var/lib/dnsproxy-unlock/rules/groups/
/var/lib/dnsproxy-unlock/backups/resolv.conf/
/usr/local/bin/dnsproxy-unlock
/usr/local/bin/dns -> /usr/local/bin/dnsproxy-unlock
/usr/local/libexec/dnsproxy/dnsproxy
/usr/local/libexec/dnsproxy-unlock/legacy.sh
```

主配置权限为 `0600`，避免包含用户专属地址的 DoH 上游被其他本机用户读取。

## 旧版迁移

首次运行时，如果发现以下旧版文件，会自动导入：

```text
/opt/dnsproxy/config.env
/opt/dnsproxy/rule-sources.conf
```

也可以手动执行：

```bash
sudo dnsproxy-unlock migrate
```

迁移不会删除旧版目录。Release 压缩包仍包含原来的 `dnsproxy-unlock.sh`，安装器会将它保存为兼容入口。

## 规则更新安全策略

每个规则分组会单独缓存转换结果：

1. 新规则下载并产生至少一条有效域名规则后，才更新该分组缓存。
2. 某个源下载失败时，沿用该源上一次成功的缓存。
3. 首次更新失败且没有缓存时，整个更新失败，不覆盖正式规则。
4. 候选文件规则数为零时，拒绝覆盖正式规则。
5. 相同域名指向不同上游时，按规则源优先级保留第一条，并写入冲突日志。

## 自动更新

```bash
sudo dnsproxy-unlock timer enable
```

默认每天 04:30 执行，并加入最多 10 分钟随机延迟。配置位于：

```text
/etc/dnsproxy-unlock/config.json
```

## GitHub Actions 与 Releases

项目包含两条工作流：

- `CI`：格式、单元测试、race test、vet、Bash 检查和五种架构交叉编译。
- `Release`：在 GitHub Actions 页面手动输入版本号后，使用 GoReleaser 构建并发布到 GitHub Releases。

发布步骤：

1. 打开仓库的 `Actions` 页面。
2. 在左侧选择 `Release`。
3. 点击 `Run workflow`。
4. 输入版本号，例如 `v2.0.0` 或 `2.0.0`。
5. 点击绿色的 `Run workflow` 按钮。

工作流会校验版本号，在默认分支当前提交上创建对应标签，然后完成测试、跨架构编译和 Release 发布。带 `-rc.1`、`-beta.1` 等后缀的版本会自动标记为预发布。

也可以使用 GitHub CLI 手动触发：

```bash
gh workflow run release.yml --ref main -f version=v2.0.0
```

Release 会包含多架构 tar.gz、`checksums.txt`、SBOM、安装脚本和 GitHub Artifact Attestation。

## 本地开发

```bash
go test ./...
go vet ./...
go build ./cmd/dnsproxy-unlock
```

使用临时根目录进行无特权测试：

```bash
DNSPROXY_UNLOCK_ROOT=/tmp/dnsproxy-unlock-test go run ./cmd/dnsproxy-unlock status
```

## 注意事项

- DNS 解锁不等于代理或 VPN，不能绕过所有地区、账户、IP、DRM 或网络限制。
- 不建议将 53 端口直接开放到公网。
- 自定义 DNS 服务商可以看到查询内容并影响解析结果，请确认来源可信。
- Docker 容器中的 `127.0.0.1` 与宿主机不同，需要额外配置容器 DNS。
- 修改系统 DNS 前建议先运行 `sudo dnsproxy-unlock doctor`。

## 免责声明

本项目仅用于自用 DNS 分流和网络解析配置。请遵守所在地法律法规和所使用服务的条款。
