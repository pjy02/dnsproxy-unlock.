# Architecture

```text
install.sh
  └─ GitHub Releases / checksums.txt
      └─ dnsproxy-unlock
          ├─ config Store + legacy migration
          ├─ upstream validation and tests
          ├─ rule download / conversion / LKG cache
          ├─ dnsproxy binary installer
          ├─ systemd service and timer
          ├─ resolv.conf backup / takeover / restore
          ├─ health checks and apply transaction
          ├─ CLI
          └─ interactive UI
```

## Trust boundaries

- `dnsproxy-unlock` Release 必须通过 `checksums.txt` 校验。
- AdGuard dnsproxy 发布资产使用 GitHub API 提供的 SHA256 digest 校验。
- 在线规则只作为数据解析，不会作为 shell 内容执行。
- 配置、生成规则、忽略日志和备份使用 `0600`。

## Apply transaction

`apply` 在修改系统 DNS 前完成规则更新、服务安装、启动和 DNS 查询健康检查。规则更新或健康检查失败时恢复旧规则；若已接管 DNS 且服务无法恢复，则退回原始 DNS。接管系统 DNS 后使用系统解析器再次验证，失败则恢复本次接管前的快照。

## Rule cache

每个启用分组有独立 `.rules` 和 `.ignored` 缓存。正式 `upstream.txt` 只从本次成功结果或 last-known-good 缓存组合生成，因此单个远端源故障不会删除该分组旧规则。
