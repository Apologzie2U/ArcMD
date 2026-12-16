<div align="center">

<img src="docs/images/readme/logo-horizontal.png" width="400" alt="ArcMD logo">

**Arc 风格的本地 Markdown 编辑器 — 纯 Go 原生构建，无 Electron / WebView。**

简体中文 · [English](README.en.md) · [官网](https://arcmd.wl.do/) · [CLI 文档](https://arcmd.wl.do/cli/) · [路线图](https://github.com/Ciao1019/ArcMD/issues/80)

<a href="mygo.json"><img src="https://img.shields.io/badge/version-0.9.4-F21158" alt="版本 0.9.4"></a>
<img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux%20%7C%20Android-F25F11" alt="支持 macOS、Windows、Linux 与 Android">
<a href="https://github.com/egoist/mygo"><img src="https://img.shields.io/badge/built%20with-Go%20%2B%20MyGo-00ADD8?logo=go&amp;logoColor=white" alt="使用 Go 与 MyGo 原生开发"></a>
<a href=".github/workflows/build.yml"><img src="https://img.shields.io/badge/CI-GitHub%20Actions-2088ff?logo=githubactions&amp;logoColor=white" alt="CI 工作流配置"></a>
<a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-C912D6" alt="MIT 许可证"></a>

[![Listed on Awesome MyGo](https://awesomemygo.dev/badge.svg)](https://awesomemygo.dev/apps/arcmd)

<a href="https://trendshift.io/repositories/347199?utm_source=trendshift-badge&amp;utm_medium=badge&amp;utm_campaign=badge-trendshift-347199" target="_blank" rel="noopener noreferrer"><img src="https://trendshift.io/api/badge/trendshift/repositories/347199/daily?language=Go" alt="Ciao1019/ArcMD | Trendshift" width="250" height="55"/></a>
<a href="https://hellogithub.com/repository/Ciao1019/ArcMD" target="_blank"><img src="https://api.hellogithub.com/v1/widgets/recommend.svg?rid=882a0f4bf23e4cfe90cf8cf3395beaf6&claim_uid=OTFpImdJ2BM4aef" alt="Featured｜HelloGitHub" width="250" height="54" /></a>

<br>

<a href="https://github.com/Ciao1019/ArcMD/releases"><img src="docs/images/download-macos-zh-CN.svg" height="56" alt="下载 ArcMD macOS 版"></a>
<a href="https://github.com/Ciao1019/ArcMD/releases"><img src="docs/images/download-windows-zh-CN.svg" height="56" alt="下载 ArcMD Windows 版"></a>
<a href="https://github.com/Ciao1019/ArcMD/releases"><img src="docs/images/download-linux-zh-CN.svg" height="56" alt="下载 ArcMD Linux 版"></a>

<sub>当前版本 0.9.4 · <a href="https://github.com/Ciao1019/ArcMD/releases">全部安装包</a> · <a href="docs/building.md">从源码构建</a> · <a href="docs/plugins.md">插件规范</a> · <a href="docs/architecture.md">架构文档</a></sub>

</div>

<br>

https://github.com/user-attachments/assets/3054c150-eaed-4c51-ad8c-69cd7e30afee

> **致敬与起源**
>
> The Browser Company 宣布 Arc 步入维护模式的那天，我们不舍得那些竖向侧栏、多彩 Space、全局收藏与安静克制的呼吸感。于是用纯 Go 与 [MyGo](https://github.com/egoist/mygo) Native UI，在本地文档编辑的世界里把它延续下去——献给相信「软件应该有审美与触感」的创作者。

## Homebrew

macOS 桌面端（已公证的原生应用，并自动软链 `arcmd` 命令行工具）：

```sh
brew install --cask ciao1019/tap/arcmd
```

仅安装独立命令行工具（macOS / Linux，无需桌面端；若已安装上方 Cask 则自带 `arcmd` 命令，无需重复安装）：

```sh
brew install ciao1019/tap/arcmd-cli
```

## 性能

在包含 **100 万字符、549 个章节、500 张表格与 9,912 个单元格**的混合文档中，连续执行 **100 次**操作，在三个独立新进程中测量 CPU 单帧耗时与内存分配（取中位数）：

| 场景 | 场景构建 P50 | 场景构建 P95 | 含事件处理 P50 | 单次分配量 |
| --- | ---: | ---: | ---: | ---: |
| ⌨️ 正文输入 | **0.107 ms** | **0.159 ms** | **0.114 ms** | **0.030 MB** |
| ⌫ 退格删除 | **0.060 ms** | **0.106 ms** | **0.067 ms** | **0.016 MB** |
| 🔍 打开查找框输入 | **0.102 ms** | **0.154 ms** | **0.107 ms** | **0.030 MB** |
| 🈳 输入法连续候选更新 | **0.117 ms** | **0.156 ms** | **0.120 ms** | **0.042 MB** |
| 🖱️ 滚动（4,000 DIP） | **0.340 ms** | **2.143 ms** | **0.341 ms** | **0.331 MB** |

> 120 Hz 显示器的单帧预算约为 **8.3 ms**；「单次分配量」为每次操作的临时分配吞吐，非常驻内存。

<details>
<summary>测试环境与测量说明</summary>

- **硬件与环境**：Apple M5 / 24 GiB，macOS 26.5.1，Go 1.27.3，MyGo v1.0.0-beta.4，`CGO_ENABLED=0`。
- **统计口径**：通过无窗口宿主运行完整帧构建管线，测量 CPU 场景构建耗时；不包含系统事件分发、GPU 光栅化呈现与显示器延迟，因此不直接等同于端到端屏幕延迟。
- **复现方法**：详见[性能报告（英文）](docs/performance.md)与[基准测试工具（英文）](tools/perf/README.md)。

</details>

## 贡献者

[![Ciao1019/ArcMD on GitRanks: contributors](https://gitranks.com/badge/repo/Ciao1019/ArcMD/contributors-wall.svg?rows=5)](https://gitranks.com/repo/Ciao1019/ArcMD)

## 请我喝杯咖啡

<div align="center">

<img src="docs/images/readme/sponsor-wechat-zh-CN.png" width="680" alt="请我喝杯咖啡 — Cizai_ 的微信赞赏码" />

<br>

<sub>如果 ArcMD 对你有帮助，点一颗 ⭐ Star 同样是最好的支持。</sub>

<sub>💖 <a href="https://github.com/Ciao1019/ArcMD/issues/278">查看赞赏致谢墙</a></sub>

</div>

## Star History

<a href="https://www.star-history.com/?repos=ciao1019%2Farcmd&type=timeline&legend=top-left">
 <picture>
   <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/chart?repos=ciao1019/arcmd&type=date&theme=dark&legend=top-left" />
   <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/chart?repos=ciao1019/arcmd&type=date&legend=top-left" />
   <img alt="Star History Chart" src="https://api.star-history.com/chart?repos=ciao1019/arcmd&type=date&legend=top-left" />
 </picture>
</a>

## 致谢与许可证

感谢 [LinuxDo](https://linux.do/) 社区的支持。参与贡献请查阅 [AGENTS.md](AGENTS.md)。

ArcMD 基于 [MIT License](LICENSE) 开源，第三方许可证声明保留于 [third_party](third_party/)。
