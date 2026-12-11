# domain-list-community（分支）

简体中文 | [English](README.md)

本仓库是
[`v2fly/domain-list-community`](https://github.com/v2fly/domain-list-community)
的精简重新打包分支。它不维护自有域名数据，而是直接从上游源码树（`data/` 目录）
重建一个精简的 `dlc.dat`，恰好包含
[`yagh779/sing-geosite`](https://github.com/yagh779/sing-geosite)
中两个 sing-box 规则集所需的数据：

| 条目 | 内容 | 供给标签 |
| --- | --- | --- |
| `cn` | 在解析 `cn` 闭包时忽略 include 的排除属性（`@-attr`），仅保留带 `@!cn` 属性的域名 | `cn@!cn` |
| `geolocation-!cn` | 上游 `geolocation-!cn`，仅保留带 `@cn` 属性的域名 | `geolocation-!cn@cn` |

仅发布 `dlc.dat` 与 `dlc.dat.sha256sum`，均位于 `release` 分支。

## 两条标签为何如此生成

`geolocation-!cn@cn` 采用上游 `geolocation-!cn` 的正常解析结果，与上游 v2fly
构建的输出一致。

`cn@!cn` 需要不同的解析方式：上游用诸如 `include:airchina @-!cn`、
`include:icbc @-!cn` 的排除属性，把仅有海外接入点的服务从 `geolocation-cn`
中排除。若在解析 `cn` 闭包时**忽略**这些排除属性，就能保留所有带 `@!cn`
属性的域名，这正是 sing-box 构建 `cn@!cn` 所需的集合。该行为由 `internal/dlc`
的 `IgnoreBanAttrs` 选项实现。

## 数据源

- 两条标签均来源于
  [`v2fly/domain-list-community`](https://github.com/v2fly/domain-list-community)
  的源码树（其 `data/` 目录），不使用任何第三方预编译 `dlc.dat`。
- 解析器与 include 解析逻辑为上游构建程序的移植版本，位于
  [`internal/dlc`](internal/dlc/dlc.go)。

## 构建流水线

`Build dlc.dat` 工作流（[.github/workflows/build.yml](.github/workflows/build.yml)）
在每日定时（UTC `30 20 * * *`）以及手动触发时运行：

1. 下载上游源码树的全新快照（tarball）。
2. 用 `cmd/build` 从 `.work/v2fly-src/data` 构建候选 `dlc.dat`。
3. 为每个目标标签（`cn@!cn`、`geolocation-!cn@cn`）计算稳定的指纹，并与 `sync-state.json` 对比。
4. 当两个指纹均未变化时停止发布（手动强制重建除外）。
5. 将精简的 `dlc.dat` 连同校验和推送到 `release` 分支。
6. 将更新后的 `sync-state.json` 提交回 `master`。

`sync-state.json` 以标签名为键保存两个指纹：

```json
{
  "cn@!cn": "<sha256>",
  "geolocation-!cn@cn": "<sha256>"
}
```

## 本地用法

```sh
# 从上游源码树的检出目录构建精简 dlc.dat
go run ./cmd/build <v2fly-src/data> dist/dlc.dat

# 两条标签的指纹
go run ./cmd/sync hashtag dist/dlc.dat 'cn@!cn'
go run ./cmd/sync hashtag dist/dlc.dat 'geolocation-!cn@cn'
```

## 仓库结构

| 路径 | 用途 |
| --- | --- |
| `internal/dlc/` | 移植自上游的解析器与 include 解析逻辑 |
| `cmd/build/` | 从上游源码树构建精简的 `dlc.dat` |
| `cmd/sync/` | 变更检测用的稳定标签指纹工具 |
| `sync-state.json` | 上次发布的标签指纹 |

上游 `data/` 目录（上千个分类列表）在构建时拉取，不纳入版本库；上游构建程序及其
测试与辅助包由 `internal/dlc` 中的移植解析器取代。

域名规则语法（`domain:`、`full:`、`keyword:`、`regexp:`、`@attr`、`include:`）
遵循上游；详见
[上游 README](https://github.com/v2fly/domain-list-community#structure-of-data)。
