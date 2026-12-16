# Changelog

## 0.9.4
<!-- arcmd-release: icon=✨ cover=gradient:sea -->

本次版本新增**独立界面字体与正文英文字体设置**、**外部文档临时打开与同目录文件树**、**桌面端启动参数 / CLI 视图模式指定**、**隐藏底部反向链接**与 **Homebrew 一键安装发布支持**，并集中修复了 Windows 关闭系统透明效果菜单透字、全角任务括号与跨块切换、Markdown 行首转义往返变形、引号自动配对错位及分栏预览富文本同步等问题。

### 新增功能

- **独立界面字体与正文英文字体设置（[#368](https://github.com/Ciao1019/ArcMD/issues/368) · [#381](https://github.com/Ciao1019/ArcMD/issues/381)）**：在「设置 › 外观」中支持分别为界面文字与正文英文/数字指定独立字体；矢量 PDF 嵌入与 Word（`.docx`）导出同步应用正文西文字体配置。
- **外部文档临时打开与同目录文档树（[#376](https://github.com/Ciao1019/ArcMD/issues/376) · [#377](https://github.com/Ciao1019/ArcMD/issues/377)）**：从系统打开外部文件默认以临时模式打开（不污染持久化的外部空间、收藏与分屏），支持一键「保留到外部空间」或关闭清理；可选开启左侧「同目录文档」树形浏览，在不加入搜索索引和外部集合的前提下切换同目录支持的文档，并支持一键「作为空间打开」。
- **桌面端启动参数与 CLI 指定视图模式（[#192](https://github.com/Ciao1019/ArcMD/issues/192) · [#385](https://github.com/Ciao1019/ArcMD/pull/385)）**：桌面端启动及单实例转发支持 `--mode=rich|source|split`、`--rich`、`--source`、`--split` / `--preview` 标志，不覆盖持久化偏好设置；`doc.organize(open)` 与 `arcmd open` 同步支持视图模式参数。
- **底部反向链接可选隐藏（[#161](https://github.com/Ciao1019/ArcMD/issues/161)）**：在「设置 › 通用 › 外观」新增开关，可按需隐藏文档底部的反向链接区，保持纯净阅读与写作视野。
- **Homebrew 安装与自动发布工作流（[#311](https://github.com/Ciao1019/ArcMD/issues/311)）**：支持通过 `brew install --cask ciao1019/tap/arcmd` 安装桌面版或 `brew install ciao1019/tap/arcmd-cli` 安装独立命令行版，并由 CI 在正式版发布时自动更新 tap。

### 修复与体验优化

- **降低透明度下玻璃菜单不透明（[#375](https://github.com/Ciao1019/ArcMD/issues/375) · [#380](https://github.com/Ciao1019/ArcMD/pull/380)）**：修复 Windows 关闭「透明效果」或 macOS 开启「降低透明度」后，右键菜单、`/` 菜单、数据库列菜单等玻璃面板出现半透明透字的问题。
- **中文全角任务括号与跨块样式切换（[#379](https://github.com/Ciao1019/ArcMD/issues/379) · [#382](https://github.com/Ciao1019/ArcMD/pull/382)）**：支持 `【】 `、`【 】 `、`【x】 `、`【X】 ` 全角括号触发任务列表，并允许在段落、列表、任务、引用与标题块开头输入 Markdown 前缀直接跨类型切换块样式，保留正文内容、行内格式与列表缩进。
- **Markdown 行首方括号与块级前缀往返修复（[#383](https://github.com/Ciao1019/ArcMD/issues/383) · [#389](https://github.com/Ciao1019/ArcMD/pull/389)）**：防止行首转义方括号（如 `\[重要]`）在保存重载时被误判为块级公式吞噬后续段落，同时在导出时转义正文行首字面 `- ` / `> ` / `# ` / `1. ` / `~~~` / `$$` 与 4 空格缩进，完整保留有效 LaTeX 公式、`ImportSource` 偏移与行内删除线。
- **引号自动配对防错位三引号（[#390](https://github.com/Ciao1019/ArcMD/issues/390)）**：修复中文输入法在 Tab 跳出或退格删空引号对后因奇偶状态错位导致输入两个引号出现三个引号的问题，同时支持在汉字前后直接配对 ASCII 引号且不误伤 `don't` / `5"`。
- **源码分栏预览富文本连续编辑同步（[#386](https://github.com/Ciao1019/ArcMD/issues/386)）**：修复分栏实时预览中在富文本侧连续输入或新增段落时，源码编辑器视图未刷新且切回源码输入可能覆盖富文本改动的问题。
- **表格宽度、选区高亮与数据库标题重命名修复（[#369](https://github.com/Ciao1019/ArcMD/issues/369) · [#370](https://github.com/Ciao1019/ArcMD/issues/370) · [#371](https://github.com/Ciao1019/ArcMD/issues/371)）**：修复多单元格选区叠加绘制文字选区背景的问题，表格工具栏支持一键「恢复自动列宽」，数据库页内修改标题实时同步到侧边栏文件名且不再抢占输入框焦点。

> [!TIP]
> <span data-emoji="💛"></span>感谢 `@tajiaoyezi`、`@gnehzh`、`@JIeJ-bao`、`@milu2026`、`@hfMartin`、`@Apologzie2U`、`@Toum1n`、`@MurlocTaco`、`@siriusun`、`@welthy` 和 `@wrsz01` 贡献本版本的功能、修复与问题反馈。

## 0.9.3
<!-- arcmd-release: icon=🚀 cover=gradient:dusk -->

本次版本新增**独立双模命令行 `arcmd-cli`**、**行内数学计算器预览胶囊**、**`==highlight==` 高亮语法**、**表格单元格垂直对齐与多格复制粘贴**，以及**侧边栏与源码分屏预览状态记忆**；同时大幅优化了多文档切换的内存回收、空闲动画功耗与资料库空间过渡稳定性。

### 新增功能

- **独立双模命令行 `arcmd-cli`（[#358](https://github.com/Ciao1019/ArcMD/pull/358)）**：
  - 新增零窗口依赖的纯命令行二进制 `arcmd-cli`：桌面端在线时自动走本机 IPC 实时同步已打开编辑器并保留撤销栈，桌面端未启动或无图形环境时直接离线读写空间磁盘。
  - 新增 `schema` 命令自省、`ctl` 控制总线直调与全局 `--dry-run` 变更预演，方便脚本与本地编码 Agent 安全编排；`cliinstall` 优先探测并注册伴随 Console CLI 二进制。
- **行内数学计算器预览胶囊（[#332](https://github.com/Ciao1019/ArcMD/issues/332)）**：在正文中输入算术表达式（如 `3.14*2.5+(144)^0.5` 或 `128*3=`，支持隐式乘法、百分数、阶乘、千分位、全角符号及 `sqrt`/`round`/`min`/`max`/`pow` 等常见函数）时，光标下方自动浮现毛玻璃结果胶囊；支持 `Enter`/`Tab` 填入、`Shift+Tab` 替换为纯结果与一键复制，在表格单元格与自动配对符号内自动让位 `Tab` 键。
- **`==highlight==` 高亮语法与菜单快捷键（[#355](https://github.com/Ciao1019/ArcMD/pull/355)）**：支持输入 `==文字==` 实时编译为文字高亮，完整支持 Markdown 导入导出、源码模式语法着色与自动配对，并在菜单栏与快捷键设置中新增高亮切换快捷键（`⇧⌘H` / `Ctrl+Shift+H`）。
- **表格垂直对齐、矩形批量样式与多格复制粘贴**：
  - 支持单元格顶部 / 垂直居中 / 底部对齐，合并单元格光标处悬浮一键「取消合并」与垂直对齐/底色快捷栏，跨表头合并行导出 HTML 保持单一 `<tbody>` 防止浏览器截断。
  - 支持矩形多单元格选区与整行/整列的批量对齐、行内格式快捷键切换与清除样式；跨多格复制粘贴完整保留网格结构、样式与底色，并自动按需扩展目标表格。
- **侧边栏收起与源码分屏预览跨启动记忆（[#356](https://github.com/Ciao1019/ArcMD/issues/356) · [#361](https://github.com/Ciao1019/ArcMD/issues/361)）**：自动记住左侧边栏折叠状态，以及源码模式分栏实时预览开关与左右对调状态，下次启动原样恢复。

### 修复与体验优化

- **文档导航内存回收与空闲动画功耗优化（[#353](https://github.com/Ciao1019/ArcMD/pull/353)）**：切换文档后及时释放已关闭编辑器实例，常驻文档在视图卸载后同步挂起排版与位图缓存（保留滚动位置、光标与撤销栈）并限制单文档位图内存预算；光标与桌宠静止 15 秒后进入零重绘稳态休眠，灯箱支持异步连按跳图与平滑过渡。
- **资料库空间卡片切空间防塌缩抖动（[#366](https://github.com/Ciao1019/ArcMD/issues/366) · [#367](https://github.com/Ciao1019/ArcMD/pull/367)）**：修复在资料库「空间」页滑动切换深浅色空间时，空间卡片每帧重挂载导致高度塌缩闪烁的问题。
- **批注筛选、公式 `\mathrm`、废纸篓恢复与书签复制修复（[#357](https://github.com/Ciao1019/ArcMD/issues/357) · [#359](https://github.com/Ciao1019/ArcMD/issues/359) · [#360](https://github.com/Ciao1019/ArcMD/issues/360) · [#363](https://github.com/Ciao1019/ArcMD/issues/363)）**：修复批注面板切换到「已解决」标签时列表与空态未刷新的问题；修复 LaTeX 公式 `\mathrm{...}` 内上下标与运算符渲染错误；从应用「最近删除」恢复文档时同步清理系统废纸篓同名副本；复制文档到其他位置时完整保留书签锚点。

> [!TIP]
> <span data-emoji="💛"></span>感谢 `@tajiaoyezi`、`@loveRyujin`、`@Lightcode-devi`、`@gnehzh`、`@vs-vss` 和 `@JIeJ-bao` 贡献本版本的功能、修复与问题反馈。

## 0.9.2
<!-- arcmd-release: icon=✨ cover=gradient:dawn -->

本次版本新增**系统字体搜索与本地字体导入**、**文档级多级有序列表编号**与**粘贴网址可选解码 Unicode 链接文字**，并集中修复了行内背景选区分层、正文表格宽度、数据库预览实时同步、侧边栏原地展开动画及多项 MyGo 响应性与安全细节。

### 新增功能

- **系统字体搜索与本地字体导入（[#322](https://github.com/Ciao1019/ArcMD/pull/322)）**：
  - 在「设置 › 外观」新增可搜索的原生字体选择器，兼容「微软雅黑」等常见中文别名，支持方向键与 Enter 选择并实时预览；正文与 Markdown 源码/代码块可分别指定字体。
  - 支持批量导入 TTF、OTF、TTC、OTC 本地字体，校验内容并按 SHA-256 去重后保存于配置目录；原生阅读、嵌入章节、长图与矢量 PDF 导出均同步应用所选字体。
- **文档级多级有序列表编号（[#330](https://github.com/Ciao1019/ArcMD/pull/330)）**：支持按文档开启多级编号（如 `2.1`、`2.2`、`2.2.1`），沿用标准 Markdown 语法与矢量 PDF 导出，配置独立存于文档元数据。
- **粘贴网址可选解码 Unicode 链接文字（[#348](https://github.com/Ciao1019/ArcMD/pull/348)）**：在「设置 › 通用 › 写作」新增「粘贴网址时解码链接文字」（默认关闭），仅解码路径/查询/锚点中的安全 Unicode 字符并保持链接地址不变，同时防护主机名欺骗与不可见混淆字符。

### 修复与体验优化

- **侧边栏原地展开/收起动画与 MyGo 响应性优化**：将侧边栏常规列表重构为持久父容器 + `ui.For` 原地增删行，恢复丝滑的文件夹展开/收起进出场与位移动画；补齐 Space Home、分屏手柄、新建文档槽、新手引导、问答目录与灯箱等处的 `Draw` 重绘订阅，减少新建面板与命令栏的列表重建，清理运行期未追踪读取告警。
- **行内背景分层与 `#标签` 选区桥接（[#328](https://github.com/Ciao1019/ArcMD/pull/328)）**：将行内代码、文字高亮与 `#标签` 底色绘制在文本选区与批注下方，桥接标签内边距缝隙并同步用于页内查找高亮。
- **正文表格宽度对齐（[#335](https://github.com/Ciao1019/ArcMD/pull/335)）**：1–4 列常规正文表格与正文栏位对齐并补偿表头估算宽度，5 列及以上宽表或超宽行内公式按需扩展。
- **数据库预览实时同步与 URL 单元格防抖动（[#339](https://github.com/Ciao1019/ArcMD/pull/339) · [#341](https://github.com/Ciao1019/ArcMD/pull/341)）**：Side/Center Peek 标题、属性面板与内联正文随数据库变更自动同步，编辑或弹窗期间冻结重建不打断输入；URL 单元格预留打开按钮槽位消除悬停换行抖动，并补齐外部链接协议安全校验。
- **Space Home 快捷新建菜单高亮修复（[#347](https://github.com/Ciao1019/ArcMD/pull/347)）**：修复悬停与键盘导航时高亮胶囊与快捷键徽标不同步的问题，并支持 `Enter` 确认打开。

> [!TIP]
> <span data-emoji="💛"></span>感谢 `@CyrilPeng`、`@tajiaoyezi`、`@f0rest-1`、`@expoli`、`@loveRyujin` 和 `@wdsjxj8451` 贡献本版本的功能与修复。

## 0.9.1
<!-- arcmd-release: icon=🛠️ cover=gradient:sea -->

> [!IMPORTANT]
> <span data-emoji="☁️"></span>修复了 macOS 版 ArcMD 0.9.0 运行插件时的闪退问题。
> **请将 ArcMD 主程序升级至 0.9.1**，无需重装插件或重新配置同步。

### 修复

- **云端同步**的手动同步、保存后同步和定时同步均已恢复，**图床上传**也可正常使用。macOS 版改用解释器运行 WASM 插件，保留 Hardened Runtime 安全保护。（[#337](https://github.com/Ciao1019/ArcMD/issues/337) · [#344](https://github.com/Ciao1019/ArcMD/pull/344)）
- 修复了**双链预览**中点击「打开笔记」偶尔无响应的问题。（[#336](https://github.com/Ciao1019/ArcMD/issues/336) · [#342](https://github.com/Ciao1019/ArcMD/pull/342)）

> [!TIP]
> <span data-emoji="💛"></span>感谢 `@XGrin`、`@tajiaoyezi` 和 `@yuhoocom` 帮助定位和修复这些问题。

## 0.9.0
<!-- arcmd-release: icon=🚀 cover=gradient:dawn -->

本次版本带来 **macOS 正式 Developer ID 签名与 Apple 公证**、**Android ARM64 安装包与移动端触控界面**、**Notion 风格行内文档批注与 MCP 协同**、**图片多图同行并排排版**以及 **Linux x64 / ARM64 AppImage 正式发行**，同时全面升级了工具栏自定义、每篇文档阅读位置记忆、AI 助手输入体验与插件扩展能力。

### 重点更新

#### macOS 正式签名公证、Android 安装包与 Linux AppImage

- **macOS Developer ID 签名与 Apple 公证**：macOS 正式发布包启用 Developer ID Application 签名（Hardened Runtime 与安全时间戳）及 Apple 公证与票据写入（staple），从浏览器下载安装不再弹出「已损坏」警告；CI 同步增加签名、Gatekeeper（`spctl`）与 `stapler` 自动验收。
- **Android ARM64 安装包与移动端触控适配（#318）**：CI 新增 `android-arm64` APK 自动构建与发布签名；持续打磨移动端主页、编辑器、资料库、空间图标与弹层触控交互并补充单元测试。
- **Linux AppImage 正式发布（#319 / #320）**：新增 Linux x64 与 ARM64 AppImage 自动构建、自检与 SHA-256 清单发布，无需系统安装包即可直接运行。

#### 行内文档批注与图片同行并排

- **Notion 风格行内文档批注与 MCP 协同（#281 / #326）**：支持划词批注、回复、解决与重开讨论，并在右侧批注栏与悬浮面板中双向查看；UTF-16 选区锚点随编辑、输入法组合、撤销重做与段落拆分合并保持稳定，外置存储于空间内不污染导出 Markdown，支持跨空间迁移与 MCP `doc_comments` 工具协同。
- **图片多图同行并排与拖拽排版（#324）**：支持在文档同一行内并排放置多张图片（最多 5 列），可将图片拖到另一张图片左右两侧自动并排成行，支持行内拖动换位、拖出恢复独立图片以及分栏宽度调整。

#### 编辑器、工具栏、阅读记忆与 AI 助手升级

- **自定义文档工具栏（#272 / #275）**：支持在文档顶部工具栏直接拖动工具按钮与分隔线自定义排列。
- **独立缩放与阅读位置记忆（#303 / #317，感谢 @zjc1772665101-source）**：为每篇文档分别记忆缩放比例与阅读滚动位置；PDF 阅读器同步保留阅读位置，并在文档重载后重新绑定窗口命令。
- **块移动快捷键与即时高亮（#287 / #279，感谢 @tajiaoyezi）**：富文本编辑器与 Markdown 源码模式新增 `Alt+Up` / `Alt+Down` 快速上下移动行与块；输入闭合反引号即时高亮行内代码。
- **AI 助手多行输入与字号调节（#305 / #264 / #284，感谢 @zjc1772665101-source）**：支持多行草稿输入与可配置发送快捷键，并支持独立调节助手字号与三模式回复跟随滚动。
- **插件菜单与富文本编辑能力（#310 / #309 / #316，感谢 @tajiaoyezi）**：插件可通过 `contributes.menus` 注册正文右键菜单命令，读取当前选区文本（`document.selectionText`）并在单次撤销步骤内应用保留富文本结构的编辑结果。

#### 侧边栏、外部文件、公式与稳定性修复

- **侧边栏自然排序与交互控制（#307 / #308 / #271 / #286，感谢 @tajiaoyezi）**：含数字编号的笔记与文件夹按自然数值顺序排列；新增设置开关以关闭折叠侧边栏时的鼠标悬停自动弹出。
- **外部与子目录 Markdown 原位打开（#253 / #277 / #280 / #283，感谢 @tajiaoyezi）**：拖入空间子文件夹或外部目录下的 Markdown 文件时改为原位打开，正确解析相对路径图片与文档超链接，不再误复制到根目录。
- **拖拽与界面稳定性修复**：修复多块向下拖拽落点偏移（#314 / #315，感谢 @tajiaoyezi）、块移动动画中表格单元格与选区错位（#312 / #313，感谢 @tajiaoyezi）、混合拖拽顺序与未绑定快捷键提示（#291）、折叠段落拖拽拆分（#316）；修复看板记录抽屉粘贴图片不显示（#288 / #290，感谢 @hup2c）、空间主页速记单键吞字与选项不刷新（#292 / #304 / #293 / #235，感谢 @tajiaoyezi、@XGrin）、无背景模糊时菜单面板透明穿底（#273 / #274，感谢 @expoli）以及流式读取与 `clip.ai` 空回调 panic（#262 / #265，感谢 @tajiaoyezi）。
- **知识卡片与 TeX 公式增强**：知识卡片支持保留并渲染数学公式（#276，感谢 @maplejyz99-droid）；公式引擎支持 `\because` / `\therefore`（#259 / #266）、作用域 `\rm`、矩阵序关系与花体大写字母（#260，感谢 @maplejyz99-droid），并修复 PDF 公式换行与字距拟合（#270）。
- **致谢墙入口**：应用内新增赞赏按钮并链接至致谢墙（#278）。

<details>
<summary>下载与安装说明</summary>

提供 macOS（Apple Silicon / Intel，Developer ID 签名与 Apple 公证 `.dmg`）、Windows x64（`.exe` 安装程序与 `.zip` 便携包）、Linux（x64 与 ARM64 `.AppImage` / `.deb` / `.tar.gz` 及 Arch Linux `.pkg.tar.zst`）与 Android（ARM64 `.apk`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性。macOS `.dmg`、Windows `.exe`/`.zip` 与 Linux `.tar.gz` 便携安装支持应用内签名自动更新；Linux `.deb` 与 Arch Linux `.pkg.tar.zst` 由系统包管理器管理，请通过 `dpkg`/`apt` 或 `pacman` 升级。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

</details>

## 0.8.4
<!-- arcmd-release: icon=✨ cover=gradient:dawn -->

本次版本带来全新的**知识卡片与 PDF/EPUB/HTML 阅读器摘录系统**、**Linux / Windows 系统托盘与后台驻留**、**繁体中文（台湾用语）界面**、**插件更新检查与可配置自动更新**、**可拖拽调宽的左侧文件侧边栏**以及**富文本/源码双模式查找替换**，同时集中修复了公式排版、源码分栏对齐、引用块列表与数据库右侧抽屉等多项体验问题。

### 重点更新

#### 知识卡片系统与阅读器摘录

- **纯 Go 原生知识卡片库（`卡片/` 目录标准 Markdown 存储）**：新增独立的 `internal/cards` 领域包，每张卡片以标准 Markdown + YAML frontmatter 存储在空间 `卡片/` 目录下，支持文字、摘录、图片、图文、链接五种类型，透明复用全文搜索、问答 Agent、版本历史与云端同步。
- **资料库「卡片」瀑布流与相册视图**：在资料库新增「卡片」页，支持跨空间检索、按类型/标签/来源多维筛选、图片卡片按标签分组相册展示以及右侧滑出详情编辑面板。
- **正文一键建卡与跨空间卡片内嵌**：在正文选区浮动栏、正文右键菜单、图片右键菜单、命令栏与 `/` 斜杠菜单支持快速创建或嵌入知识卡片（`![[卡片/...]]`），跨空间嵌入时自动拷贝关联图片资源，并在文档底部与阅读器侧栏联动展示相关卡片。
- **PDF 框选摘录与 EPUB/HTML 选字建卡**：PDF 阅读器底部工具栏新增「框选摘录」模式，支持框选页面区域生成高清截图并自动提取区域内文字生成知识卡片；EPUB 与 HTML 阅读器支持选中文本右键直接建卡，并在侧栏点击卡片回跳对应页码或章节锚点。
- **侧边栏拖拽平滑过渡与旧版章节兼容**：重构侧边栏节点拖拽定位与兄弟行平滑滑移（`sidebarRowMatch`），同时确保旧版 `<!-- arcmd:chapter ... -->` 文档打开与保存时平稳还原为标准 Markdown 标题大纲。

#### Linux / Windows 系统托盘与后台驻留（#254 / #256，感谢 @expoli）

- **托盘图标与快捷菜单**：在 Linux 与 Windows 桌面端支持创建系统托盘图标，左键点击唤出并聚焦主窗口，右键菜单提供显示/隐藏窗口、新建文档、设置与退出入口。
- **关窗最小化到托盘与偏好开关**：默认点击主窗口关闭按钮时隐藏至托盘（保持 `agentIPC`、文件监听与插件运行；若桌面环境无法创建托盘则自动降级为直接退出），并在「设置 › 通用」提供「显示系统托盘图标」与「关闭主窗口时最小化到托盘」开关。

#### 繁体中文界面与插件自动更新

- **繁体中文（台湾用语）支持（#215 / #249，感谢 @Hank076）**：新增 `zh-Hant` 完整界面对照表与原生菜单/对话框本地化，跟随系统 `zh-Hant` / `zh-TW` / `zh-HK` / `zh-MO` 自动启用或可在设置手动切换；新建空间欢迎文档、日记目录与 HTML/Word 导出语言标签同步适配。
- **插件更新检查、CLI `plugin:update` 与自动更新策略（#247 / #248 / #241，感谢 @expoli）**：在「设置 › 插件」对比本地与官方目录版本并高亮可更新卡片，保留插件数据与凭据原地升级；CLI 新增 `arcmd plugin:update` 命令；支持开启「自动更新官方插件」，并在新版本新增敏感权限时拦截提示确认。

#### 侧边栏交互、查找替换与编辑器全面打磨

- **左侧文件侧边栏支持拖拽调宽（#221 / #249 / #216 / #261，感谢 @jilin1005）**：固定侧边栏右缘支持鼠标拖动自由调整宽度并持久化保存，悬浮模式同步沿用该宽度；按修改时间排序时文件夹默认排在文件前（#232 / #228），修复拖拽重排后空白行与跨空间拖拽卡顿（#231 / #229），修复外部空间文件行焦点移开后路径提示残留（#244 / #233，感谢 @tajiaoyezi）。
- **双模式查找替换与长篇源码性能（#246 / #227 / #255）**：让文档查找与替换在富文本与源码模式下均清晰可达；长篇 Markdown 源码模式改为按视口裁剪文本编辑区并复用词法状态，大幅提升长文档源码输入与滚动响应。
- **源码分栏、引用块与公式/附件修复**：
  - 源码与富文本分栏预览保持滚动比例、折行选区与点击锚点对齐（#243 / #245 / #172，感谢 @tajiaoyezi）。
  - 修复 Markdown 引用块内嵌套列表及任务列表显示，并修复 Windows 页边书签图标点击无效问题（#257 / #251 / #252）。
  - 修复有序列表嵌套 `$$...$$` 块级公式导致编号重置（#225 / #223）、LaTeX 撇号简写上标排版（#226 / #224）、TeX 区间渲染/间距与 Markdown 图片粘贴（#239 / #234）、块级公式源码默认左对齐（#242 / #237）、Mermaid 代码块 `Tab` 缩进（#238 / #217）以及 HTML 代码块字面 `<` 卡死（#236）。
  - 支持动图 WebP 附件预览（#230 / #218）；优化数据库看板标题重命名、侧边/居中抽屉默认展开属性与行内 Markdown 正文编辑体验（#258，感谢 @expoli）。

<details>
<summary>下载与安装说明</summary>

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性。macOS `.dmg`、Windows `.exe`/`.zip` 与 Linux `.tar.gz` 便携安装支持应用内签名自动更新；Linux `.deb` 与 Arch Linux `.pkg.tar.zst` 由系统包管理器管理，请通过 `dpkg`/`apt` 或 `pacman` 升级。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

</details>

## 0.8.3
<!-- arcmd-release: icon=⚡ cover=gradient:sea -->

本次版本聚焦**滚动流畅度深度优化、侧边栏与数据库右侧抽屉切换稳定性、Windows 空间切换快捷键以及底层 MyGo 框架升级**，解决了 v0.8.2 中几处影响日常书写与浏览体验的高频痛点。

### 重点更新

#### 滚动流畅度深度优化

- **消除 `pureScroll` 快路径旁路**：为虚拟化长文档滚轮滑动与目录跳转新增独立 `glide` 帧循环，不再在每一帧触发整树重建；选区浮动栏改为响应式定位，带文本选区滚动不再退出 `pureScroll`；普通正文区域移动指针时对光标样式去重并跳过不必要的整树失效。
- **绘制期与源码模式排版缓存**：为代码块行号、语言标签、折叠摘要、脚注及行内公式 `"fx"` 占位符建立文字排版与行起点缓存（并用二分查找跳过屏外行号）；Markdown 源码模式新增光标所在行号缓存与行号栏字形缓存，大幅降低滚动期间每帧重复排版开销。
- **附属视图与虚拟化锚点稳定**：将 PDF 阅读器页码同步从布局 `ui.Effect` 拆分为按页码触发的轻量 `ui.Watch`；Minimap 改用按半像素量化的滚动监听；目录纯文本行保持常驻挂载并仅响应文本色/字重变化；图片与内嵌控件（白板/PDF/阅读器）按半屏滚动分桶节流挂载；虚拟化 `ensureVisibleShaped` 前移至页眉绘制前并补偿视口偏移，同时复用表格自然宽度缓存中的哈希结果。

#### 侧边栏与数据库右侧抽屉交互修复

- **修复数据库右侧抽屉切换记录闪出重影抽屉**：在 `databaseWorkspace` 中将抽屉开关状态与内部记录内容切换解耦，已打开抽屉切换文档时仅在原位更新内容，不再触发旧抽屉向左侧退场缩回的 150ms 重影动画，同时保留关闭滑出时的内容展示。
- **修复侧边栏切换与空间切换闪烁**：稳定底部空间切换栏按钮分布、置顶区与文档列表行高度以及数据库「新建视图」行，消除打开文档或切换空间动画途中的闪烁与跳动。

#### 快捷键与底层依赖升级

- **修复 Windows 编辑区聚焦时无法用 `Ctrl+Alt+Left/Right` 切换空间**：在编辑器键盘处理中增加平台修饰键校验以放行意外修饰键组合，并将全部非编辑器应用级快捷键纳入 `Reserved` 保留列表，光标处于正文编辑区时也能正常响应空间切换。
- **升级底层 MyGo 至 `v1.0.0-beta.9`**：同步更新性能工具 Timing Adapter 校验版本与大纲公式书签重命名后的聚焦提示框验证测试。

<details>
<summary>下载与安装说明</summary>

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性。macOS `.dmg`、Windows `.exe`/`.zip` 与 Linux `.tar.gz` 便携安装支持应用内签名自动更新；Linux `.deb` 与 Arch Linux `.pkg.tar.zst` 由系统包管理器管理，请通过 `dpkg`/`apt` 或 `pacman` 升级。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

</details>

## 0.8.2
<!-- arcmd-release: icon=✨ cover=gradient:dawn -->

本次版本围绕**多设备云同步、单文档标题自动编号、折叠块与大纲体验、TeX 公式渲染、模式快捷键焦点保护以及跨平台稳定性**集中收口并修复了多项关键问题（含配套发布的云同步插件 `v0.2.3`）。

### 重点更新

#### 多设备云同步升级（#164 / #191 / #219，感谢 @expoli）

- **远端空间发现与跨设备拉取**：在「设置 › 插件 › 云端同步」与新建空间入口支持浏览云端已有空间，一键拉取到本地或指定文件夹，并在「拉取到指定文件夹…」选择目录后即时刷新侧栏与状态提示；同时支持同步空间图标、符号与主题配色等元数据（`.arcmd-sync/spaces.json`），多端绑定互不覆盖各自本地文件。
- **批量传输与状态写入加速**：插件 Host 新增 `http.batch`（最多 6 路并发与流式帧预算守卫）和 `state.set_batch`，显著提升大量文档和附件的增量同步效率；配套云同步插件同步更新至 `v0.2.3`。
- **同步安全与边界全面加固**：WASM HTTP 重定向禁止从 `https` 降级跳转明文 `http`（防止重定向到本机服务的 SSRF 风险）；WebDAV 请求禁用自动重定向、强制 `Accept-Encoding: identity` 并在 `GET` 缺失/弱化 `ETag` 时回退到列表元数据，避免重复下载、删除复活与冲突循环；S3 与 WebDAV 分页/目录遍历补齐截断、前缀越界与深度上限保护；同步前后正确保护 `.arcmd/templates/*`、非空目录确认、部分拉取失败回滚及插件设置读写容错。

#### 单文档多级标题自动编号（#201 / #203，感谢 @f0rest-1）

- **按文档开关多级编号**：命令栏新增「开启/关闭标题编号」，默认保留首行 H1 页面标题，从次级标题起自动生成多级层级编号，并在文档正文、大纲目录与矢量 PDF 导出中保持一致。
- **原生 Markdown 兼容与搜索隔离**：编号偏好写入文档 frontmatter，不污染正文标题文本与全文搜索索引；修复纯 CRLF 文档以空行开头时插入 frontmatter 混入孤立 LF 的问题。

#### 编辑器、大纲、公式与问答体验修复

- **保留 Markdown `<details>` 作者展开态（#212 / #213）**：点击展开或收起折叠块仅更新当前视图会话，不再误标文档脏态或在自动保存时改写作者原有的 `<details>` / `<details open>` 属性。
- **大纲输入零闪烁与缓存同步（#205 / #209 / #219）**：编辑标题或书签段落时保持大纲滚动容器常驻挂载，消除每次按键重播淡入动画引起的闪烁；同时在增量排版路径清除大纲摘要缓存，修复后续全量排版恢复旧标题时大纲不刷新的问题。
- **TeX 公式文本转义修复（#190 / #196，感谢 @tajiaoyezi）**：修复 `\text`、`\textrm`、`\mathrm`、`\mathbf` 等文本/字体命令中 `\_`、`\%`、`\$` 等转义符错误显示字面反斜杠的问题，同时拒绝非法无括号控制符（`}`、`^`、`_`、`&`）。
- **问答表格引用胶囊自适应（#194，感谢 @XGrin）**：修复问答助手 Markdown 表格单元格内引用胶囊溢出右边界的问题，并在窄面板下保持胶囊可读与可点击。

#### 快捷键、焦点、侧边栏与跨平台修复

- **模式快捷键协同、焦点保护与草稿确认（#126 / #211 / #214 / #219，感谢 @tajiaoyezi）**：理顺专注模式、资料库、空间书桌与分屏快捷键的状态切换与焦点恢复；弹窗打开时拦截全局工作区快捷键防止抢焦，并清理跨分屏残余待聚焦状态；关闭自动保存时，新建文档/白板/数据库/模板/今日笔记与打开分屏前均先确认未保存草稿，不再静默落盘覆盖。
- **悬浮侧边栏菜单与预览稳定（#202 / #219，感谢 @JilinJL）**：补齐悬浮侧边栏在排序子菜单、分屏单元格菜单、数据库视图菜单及「新建视图」下拉菜单期间的展开锁定，并修复按 `Cmd+\` 收起侧边栏时文件夹搜索悬停预览残留的问题。
- **滚动边界滚轮与 KDE 启动崩溃修复（#206 / #210 / #207 / #208，感谢 @JilinJL）**：升级 MyGo 依赖修复页面处于顶部或底部边界时鼠标滚轮格丢失与延迟的问题；移除 Linux 下不安全的 `libgdk-3` 运行时探测，解决 KDE（Wayland / X11）GTK4 会话启动 `SIGSEGV` 崩溃。

<details>
<summary>下载与安装说明</summary>

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性。macOS `.dmg`、Windows `.exe`/`.zip` 与 Linux `.tar.gz` 便携安装支持应用内签名自动更新；Linux `.deb` 与 Arch Linux `.pkg.tar.zst` 由系统包管理器管理，请通过 `dpkg`/`apt` 或 `pacman` 升级。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

</details>

## 0.8.1
<!-- arcmd-release: icon=🚀 cover=gradient:sea -->

本次版本重点**修复文档滚动掉帧与卡顿问题**，并将**应用内自动更新升级为「发现新版本先提示、点击后再下载」**，同时修复更新检查初始化时序与后台下载失败静默吞错问题。

### 重点更新

#### 滚动流畅度与 120 Hz 满帧修复

- **解除小海狸动画对整窗刷新率的限制**：将小海狸玩耍/睡眠状态下的帧率控制从整窗 `AnimationFrameRate` 改为局部画布定时重绘（`RepaintAfter`），文档滚动时不再被拖累至 12/24 FPS，全程跑满显示器原生刷新率。
- **首帧同步绘制与虚拟化长文档滚轮平滑**：绘制期直接使用滚动容器已生效的偏移量（`documentScroll`）并标记视口可见重绘，消除滚屏首帧滞后与冗余整画布重绘；为虚拟化大文档鼠标滚轮新增抗重排平滑滑动（`scrollVirtualPage`），在公式或长段落动态重排修正锚点时保持滚轮距离连贯不卡顿；延迟加载图片仅在外观真实变化时才触发局部重绘。

#### 应用内更新体验升级：发现即提示，不再静默失联

- **默认先提示、确认后再下载**：发现新版本后不再先在后台静默拉取大安装包，而是立即在侧边栏左下角展示「ArcMD 有新版本」卡片（正文右上角不重复弹窗；仅在侧边栏收起或专注模式时以右上角提示条兜底），点击卡片弹出更新日志与下载进度窗，下载失败可一键跳转手动下载。
- **设置可切换后台自动下载**：在「设置 › 通用 › 自动在后台下载更新」中保留可选开关（默认关闭）；开启后若后台下载失败，也会记录错误并自动降级回侧栏卡片提示，不再静默吞错或误报「已是最新版本」。
- **修复更新检查时序与重试策略**：修复更新服务在主窗口首次挂载后才注册导致启动 10 秒检查被跳过的时序 Bug；常规检查周期缩短为 2 小时，网络或代理未就绪导致的失败改为 15 分钟短退避重试，窗口从后台或休眠唤醒切回前台时自动补查，并补齐更新交互按钮的响应式刷新。

<details>
<summary>下载与安装说明</summary>

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性。macOS `.dmg`、Windows `.exe`/`.zip` 与 Linux `.tar.gz` 便携安装支持应用内签名自动更新；Linux `.deb` 与 Arch Linux `.pkg.tar.zst` 由系统包管理器管理，请通过 `dpkg`/`apt` 或 `pacman` 升级。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

</details>

## 0.8.0
<!-- arcmd-release: icon=⚡ cover=gradient:dusk -->

本次更新将底层 UI 框架全面迁移至 **MyGo `v1.0.0-beta.4`** 细粒度响应式架构，带来 **后台与空闲零重绘（CPU/内存占用治理）**、**十万字大文档连续滚动性能跃升**、原生 **Mermaid 时间线图（`timeline`）** 与 **代码块语言搜索及粘贴自动格式化**；同时修复了折叠块多行/富文本粘贴问题，并解决了 [#193](https://github.com/Ciao1019/ArcMD/issues/193)、[#195](https://github.com/Ciao1019/ArcMD/issues/195)、[#197](https://github.com/Ciao1019/ArcMD/issues/197)、[#198](https://github.com/Ciao1019/ArcMD/issues/198) 与 [#199](https://github.com/Ciao1019/ArcMD/issues/199) 等社区反馈。

### 重点更新

#### 底层迁移至 MyGo v1.0.0-beta.4 与十万字长文性能跃升

- **细粒度响应式 UI 架构**：全应用界面（主视图、侧边栏、文档页、专注模式、设置、多维数据库 9 视图与白板）迁移至 `MyGo v1.0.0-beta.4` Signal / Effect / `ui.DynamicOn` 增量更新模型，百万字混合长文（549 章节、500 张表格、9,912 个单元格）正文输入场景构建 P50 从 `0.248 ms` 降至 **`0.107 ms`**，退格降至 **`0.060 ms`**，4,000 DIP 滚动降至 **`0.340 ms`**，单次临时分配降至 **`0.030 MB`**。
- **十万字文档连续滚动不卡顿（[#195](https://github.com/Ciao1019/ArcMD/issues/195)）**：虚拟化排版引入可视区优先与 overscan 分帧预算（`overscanMaterializeBudget`）、O(1) 文档块与表格单元格索引（`BlockByID` / `CellAt`）、纯文本快速绘制路径并消除滚动期间的假表格滑动动画触发；长文档连续输入期间延迟页脚字数统计（`footerSettle`）以降低卡顿与内存波动。

#### 后台与空闲零重绘：CPU 与内存占用深度治理

- **彻底消除后台与空闲高 CPU 占用（[#198](https://github.com/Ciao1019/ArcMD/issues/198)、[#197](https://github.com/Ciao1019/ArcMD/issues/197)）**：窗口失焦或隐藏时全面暂停小海狸桌宠、空间助手小幽灵、行内 GIF 动图重绘与 `style.json` 定时轮询，实现后台 0 FPS 静默挂起；切回窗口后自动恢复。
- **小海狸智能唤醒与 0 FPS 深度睡眠**：窗口前台空闲时，小海狸动画改为按关键帧精准调度等待时间，并在进入睡眠 2 分钟后彻底切入 0 FPS 深度睡眠状态（不再持续刷新粒子与帧率），点击轻戳即可立刻唤醒互动。

#### 原生 Mermaid 时间线图（timeline）

- **纯 Go 原生 `timeline` 渲染（[#193](https://github.com/Ciao1019/ArcMD/issues/193)）**：Mermaid 排版与 SVG 导出引擎新增时间线图支持，完整支持 `title`、YAML frontmatter 标题、多阶段 `section` 分组、单行与多行 `: 事件`、长文本自动换行以及浅色/深色主题调色板。
- **全链路编辑与助手协同**：`/` 斜杠菜单与文档插入菜单新增「时间线图」快捷插入，空间助手回复中的时间线图表卡片与预览同样原生支持。

#### 代码块语言搜索与粘贴自动格式化

- **可搜索代码块语言选择器**：点击代码块右上角语言胶囊弹出带搜索框的磨砂语言菜单，支持中英文名称与常见别名模糊检索、方向键/<kbd>Enter</kbd> 键盘选择，以及直接输入并应用自定义语言名称。
- **粘贴代码自动格式化与手动格式化**：默认开启粘贴时按代码块语言自动整理缩进与排版（支持 Go、JSON/JSONC、HTML、XML、CSS、SQL、YAML、Markdown 及常见类 C 花括号语言；按住 <kbd>Shift</kbd> 粘贴可保留原文，或在「设置 › 通用 › 粘贴代码时自动格式化」关闭）；代码块菜单同步提供「格式化代码」手动触发项。

### 更多改进与修复

- **折叠块多行与富文本粘贴修复（[#199](https://github.com/Ciao1019/ArcMD/issues/199)）**：修复在折叠块（`toggle`）标题或内部粘贴多行纯文本、Markdown、HTML 富文本、代码块、列表、标题、表格与图片时缩进丢失、层级错乱或无法整体收起的问题；同步优化空间主题与菜单选中高亮配色一致性。
- **玻璃菜单、侧边栏与数据库交互打磨**：统一玻璃菜单滑动高亮与子菜单父项悬停高亮，指针移出面板或掠过禁用项时不再出现文字颜色与胶囊错位；修复侧边栏点击行聚焦时闪烁原生 FocusRing 的问题；修复多维数据库卡片点击内部复选框误打开记录、表格横向滚动时冻结合并表头免重建，并在卡片与表格右键菜单新增「复制标题」。
- **独立子窗口与跨平台稳定性**：独立文档窗口支持响应式响应系统浅/深色切换与标题栏避让，关闭子窗口不再影响主窗口定时器唤醒；Windows 端 WinRT PDF 渲染迁移至独立 MTA 工作线程，避免抢占主线程导致 OLE 剪贴板与拖拽失效；修复只读更新日志响应设置/缩放变更以及大纲跳转与滚动夹紧边界问题。

### 已解决的社区 Issue

| Issue | 模块 | 说明 |
| --- | --- | --- |
| [#198](https://github.com/Ciao1019/ArcMD/issues/198) | 性能与功耗 | 修复 Linux Wayland 等平台窗口空闲或后台时主线程持续高占用问题，实现后台与深度睡眠 0 FPS 零重绘 |
| [#197](https://github.com/Ciao1019/ArcMD/issues/197) | 性能与内存 | 迁移至 MyGo v1.0.0-beta.4 响应式更新模型并治理后台轮询与重绘，显著抑制 CPU 与内存异常波动 |
| [#195](https://github.com/Ciao1019/ArcMD/issues/195) | 长文档滚动 | 优化十万字文档虚拟化预算排版、O(1) 块索引与假表格动画防误触，消除下半段连续滚动卡顿 |
| [#193](https://github.com/Ciao1019/ArcMD/issues/193) | Mermaid 图表 | 原生支持 Mermaid `timeline` 时间线图（含多阶段 `section`、标题、亮暗主题与快捷插入） |
| [#199](https://github.com/Ciao1019/ArcMD/issues/199) | 编辑器与主题 | 修复折叠块多行/富文本粘贴缩进与收起异常，优化空间主题强调色（已随本版发布） |

> 感谢 `@expoli`、`@leqq00`、`@nico-0131`、`@hmpgithub`、`@vteuem` 对本版本的深入排查、复现视频与体验反馈！

<details>
<summary>下载与安装说明</summary>

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性。macOS `.dmg`、Windows `.exe`/`.zip` 与 Linux `.tar.gz` 便携安装支持应用内签名自动更新；Linux `.deb` 与 Arch Linux `.pkg.tar.zst` 由系统包管理器管理，请通过 `dpkg`/`apt` 或 `pacman` 升级。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

</details>

## 0.7.0
<!-- arcmd-release: icon=🦫 cover=gradient:forest -->

本次更新带来 **内置网页剪藏（从网页链接导入）**、**多帧动画小海狸陪伴伙伴**、**空间助手历史对话与多模态能力升级**，以及 **全新空间书桌主页与界面精简**；同时完善了按文档分层的附件目录体系（[#183](https://github.com/Ciao1019/ArcMD/issues/183)），并解决了 [#160](https://github.com/Ciao1019/ArcMD/issues/160)、[#163](https://github.com/Ciao1019/ArcMD/issues/163)、[#178](https://github.com/Ciao1019/ArcMD/issues/178)、[#182](https://github.com/Ciao1019/ArcMD/issues/182)、[#185](https://github.com/Ciao1019/ArcMD/issues/185) 与浅灰字体色渲染（[#114](https://github.com/Ciao1019/ArcMD/issues/114)）等多项社区反馈。

### 重点更新

#### 内置网页剪藏（从网页链接导入）

- **免插件直接剪藏网页（[#178](https://github.com/Ciao1019/ArcMD/issues/178)）**：在「新建」面板新增「从网页链接导入…」，输入或粘贴网页链接（或分享文本）即可通过内置 Defuddle 提取网页正文并转换为干净的 Markdown。
- **登录会话与配图本地化**：遇到需要登录或验证的站点时支持打开内置「ArcMD 剪藏浏览器」完成登录后继续提取；导入时支持勾选将网页配图下载到本地附件目录，并屏蔽本机与局域网地址以保障安全。

#### 内置小海狸伙伴与多帧动画

- **多帧动态陪伴（[#180](https://github.com/Ciao1019/ArcMD/pull/180)）**：内置多帧动画小海狸桌宠，随打字、回车、删除与空间助手状态实时互动反馈，闲暇时可贴边休息或小憩。
- **自由拖拽与一键开关**：支持拖动到窗口任意安全区域位置（或恢复默认角落），并可在设置与命令栏一键显示或隐藏。

#### 空间助手全面升级

- **历史对话抽屉与悬浮对话大纲**：新增左侧磨砂「历史对话」抽屉，支持按 7 天内 / 30 天内 / 更早分组、搜索、置顶与永久删除确认；对话右侧新增悬浮「对话大纲（TOC）」便于快速定位消息与回答。
- **写入权限策略与多模态识图**：在设置与会话中新增文档写入权限（「写入前询问」与「自动写入（仅危险操作确认）」，支持「本次会话允许」）；新增 `read_image` 工具，支持助手直接读取空间本地图片参与多模态问答。
- **Mermaid 图表卡片与时间线叙事**：助手回复中的 Mermaid 代码块支持图形/源码预览切换、一键插入当前文档或另存为手绘白板（`.excalidraw.svg`），并在调用工具前按时间线保留阶段说明文本。

#### 空间书桌主页改版与界面精简

- **全新空间书桌主页（[#178](https://github.com/Ciao1019/ArcMD/issues/178)、[#187](https://github.com/Ciao1019/ArcMD/pull/187)）**：重构空间主页为问候头、可折叠「写作足迹」热力图（支持今日 / 本周 / 本月与按日筛选）、「最近编辑」文档卡片与「文件夹近况」展开抽屉；修复空间主页多行输入框直接按 <kbd>Enter</kbd> 无法提交的问题（[#187](https://github.com/Ciao1019/ArcMD/pull/187)）。
- **减少界面重复元素（[#178](https://github.com/Ciao1019/ArcMD/issues/178)）**：移除侧边栏空间名称旁的重复「快速新建」按钮，并将底部「+ 新建」槽位在列表溢出时固定在滚动区底部；同步精简 EPUB 与 PDF 阅读器右上角重复的章节/目录/查找控件。

#### 附件二级子目录、自定义目录名与截图命名

- **按文档分层存放附件（[#183](https://github.com/Ciao1019/ArcMD/issues/183)）**：新增「文档旁的 `assets/文档名`」附件存放模式，同级保留单一 `assets/` 入口的同时按文档名隔离；空间级指定附件目录支持勾选「按文档名建子目录」，跨子目录出现同名文档时自动加父目录前缀或序号消歧。
- **自定义默认目录名与时间戳截图**：支持自定义文档旁默认附件目录名称（留空为 `assets`）；剪贴板粘贴图片改为本地时间戳 `YYYYMMDD-HHMMSS.png/.gif` 命名；移动、重命名、同目录复制、最近删除恢复及孤儿附件清理（含自动移除变空子目录）均已完整支持。

### 更多改进与修复

- **表格末尾退出与下方新增段落（[#182](https://github.com/Ciao1019/ArcMD/issues/182)、[#185](https://github.com/Ciao1019/ArcMD/issues/185)、[#188](https://github.com/Ciao1019/ArcMD/pull/188)）**：在文档末尾表格最后一行按 <kbd>↓</kbd>、空白末行连续按回车、点击表格下方区域或「+ 点击添加段落」按钮即可退出表格并在下方新建正文段落，同步完善 <kbd>Cmd/Ctrl+Enter</kbd> 行为。
- **Windows 标题栏窗口控制按钮对齐与 Snap Layouts（[#160](https://github.com/Ciao1019/ArcMD/issues/160)、[#181](https://github.com/Ciao1019/ArcMD/pull/181)）**：重绘 Windows 客户端窗口控制按钮并统一垂直居中与右边距，保留原生圆角阴影、顶边缩放与 Windows 11 Snap Layouts（弹窗或菜单遮挡顶栏时自动屏蔽）。
- **文档内与跨文档 `#标题` 锚点跳转（[#179](https://github.com/Ciao1019/ArcMD/pull/179)）**：点击 `#heading` 或 `doc.md#heading` 链接时自动滚动定位到对应标题并展开已折叠章节，随后关闭链接浮层。
- **Mermaid 复杂子图布局重构（[#163](https://github.com/Ciao1019/ArcMD/issues/163)、[#184](https://github.com/Ciao1019/ArcMD/pull/184)）**：分离存在外部连线的同级嵌套子图并分散通道折线，消除子图框重叠。
- **编辑器交互、浅灰字体色与渲染性能（[#171](https://github.com/Ciao1019/ArcMD/pull/171)、[#177](https://github.com/Ciao1019/ArcMD/pull/177)）**：保留 Markdown 中手写的浅灰色 HTML 文字颜色（如 `#D8D8D8`，关联 [#114](https://github.com/Ciao1019/ArcMD/issues/114)）；优化代码卡片高亮保持、行内 TeX 源码浮层横向滚动与 `$` 锚定、Mermaid 首击选中再展开及空间切换防重复排版；新增 SVG 离屏预栅格化（浅/深色自适应与像素对齐）与白板适配缓存，并修复跨行选区的行内样式交集判定。

### 已解决的社区 Issue

| Issue | 模块 | 说明 |
| --- | --- | --- |
| [#185](https://github.com/Ciao1019/ArcMD/issues/185) / [#182](https://github.com/Ciao1019/ArcMD/issues/182) | 表格编辑 | 支持方向键 <kbd>↓</kbd>、空白末行连按回车与点击下方区域退出末尾表格并新建段落（[#188](https://github.com/Ciao1019/ArcMD/pull/188)） |
| [#183](https://github.com/Ciao1019/ArcMD/issues/183) | 附件管理 | 支持 `assets/文档名` 二级子目录、自定义默认目录名与时间戳截图命名 |
| [#178](https://github.com/Ciao1019/ArcMD/issues/178) | 界面与剪藏 | 移除侧边栏与阅读器重复控件、内置网页链接剪藏导入、改版空间书桌主页 |
| [#163](https://github.com/Ciao1019/ArcMD/issues/163) | Mermaid | 进一步修复外部互连的同级嵌套子图布局重叠与通道折线（[#184](https://github.com/Ciao1019/ArcMD/pull/184)） |
| [#160](https://github.com/Ciao1019/ArcMD/issues/160) | Windows 界面 | 对齐 Windows 标题栏窗口控制按钮并完整支持 Snap Layouts（[#181](https://github.com/Ciao1019/ArcMD/pull/181)） |
| [#114](https://github.com/Ciao1019/ArcMD/issues/114) | 字体颜色 | 修复 Markdown 手写浅灰色 HTML 文字颜色被过滤的问题（[#177](https://github.com/Ciao1019/ArcMD/pull/177)；独立改色按钮持续跟踪） |

> 感谢 `@tajiaoyezi`（[#181](https://github.com/Ciao1019/ArcMD/pull/181)、[#188](https://github.com/Ciao1019/ArcMD/pull/188)）、`@XGrin`（[#177](https://github.com/Ciao1019/ArcMD/pull/177)、[#179](https://github.com/Ciao1019/ArcMD/pull/179)、[#186](https://github.com/Ciao1019/ArcMD/pull/186)、[#187](https://github.com/Ciao1019/ArcMD/pull/187)）、`@DevilGenius`（[#171](https://github.com/Ciao1019/ArcMD/pull/171)）以及 `@madsteed`、`@gnehzh`、`@05chenwen`、`@Aqiuseven` 对本版本的贡献与反馈！

<details>
<summary>下载与安装说明</summary>

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性。macOS `.dmg`、Windows `.exe`/`.zip` 与 Linux `.tar.gz` 便携安装支持应用内签名自动更新；Linux `.deb` 与 Arch Linux `.pkg.tar.zst` 由系统包管理器管理，请通过 `dpkg`/`apt` 或 `pacman` 升级。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

</details>

## 0.6.1
<!-- arcmd-release: icon=✨ cover=gradient:sea -->

本次更新将空间问答升级为 **读写一体空间助手**，带来 **全新 `arcmd` CLI 与交互式 `arcmd shell` TUI**，并将更新日志收进应用内只读单版本阅读；同时解决了 [#163](https://github.com/Ciao1019/ArcMD/issues/163)、[#165](https://github.com/Ciao1019/ArcMD/issues/165)、[#167](https://github.com/Ciao1019/ArcMD/issues/167)、[#168](https://github.com/Ciao1019/ArcMD/issues/168)、[#169](https://github.com/Ciao1019/ArcMD/issues/169) 与 [#170](https://github.com/Ciao1019/ArcMD/issues/170) 六项社区反馈。

### 重点更新

#### 读写一体空间助手

- **助手 / 仅问答双模式**：可在面板顶栏或命令栏一键切换只读检索问答与读写助手模式，支持按空间持久化对话记录（`SessionStore`）与拖动调整面板宽度（`assistantWidth`）。
- **10 类内置工具与可撤销卡片**：覆盖文档创建/编辑/整理、今日笔记、待办清单、知识图谱、属性编辑、白板绘制、多维数据库、版本历史与导出；写入动作以可撤销结果卡片呈现，高危操作在流内确认后执行。
- **选区快捷协作**：在正文选中文本右键可直接使用「交给助手」（润色、改写、翻译、总结、提问），命令栏同步新增对应快捷动作。

#### 命令行工具与交互式 TUI

- **全新 `arcmd` CLI**：采用 Obsidian 风格 `key=value` 语法与实时 IPC / 离线直写双模式，覆盖空间、文档、今日笔记、搜索、待办、标签图谱、属性、模板、历史、导出与插件等 13 大类命令。
- **交互式 `arcmd shell` TUI**：支持原生终端行编辑、实时自动补全、历史记录持久化与非 TTY 管道模式，并提供 Shell 补全脚本与「设置」内免 cgo 一键安装/卸载到 `PATH`。
- **本机 MCP 扩展与 PATH 优先解析（[#165](https://github.com/Ciao1019/ArcMD/issues/165)、[#166](https://github.com/Ciao1019/ArcMD/pull/166)）**：`arcmd mcp` 新增 `doc_daily`、`doc_tasks`、`doc_graph`、`doc_properties` 与 `doc_history_export` 五项工具；`SKILL.md` 优先从 `PATH` 解析 `arcmd` 可执行文件。

#### 图片右键菜单重构与附件清理

- **完整图片上下文操作（[#167](https://github.com/Ciao1019/ArcMD/issues/167)）**：块级与行内图片统一新增尺寸预设、左/中/右对齐、顺/逆时针 90° 与 180° 旋转、水平/垂直翻转、复制图片/绝对路径/Markdown、另存为、用默认应用打开、重新加载、单图上传图床、远程图片下载到本地及删除移至废纸篓。
- **清理未引用附件**：命令栏新增「清理未引用附件…」，一键扫描并清理当前空间孤立的图片与附件文件。

#### 共享目录空间与阅读位置记忆

- **本地 / 共享文件夹就地挂载（[#168](https://github.com/Ciao1019/ArcMD/issues/168)）**：在「设置 › 空间 › 打开文件夹…」可直接将本地或共享目录打开为空间（不拷贝文件），支持更换目录、手动刷新与目录不可访问重试。
- **版本历史外置**：可将空间版本快照移至 ArcMD 数据目录（`spaces.json` 升至 v13，向后兼容），避免污染共享文件夹与 Git 仓库。
- **跨格式阅读位置记忆（[#170](https://github.com/Ciao1019/ArcMD/issues/170)）**：自动记录并恢复 Markdown（含源码模式）、EPUB、PDF、HTML 与 MDZ 文档的章节、页码与滚动位置（`reading-positions.json`）。

### 更多改进与修复

- **应用内只读单版本更新日志**：将 `CHANGELOG.md` 嵌入应用；更新后点击侧边栏「新功能」、设置「更新日志」或命令栏「查看更新日志」，直接在主文档区以只读富文本展示当前版本日志。
- **「请作者喝杯咖啡」赞赏卡片**：在更新完成卡片与「设置 › 关于」新增微信赞赏码弹窗，适配浅色、深色与窄窗布局。
- **Mermaid 多层流程图布局重构（[#163](https://github.com/Ciao1019/ArcMD/issues/163)）**：优化多层节点放置与长跨度/汇合连线路由，避免边线穿越中间节点或遮挡标签。
- **代码区 `#标签` 与 `[[双链]]` 过滤（[#169](https://github.com/Ciao1019/ArcMD/issues/169)）**：排除代码块、行内代码、数学公式与 `<pre>`/`<code>`/`<kbd>` 内的误识别标签和双链，同步覆盖全文索引、重命名与数据库属性收集。
- **弹窗性能、云同步与 Sun Cycle 优化**：移除弹窗与空间书桌全窗口实时背景模糊以降低重绘开销；修复云同步 S3 307 重定向、`AttachmentsDir` 暴露、合并后排队同步与冲突基线保留；优化 Sun Cycle 昼夜过渡期天空明暗判定。

### 已解决的社区 Issue

| Issue | 模块 | 说明 |
| --- | --- | --- |
| [#170](https://github.com/Ciao1019/ArcMD/issues/170) | 阅读器 | 持久记忆 Markdown、EPUB、PDF、HTML 与 MDZ 的阅读位置，切换文稿不丢失进度 |
| [#169](https://github.com/Ciao1019/ArcMD/issues/169) | 标签与双链 | 排除代码块、行内代码、公式与 `<pre>`/`<code>`/`<kbd>` 内的误识别标签与双链 |
| [#168](https://github.com/Ciao1019/ArcMD/issues/168) | 空间管理 | 支持就地打开本地或共享文件夹作为空间、更换目录，并支持版本历史外置 |
| [#167](https://github.com/Ciao1019/ArcMD/issues/167) | 图片编辑 | 重构块级与行内图片右键菜单，补齐对齐、尺寸、旋转翻转、复制与上传/本地化 |
| [#165](https://github.com/Ciao1019/ArcMD/issues/165) | 本机协同 | `SKILL.md` 优先从 `PATH` 解析 `arcmd`（[#166](https://github.com/Ciao1019/ArcMD/pull/166)），支持一键装入 `PATH` |
| [#163](https://github.com/Ciao1019/ArcMD/issues/163) | Mermaid | 重构多层流程图布局与连线路由，消除连线穿节点与标签重叠 |

> 感谢 `@expoli`（[#166](https://github.com/Ciao1019/ArcMD/pull/166)）以及 `@hmpgithub`、`@ArkURL`、`@JIeJ-bao`、`@madsteed` 对本版本的反馈与贡献。

<details>
<summary>下载与安装说明</summary>

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性。macOS `.dmg`、Windows `.exe`/`.zip` 与 Linux `.tar.gz` 便携安装支持应用内签名自动更新；Linux `.deb` 与 Arch Linux `.pkg.tar.zst` 由系统包管理器管理，请通过 `dpkg`/`apt` 或 `pacman` 升级。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

</details>

## 0.6.0
<!-- arcmd-release: icon=🌅 cover=gradient:dawn -->

> [!IMPORTANT]
> <span data-emoji="🚀"></span>本版本推出 **<mark>空间书桌（Space Desk）</mark>主页与 ActionMorph 快捷收集浮层**、**<span style="background-color:#D8E4FF" data-highlight="light-blue">24 小时天空时段渐变主题</span>（Sun Cycle）**、**随空间强调色和谐配色的彩色 `#标签` 徽章** 与 **手打 Markdown 图片语法即时渲染**；全面统一菜单、弹窗与按钮视觉体系（[#148](https://github.com/Ciao1019/ArcMD/pull/148)），升级底层框架至 **MyGo v0.11.1**（[#153](https://github.com/Ciao1019/ArcMD/pull/153)），并彻底修复 GIF 全链路播放（[#162](https://github.com/Ciao1019/ArcMD/pull/162)）、macOS 空格输入（[#158](https://github.com/Ciao1019/ArcMD/pull/158)）与 Windows NTFS Junction 启动问题（[#154](https://github.com/Ciao1019/ArcMD/pull/154)）。

<div class="arcmd-columns" data-widths="50,50" style="display:flex;gap:24px">

<div class="arcmd-column" style="flex:50;min-width:0">

### 空间书桌与 Sun Cycle

按 <kbd>Cmd/Ctrl+H</kbd> 进入空间主页，聚合统计、热力图、文档预览与快捷速记浮层；全新「时段渐变」随本地时间在一天十色天空渐变间平滑流转。

</div>

<div class="arcmd-column" style="flex:50;min-width:0">

### 彩色 `#标签` 与视觉统一

在 OKLab / OKLCH 空间自动推导 6 组 WCAG AA 对比度和谐色槽，并全面统一应用内的菜单、弹窗、按钮与空间强调色体系。

</div>

</div>

### 新功能与主题升级

- **空间书桌（Space Desk）主页与快捷收集浮层**：为普通空间新增「空间书桌」主页视图（<kbd>Cmd/Ctrl+H</kbd> 与命令栏入口），聚合空间统计、热力图、文档预览卡片、海狸插画与随空间配色的磨砂玻璃层；右下角 ActionMorph 浮层支持快速记入今日笔记、新建文档/白板与直接发起空间问答，并与编辑器复用同一套今日笔记解析逻辑，文件变化时自动刷新索引。
- **24 小时天空时段渐变主题（Sun Cycle）**：空间主题卡片外观新增「时段渐变」模式（一天十色 4-stop 天空渐变），随本地时间平滑过渡，并作为首次运行默认 `Personal` 空间的初始主题；手动修改颜色或外观模式时自动切回自定义主题（`spaces.json` 升至 v12，向后兼容旧数据）。
- **随空间主题和谐配色的彩色 `#标签` 徽章**：基于当前空间强调色在 OKLab / OKLCH 空间自动推导 6 组满足 WCAG AA 对比度的和谐色槽，按根标签名确定性着色（如 `#工作/2026` 与 `#工作` 共用同色系），并同步适配正文点击命中区域与矢量 PDF 导出。
- **手打 Markdown 图片语法即时渲染**：在正文中直接输入 `![alt](路径或链接)`（支持括号自动配对、粘贴 URL、输入法确认 `)` 或回车）时自动编译为行内或块级图片。
- **侧边栏右键复制相对路径与绝对路径（[#159](https://github.com/Ciao1019/ArcMD/pull/159)）**：在侧边栏文件、文件夹、多选行与收藏磁贴的右键菜单中新增「复制相对路径」与「复制绝对路径」，支持跨空间收藏、外部目录空间与内置外部空间，直接写入系统纯文本剪贴板并弹出 Toast（多选按侧边栏显示顺序去重并换行拼接）。
- **Markdown 换行符归一化与偏好设置（[#147](https://github.com/Ciao1019/ArcMD/pull/147)）**：导出与源码模式保存统一整篇文档换行符，避免 Windows 下 CRLF/LF 混合污染 Git diff；在「设置 › 通用 › 写作」新增「换行符」三段选择（自动 / LF / CRLF）。

### 界面与交互优化

- **菜单、弹窗与按钮统一风格与空间强调色（[#148](https://github.com/Ciao1019/ArcMD/pull/148)）**：菜单高亮、主按钮、设置开关与徽标统一采用当前空间强调色（深色外观自动压暗至 4.5:1 对比度），正文、数据库、PDF 与 EPUB 菜单保持一致；「⋯」菜单改用统一玻璃面板并将勾选移至行尾；全部弹窗统一为背景模糊压暗与空间色磨砂面板，46 处应用内按钮统一样式；优化菜单高亮滑块响应速度（80–120ms + 首帧 25% 提前量），子菜单切换改用纯淡入缩放消除面板位移拖影。
- **纸面配色预设与 `style.json` 底色切换开关**：当配置了 `style.json` 自定义纸面底色时，「设置 › 外观」新增「使用 `style.json` 中的纸面底色」开关，可在不丢失其余样式覆盖的情况下切回内置纸面预设。
- **白板点阵网格状态持久化**：白板场景模型新增 `gridModeEnabled` 字段，切换点阵网格开关后自动保存并在重载、恢复版本历史及空间书桌预览时保持一致（未显式设置过的旧白板默认保持显示）。

### 编辑器、动图与平台修复

- **<span style="background-color:#FFF67A" data-mark="highlight" data-mark-color="yellow">GIF 动图全链路播放修复</span>（[#162](https://github.com/Ciao1019/ArcMD/pull/162)）**：新增自适应 GIF 解码器（`DecodeGIFFrames`），大尺寸或超像素预算自动等比缩放，超过 300 帧完整合成后均匀采样并累加延时以保持真实播放速度与总时长；补齐 Lightbox 放大查看、文档封面及 HTML/EPUB 原生阅读器的动图播放，多帧动画跳过像素释放；修复微信 / QQ / 浏览器复制 GIF 粘贴时被拍扁为静态 PNG 的问题，并支持识别原始 `GIF8` 剪贴板数据保存为 `.gif`。
- **恢复 macOS 原生空格输入并保留 Markdown 尾随空格（[#158](https://github.com/Ciao1019/ArcMD/pull/158)）**：修复升级 MyGo v0.11.1 后 macOS 编辑态吞掉 <kbd>Space</kbd> / <kbd>Shift+Space</kbd> 的问题，只读模式仍保留空格翻页；重新打开 Markdown 文档时保留段落、标题、列表、引用等块的字面尾随空格。
- **标题常规字重与加粗区分，换行恢复常规正文（[#156](https://github.com/Ciao1019/ArcMD/pull/156)）**：标题默认字重调整为常规（400），使显式加粗（600）在中英文与混排标题下清晰可辨；在加粗标题末尾按 <kbd>Enter</kbd> 新起正文时恢复常规字重。
- **标题行首按 <kbd>Enter</kbd> 在上方插入正文段（[#155](https://github.com/Ciao1019/ArcMD/pull/155)）**：在非空标题首字前按回车时在上方插入正文段落，保留原标题的 ID、格式与折叠状态（若上方章节处于折叠状态则自动展开）。
- **升级底层框架至 MyGo v0.11.1（[#153](https://github.com/Ciao1019/ArcMD/pull/153)）**：适配数据库属性弹出层行为，并将打包应用的启动与运行时崩溃日志统一写入配置目录同一文件。
- **支持 Windows NTFS Junction 路径并报告致命启动错误（[#154](https://github.com/Ciao1019/ArcMD/pull/154)）**：通过 `go.mod` 设置 `godebug winsymlink=0` 与 Windows 路径解析兜底解决用户目录经过 NTFS junction 时启动失败的问题，并修复 Windows GUI 构建下致命启动错误静默退出的问题。
- **Linux 系统包管理器安装的自动更新保护**：自动识别 `.deb` / Arch Linux `.pkg.tar.zst` 系统包安装及目录布局不兼容场景，禁用应用内自更新并提示通过 `dpkg`/`apt` 或 `pacman` 升级，同步更新中英文 README 与构建文档。

> [!TIP]
> <span data-emoji="💛"></span>特别感谢 **`@tajiaoyezi`**（[#147](https://github.com/Ciao1019/ArcMD/pull/147)、[#154](https://github.com/Ciao1019/ArcMD/pull/154)、[#159](https://github.com/Ciao1019/ArcMD/pull/159)、[#162](https://github.com/Ciao1019/ArcMD/pull/162)）对本版本的贡献！

<details>
<summary>下载与安装说明</summary>

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性。macOS `.dmg`、Windows `.exe`/`.zip` 与 Linux `.tar.gz` 便携安装支持应用内签名自动更新；Linux `.deb` 与 Arch Linux `.pkg.tar.zst` 由系统包管理器管理，请通过 `dpkg`/`apt` 或 `pacman` 升级。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

</details>

## 0.5.7

本版本大幅增强 **原生 TeX 公式排版、源码交互与 PDF / OMML 导出**（[#107](https://github.com/Ciao1019/ArcMD/pull/107)，感谢 `@DevilGenius`），新增可选 **CodeGlance 风格文档小地图**（[#133](https://github.com/Ciao1019/ArcMD/pull/133)，感谢 `@GGK911`），打磨 **块插入与独立公式防误触交互**（[#143](https://github.com/Ciao1019/ArcMD/pull/143)，感谢 `@DevilGenius`）与 **右上角「更多」子菜单自适应宽度**（[#138](https://github.com/Ciao1019/ArcMD/pull/138)，感谢 `@expoli`）；同时完成 **超长文档打开与滚动编辑性能优化**（[#136](https://github.com/Ciao1019/ArcMD/pull/136)）及 **大工作区搜索快照与提取缓冲释放加固**（[#142](https://github.com/Ciao1019/ArcMD/pull/142)），支持 **OpenCode Go 会话请求头与客户端标识**（[#128](https://github.com/Ciao1019/ArcMD/issues/128)）与 **`.mdz` 归档符号链接安全跳过**（[#145](https://github.com/Ciao1019/ArcMD/pull/145)，感谢 `@kylemwhite`），并彻底修复 **打开或启动恢复白板时的主线程卡死问题**（[#144](https://github.com/Ciao1019/ArcMD/pull/144)）。

### 新功能与排版升级

- **原生 TeX 渲染、编辑与外部 Markdown PDF 导出增强（[#107](https://github.com/Ciao1019/ArcMD/pull/107)）**：内嵌 `KaTeX_AMS` 与 `KaTeX_Size1` 字体（通过 TTC 批量懒注册），支持 `\leqslant` / `\geqslant`、`∬` / `∭` / `∮`、AMS 空集 `∅`、规范化竖线 `∣` / `∥` 及 `\notin`；新增 `\overbrace` / `\underbrace` / `\overbracket` / `\underbracket`、`\overset` / `\underset` / `\stackrel`、伸缩箭头、`\substack`、`\pmod` / `\mod` / `\pod` / `\bmod`，以及 `\begin{array}` 列对齐、`*{n}{...}` 重复列、`@{...}` 自定义列距（含负间距安全钳制）与实/虚分隔线，并同步适配 Word `.docx` 原生 OMML 公式导出（含堆叠关系符算子边界识别）；高定界符改用平滑矢量三次贝塞尔轮廓绘制，按实际字形 ink 边界定位重音、分数线与根号横线，并限制 `\tag` 递归嵌套深度；外部 Markdown 导出 PDF 时直接写回原文件旁、快照隔离解析相对图片并自动防重名编号。
- **可选 CodeGlance 风格文档小地图（[#133](https://github.com/Ciao1019/ArcMD/pull/133)）**：在「设置 › 外观」、命令栏与自定义快捷键（支持独立文档窗口）新增文档小地图开关（默认关闭）；基于现有块几何生成固定 600 行归一化文档缩略条与视口滑块，点击或拖动即可快速跳转且不抢夺编辑器焦点，窄窗口自动退让，并与右侧大纲面板、查找替换浮层、打字机滚动及窗口高度调整无缝协同。
- **OpenCode Go 会话请求头与 `User-Agent` 支持（[#128](https://github.com/Ciao1019/ArcMD/issues/128)）**：针对 `opencode.ai` 及其子域名自动附带每会话稳定的 `x-opencode-session` 请求头（覆盖 Chat Completions 与 Responses 协议，问答面板多轮追问复用同一 `ses_...` ID、新建对话时重置），并为所有模型请求统一携带 `User-Agent: ArcMD/<version>`。

### 界面与防误触优化

- **块间点击与独立公式激活防误触优化（[#143](https://github.com/Ciao1019/ArcMD/pull/143)）**：移除相邻封闭块之间的隐式悬停插入热区（保留文末「+ 点击添加段落」），块左侧悬停「+」点击后直接新建并聚焦空段落而不自动弹出 `/` 菜单（块手柄菜单「在下方添加」仍打开菜单）；独立公式块（`$$...$$`）首次左键单击仅高亮选中公式预览，再次单击、双击或按 `Enter` 才展开 TeX 源码栏，右键公式预览或源码框不再意外展开或收起源码面板。
- **「更多」菜单级联子菜单自适应宽度（[#138](https://github.com/Ciao1019/ArcMD/pull/138)）**：右上角「⋯」菜单的「导出」与「导入数据」等子菜单改为基于 `MinWidth` 自适应内容宽度，消除中英文长菜单项被截断为省略号的问题。

### 性能、内存与关键修复

- **白板打开与启动恢复卡死修复（[#144](https://github.com/Ciao1019/ArcMD/pull/144)）**：将白板工作区反向链接与嵌入引用扫描移出每帧绘制路径，仅在用户点开右上角「关联文档」浮层时在后台异步按需扫描并缓存快照，彻底消除大工作区下打开独立/内嵌白板或启动恢复白板时的界面冻结。
- **超长文档打开与编辑性能优化（[#136](https://github.com/Ciao1019/ArcMD/pull/136)）**：合并 Markdown 块内联解析以消除重复扫描，加速超长文档首次打开；跳过非悬停有序列表标记排版、静止表格的行列位移查找及普通行的章节嵌入遍历，并缓存代码块顶栏按钮文字宽度。
- **大工作区内存释放加固（[#142](https://github.com/Ciao1019/ArcMD/pull/142)）**：索引阶段通过 `strings.Clone` 阻断图标与短摘要对整篇源文件缓冲区的引用保留，限定全文搜索返回切片容量，并以轻量版本号（`liveRevision`）替代页脚和命令栏对旧搜索索引快照的强引用持有，确保后台置顶文档不会拖住已过期的旧索引。
- **`.mdz` 归档符号链接条目安全跳过（[#145](https://github.com/Ciao1019/ArcMD/pull/145)）**：对齐 MDZip v1.2.0 规范 §13.1（`T-017`），遇到符号链接或特殊文件系统节点条目时在完成路径语法安全校验后直接跳过并记录警告，既保证绝不跟随或暴露符号链接，又避免单个符号链接导致整份归档无法阅读。

### 贡献者

- 特别感谢 **`@DevilGenius`**（[#107](https://github.com/Ciao1019/ArcMD/pull/107)、[#136](https://github.com/Ciao1019/ArcMD/pull/136)、[#143](https://github.com/Ciao1019/ArcMD/pull/143)）、**`@GGK911`**（[#133](https://github.com/Ciao1019/ArcMD/pull/133)）、**`@expoli`**（[#138](https://github.com/Ciao1019/ArcMD/pull/138)）与 **`@kylemwhite`**（[#145](https://github.com/Ciao1019/ArcMD/pull/145)）对本版本的贡献！

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

## 0.5.6

本版本新增 **纯 Go 原生 Word（`.docx`）导出与长图片/白板 PNG 导出复制**（[#113](https://github.com/Ciao1019/ArcMD/issues/113)）、**大纲面板宽度/行高/缩进与左右位置自定义**（[#122](https://github.com/Ciao1019/ArcMD/issues/122)）、**Markdown 源码分栏预览双向编辑与双向定位高亮**，并合入了 **外部空间「清空并隐藏」**（[#124](https://github.com/Ciao1019/ArcMD/pull/124)，感谢 `@GGK911`）；同时重构 **白板箭头 Excalidraw 风格吸附与绑定体验**（[#119](https://github.com/Ciao1019/ArcMD/issues/119)）、升级 **`/` 斜杠菜单为 Liquid Glass 级联子菜单**，完成 **万级文件大工作区内存占用深度优化**（[#125](https://github.com/Ciao1019/ArcMD/issues/125)），并修复了大表格文档启动空指针闪退（[#121](https://github.com/Ciao1019/ArcMD/issues/121)）、嵌入 PDF/电子书/白板内联转全屏崩溃（[#116](https://github.com/Ciao1019/ArcMD/issues/116)）及粘贴富文本远程图片退化为超链接（[#117](https://github.com/Ciao1019/ArcMD/issues/117)）等关键问题。

### 新功能

- **纯 Go 原生 Word（`.docx`）与长图片 / 白板 PNG 导出（[#113](https://github.com/Ciao1019/ArcMD/issues/113)）**：新增纯 Go 零依赖 `.docx` 导出，支持标题与正文排版、列表、表格、本地及缓存图片、封面、Mermaid 图表、白板嵌入及原生 Word 公式（OMML）；新增「导出长图片…」（支持 PNG / JPEG、自动/浅色/深色主题、宽度预设与超长文档自动分片）与「复制为长图片」；白板文档同步新增「导出 PNG 图片」与「复制为 PNG 图片」，均已接入右上角「⋯ › 导出」菜单与命令栏。
- **大纲面板宽度、行高/缩进与左右位置可调（[#122](https://github.com/Ciao1019/ArcMD/issues/122)）**：常驻展开时可直接拖动大纲面板内侧边缘调整宽度（160–400 DIP，默认 248，双击分隔条或命令栏「目录：恢复默认宽度」还原，写入 `prefs.json` 的 `outlineWidth`）；在「设置 › 外观」与命令栏新增「目录行高」（紧凑 24/13px/缩进 8、标准 28/14px/缩进 12、舒适 34/14.5px/缩进 14，`outlineDensity`）与「目录位置」（左侧 / 右侧，`outlinePosition`）。
- **Markdown 源码分栏预览双向编辑与双向定位高亮**：源码模式「分栏预览」升级为左右双栏均可直接编辑并实时双向同步，支持双侧光标/块位置联动跟随，点击任意一侧时对侧对应文档块或源码行区间瞬时高亮提示。
- **外部空间支持「清空并隐藏」（[#124](https://github.com/Ciao1019/ArcMD/pull/124)）**：可在「设置 › 空间」、空间切换栏/资料库/空间 `•••` 菜单与命令栏一键清空并隐藏内置外部空间（仅移除引用与运行时状态，不删除原位置文件；保证至少保留一个普通空间，后续打开外部文件时再次出现）。

### 界面与交互优化

- **白板箭头吸附与绑定重构，对齐 Excalidraw 行为（[#119](https://github.com/Ciao1019/ArcMD/issues/119)）**：改为按图形真实轮廓计算吸附目标与缩放距离，引入 `FixedPoint` 与外缘（`orbit`）/ 内部（`inside`）双绑定模式（按住 `Alt` 强制内部绑定，按住 `Cmd`/`Ctrl` 临时禁用吸附）；新增边缘中点吸附提示点，多条平行箭头不再塌缩到同一中心点，支持直角折线箭头的按面绑定与同侧绕行；普通直线不再误触发吸附，轻点已绑定箭头不会因微小移动意外脱绑。
- **`/` 斜杠菜单 Liquid Glass 级联改版**：将斜杠 `/` 插入菜单升级为与正文右键菜单一致的紧凑 Liquid Glass 面板，提供顶部单行快捷插入条、30px 紧凑行、级联侧边子菜单（媒体与文档 / 图表与白板 / 数据库）与滑动高亮胶囊，并支持方向键跨子菜单导航。
- **HTML / EPUB / MDZ 悬停预览卡片防溢出**：修复侧边栏悬停预览 HTML / EPUB / MDZ 文档时，长摘录纵向溢出覆盖底栏元信息的问题，改为严格在缩略纸面内裁切并增加底部平滑淡出。

### 性能与内存优化

- **万级文件大工作区内存深度优化（[#125](https://github.com/Ciao1019/ArcMD/issues/125)）**：
  - **全文索引正文按需外置磁盘缓存（`search-cache.bin` v2）**：新增流式 `RefreshToCache`，当工作区索引总正文超过 4 MiB 时，在冷索引与启动加载阶段均不再将全部文档正文常驻内存，仅在内存中保留路径、图标、去重后的双链/标签元数据及字节偏移；全文搜索改为单缓冲顺序流式扫描（非命中文档零 string 分配），并通过按路径 `sync.RWMutex` 与 generation 校验保障 Windows 原子替换安全；大批量后台索引结束后立即调用 `debug.FreeOSMemory()` 归还峰值堆内存。
  - **零全库扫描的反向链接与标签查询**：页脚 `Backlinks` 与 `#标签` 列表改用索引阶段预提取的轻量元数据（`strings.Clone` 脱离原文缓冲）过滤，仅对实际命中的少数文档按需读取摘要片段，消除打开文档时的单帧数十 MB 临时分配。
  - **轻量单趟 Markdown 索引提取与主题样式帧级缓存**：重写 `ExtractMarkdownText` 为单趟线性文本与 frontmatter 图标提取，避免为每篇 Markdown 构造完整 AST 与富文本块树；在 `styleConfigState` 中按浅/深色缓存 `documentTheme` 与 `pageStyle`，消除 `App.View` 每帧重复构造配色表产生的持续堆分配。

### 关键修复与稳定性加固

- **大文档表格虚拟化启动闪退修复、崩溃日志与启动保护（[#121](https://github.com/Ciao1019/ArcMD/issues/121)）**：修复引用高亮块（如 `> [!NOTE]`）嵌套表格等复合块导致的块结构异常，在表格虚拟化延迟布局、物化、行索引重建及缓存回收路径补全 `leaf.Block == nil` 防护与失效索引自愈，并禁止分栏内表格走延迟虚拟化；启动时通过 `debug.SetCrashOutput` 将未捕获 panic 写入配置目录 `crash.log`，并新增 `startup.pending` 启动恢复哨兵，避免单篇异常文档导致启动即闪退的死循环。
- **嵌入 PDF / 电子书 / 白板内联浏览转全屏崩溃修复（[#116](https://github.com/Ciao1019/ArcMD/issues/116)）**：修复点击「内联浏览」后再点「全屏阅读 / 放大画布」时，内联阅读器与全屏弹窗在同一渲染帧重复挂载并共享滚动句柄导致的崩溃，改为在下一帧内联组件卸载后再挂载全屏视图。
- **富文本粘贴远程图片还原与错误文案修正（[#117](https://github.com/Ciao1019/ArcMD/issues/117)）**：修复从网页或其他应用粘贴富文本 HTML 时，远程 `<img>` / `<picture>`（含无扩展名的 UUID 链接、`data-src` 懒加载图及段落/表格内的行内图片）被降级为普通超链接的问题，现在会正确导入为图片块/行内图片并直接加载显示，同时更新网络图片加载失败提示文案。

### 贡献者

- 特别感谢 **`@GGK911`**（[#124](https://github.com/Ciao1019/ArcMD/pull/124)）对本版本的贡献！

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

## 0.5.5

本版本新增 **Obsidian 风格 Markdown 章节嵌入与标题补全**（[#110](https://github.com/Ciao1019/ArcMD/pull/110)，感谢 `@imeilige`）、**每文档同名 `.assets` 专属附件目录**（[#108](https://github.com/Ciao1019/ArcMD/issues/108)）与 **新空间默认目录配置和文件夹一键导入**（[#106](https://github.com/Ciao1019/ArcMD/issues/106)）；同时合入 **Liquid Glass 菜单高亮胶囊平滑滑行与离开即清交互**（[#115](https://github.com/Ciao1019/ArcMD/pull/115)，关闭 [#105](https://github.com/Ciao1019/ArcMD/issues/105)，感谢 `@tajiaoyezi`），完成 **全套 Liquid Glass 浮层菜单、右上角「更多」面板、设置窗口与隐藏收藏/主题取色重构**（[#109](https://github.com/Ciao1019/ArcMD/issues/109)），重做 **Markdown 源码模式精确行级光标定位与视口居中**，并针对长图文档、大型展开侧边栏与全文搜索缓存完成了新一轮 **内存占用与响应速度优化**（[#112](https://github.com/Ciao1019/ArcMD/issues/112)）。

### 新功能

- **Markdown 章节嵌入与标题补全（[#110](https://github.com/Ciao1019/ArcMD/pull/110)）**：支持在独立段落使用 `![[笔记#标题]]`、`![[路径/笔记.md#标题]]` 与 `![[笔记#标题|别名]]` 只读嵌入目标标题及其子章节（直至下一个同级或更高级标题）；输入 `![[` 自动补全已有文档、输入 `#` 补全 1–6 级标题（支持含点号文件名如 `2026.11.30.md`、`Source.v2.md` 及关闭自动括号配对时的连续补全）；实时读取驻留文档的富文本/源码未保存修改，支持点击来源跳转标题与在文件夹中显示、源相对资源解析、重命名/移动/复制联动、思维导图渲染与同步/远程缓存矢量 PDF 导出，并在 `.mdz` 导出、图床迁移与命令栏裁剪图片中正确排除章节引用。
- **每文档独立 `<文档名>.assets` 附件目录（[#108](https://github.com/Ciao1019/ArcMD/issues/108)）**：在空间右键「附件目录」菜单中新增「文档同名的 `.assets`」模式，粘贴、拖入、浏览器剪藏、文档重命名、移动、跨空间复制、移入废纸篓与恢复以及 MCP/CLI 均全链路联动维护同名 `.assets` 目录及引用路径。
- **新空间默认位置配置与文件夹导入（[#106](https://github.com/Ciao1019/ArcMD/issues/106)）**：在「设置 › 工作区」支持自定义并重置新空间的默认父目录；新建空间选择已有文件夹时自动填充空间名并直接挂载；支持直接向侧边栏或正文拖入文件夹导入（带一键撤销）以及通过命令栏「导入文件夹…」批量导入。

### 界面与交互优化

- **Liquid Glass 菜单高亮胶囊平滑滑行与离开即清（[#115](https://github.com/Ciao1019/ArcMD/pull/115)）**：为顶部「更多」面板及子菜单、正文右键菜单、输入框编辑菜单、侧边栏/工具栏菜单、多维数据库 9 视图菜单与思维导图菜单统一引入每面板共享的高亮胶囊滑动引擎；相邻项以 90ms 三次缓出连续滑行，远距跨项按距离自适应至 140ms 四次缓出平滑过渡，常规强调色、危险红与子菜单父行降亮通过预乘 RGBA 平滑混色，滚动同步不滞后；新增指针悬停归属管理，移入置灰禁用项、分隔线或菜单外部时立即清除残留高亮，同时保持键盘方向键导航、已展开子菜单父项锚定、系统「减弱动态效果（ReduceMotion）」即时切换及空闲零 CPU 占用。
- **Markdown 源码模式精确行级光标定位与视口居中**：切换富文本 ⇄ Markdown 源码时，改用解析器直接记录的原文精确字节区间（`MarkdownSourceMap`）与 `SourceAnchor` 锚点，彻底修复遇到紧凑表格（`|a|b|`）、`*`/`+` 列表、`_斜体_`、`__粗体__`、`~~~` 与未闭合代码块/公式块、无空格引用、HTML 表格、CRLF 换行、重复段落或带 YAML Frontmatter 的首块时切入源码退回第一行的问题；支持精确定位到代码块具体行与列、表格行与单元格、分栏子块、折叠块子项、提示块与多行软换行段落，识别块级选区及大纲/书签跳转目标，进入源码模式后自动将目标行置于视口上三分之一处，并为源码分栏实时预览缓存源码映射以保持 120 Hz 流畅同步。
- **侧边栏隐藏收藏对齐、空间主题取色与「更多」面板重构（[#109](https://github.com/Ciao1019/ArcMD/issues/109)）**：关闭收藏空状态卡片且无收藏文档时，空间标题栏与正文卡片顶部平齐，向上拖动文档至顶栏仍可唤出「添加到收藏」放置条；重构空间主题浅色连续提亮与深色饱和度/强度曲线，消除色轮拖动时的明度突跳并使深色模式取色圆点与实际外壳色彩一致；将右上角「更多」弹窗重构为紧凑的 Liquid Glass 面板（支持内联页面缩放步进与快捷视图切换）。
- **设置窗口重构与编辑器 Liquid Glass 浮层菜单**：全面升级设置窗口视觉层次与品牌标识，新增「快捷键」实时模糊搜索与分组视图；将斜杠 `/` 菜单、块操作菜单、选区浮动下拉菜单及双链/`@`/表情补全菜单统一升级为 Liquid Glass 样式，并为 Ray.so 代码块卡片各可点击控件补齐手型光标反馈。

### 性能与内存优化

- **图片按视口按需解码、显示降采样与后台自动回收**：新增轻量尺寸探测（`ProbeImage`），长图文档仅解码视口附近图片并按显示分辨率上限缩放内联静态图与 GIF 动图帧缓冲，打开图片裁剪器时按需无损加载原始分辨率像素；切换文档时自动回收后台驻留置顶文档的已解码位图与嵌入阅读器位图缓存，同时完整保留滚动位置、光标与撤销栈。
- **大型侧边栏文件树虚拟化、搜索缓存流式读写与零拷贝覆盖（[#110](https://github.com/Ciao1019/ArcMD/pull/110)、[#112](https://github.com/Ciao1019/ArcMD/issues/112)）**：展开包含数百篇文档的侧边栏目录时仅物化视口及缓冲区域的行，滚动时按需渲染；搜索缓存改为缓冲流式读写并复用解码缓冲，启动加载后主动释放初始缓冲；超过 512 KiB 的 Markdown 大文件改为流式提取索引并限制索引体积，未保存文档叠加层（`WithLive`）改为 `O(len(live))` 增量覆盖且不再克隆整库索引，搜索摘要片段改为零整文切片拷贝，同时降低长文页脚防抖阈值以减少输入抖动。
- **标题自动改名性能优化（[#110](https://github.com/Ciao1019/ArcMD/pull/110)）**：新建文档按标题自动改名时优先原地更新侧边栏文件树节点（无法原地更新时回退重新同步），并跳过未命名草稿首次改名的全库章节重链与重复目录遍历，显著缓解大型空间下输入标题时的卡顿。

### 贡献者

- 特别感谢 **`@imeilige`**（[#110](https://github.com/Ciao1019/ArcMD/pull/110)）与 **`@tajiaoyezi`**（[#115](https://github.com/Ciao1019/ArcMD/pull/115)）对本版本的贡献！

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

## 0.5.4

本版本修复了文档中**本机绝对路径图片**（含中文、连字符 `-`、空格及字面 `%` 字符）无法显示的问题，在保持空间相对路径安全边界不受影响的前提下，为正文、缩略图、PDF 导出与图片交互提供安全只读的绝对路径图片渲染与完整 Markdown/HTML 解析支持。

### 关键修复与安全加固

- **本机绝对路径图片安全只读渲染（`internal/app/document.go`、`app.go`、`external.go`、`imageactions.go`）**：新增只读图片显示解析链路 `resolveDisplayImage` / `localDisplayImageFile` / `readRegularImageFile`，支持 POSIX 绝对路径（`/...`）、空主机本地 `file:///...` URI 与 Windows 盘符路径（`C:/...`、`C:\...`），兼容中文、`-`、百分号编码与含字面 `%`（如 `50%-中文.png`）的文件名，完整接入正文渲染、缩略图预览、矢量 PDF 导出、在访达/资源管理器中显示与裁剪（裁剪结果仅写入当前空间 `assets/` 目录，不修改或删除外部源文件）；严格拒绝 UNC/网络共享与设备路径（`//server/...`、`\\server\...`、`\\?\...`、`\\.\...`、`file://host/...`）、NTFS 备用数据流、控制/NUL 字符、非常规文件（FIFO/目录/设备节点，`os.Stat` 先于 `os.Open` 防阻塞）、超过 64 MiB 的大文件及非图片文件。既有 `localImageFile` / `resolveSpaceImage` 严格空间边界保持不变，`.mdz` 导出、图床上传、文档链接跳转、文件移动/复制、多维数据库及非图片查看器均维持零额外暴露。
- **绝对路径、未转义空格与 Windows 路径图片解析与往返（`internal/editor/markdown.go`、`htmlexport.go`、`mdstyle.go`、`html.go`、`images.go`）**：支持块级图片、行内图片、HTML `<img>`/`<picture>` 与 Obsidian 嵌入语法（`![[/...]]`、`![[C:\...\图.png]]`）解析 POSIX 绝对路径、本地 `file:///...`、Windows `C:/...` 与 `C:\...`、中文、`-`、裸空格（如 `![说明](/Users/.../中文 - 截图.png)`）及字面 `%`；Markdown 导出自动以 `<...>` 包裹含空格目标并保持未改动文档的 `ImportSource` 无损往返；同时维持 `safeImageURL`、`safeLinkURL` 与 `safeHTMLURL` 严格策略，HTML 与 PDF 导出继续彻底阻断 `file://` 等危险协议泄漏。

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

## 0.5.3

本版本将全应用 50 余处右键菜单、弹出菜单与输入框编辑菜单统一升级为纯 Go **Liquid Glass 液态玻璃设计体系**（[#103](https://github.com/Ciao1019/ArcMD/pull/103)，感谢 `@tajiaoyezi`），推出 **Ray.so 风格代码块卡片与 120 Hz 平滑折叠/展开**（[#101](https://github.com/Ciao1019/ArcMD/pull/101)）、**段落与文本块 15 色背景颜色**（[#9](https://github.com/Ciao1019/ArcMD/issues/9)、[#99](https://github.com/Ciao1019/ArcMD/pull/99)，感谢 `@tajiaoyezi`）、**Markdown 块间显式空行 1:1 无损保留与独立 `<br>` 占位**（[#102](https://github.com/Ciao1019/ArcMD/issues/102)、[#104](https://github.com/Ciao1019/ArcMD/pull/104)，感谢 `@tajiaoyezi`）以及 **行内 HTML `<img>` / `<picture>` 与纯 Go 原生 `<svg>` 渲染**（[#94](https://github.com/Ciao1019/ArcMD/issues/94)、[#96](https://github.com/Ciao1019/ArcMD/pull/96)，感谢 `@tajiaoyezi`）；同时支持 **便携目录 `style.json` 优先加载、TeX 公式底色配置与像素对齐 `\boxed`**（[#98](https://github.com/Ciao1019/ArcMD/pull/98)，感谢 `@DevilGenius`）、**「复制为纯文本」（`⇧⌘C`）与默认纯文本复制开关**（[#68](https://github.com/Ciao1019/ArcMD/issues/68)、[#97](https://github.com/Ciao1019/ArcMD/pull/97)，感谢 `@tajiaoyezi`）和 **顶部工具栏地址胶囊紧凑化拖拽留白**（[#100](https://github.com/Ciao1019/ArcMD/pull/100)），并完成了多轮跨特性安全、输入法与无损往返加固。

### 新功能与桌面体验

- **全应用原生 Liquid Glass 液态玻璃右键与弹出菜单（`internal/editor/contextmenu.go`、`internal/app`、`internal/dbview/glassmenu.go`、`internal/mindmap/glassmenu.go`、`internal/i18n`）**：将文档正文、Markdown 源码与 YAML Frontmatter 编辑框、侧边栏、顶部工具栏、多维数据库全部 9 种视图、手绘白板、思维导图、PDF/书籍阅读器及全部文本输入框的 50 余处菜单统一升级为纯 Go 原生 `uiglass.Glass` 磨砂材质（斜向高光、渐变细描边、柔和阴影及自适应浅色、深色与有色纸面色板）；正文右键菜单集成顶部 7 键快捷行内格式条（粗斜体、下划线、删除线、行内代码、链接、清除样式，只读与字面块自动隐藏）、剪切/复制/复制为纯文本/粘贴/粘贴为纯文本、块书签切换、不关菜单实时预览的圆形块背景色点（`KeepOpen`）与「插入元素」子菜单；支持悬停变红胶囊的危险操作项（`#DC2626`）、三级及以上子菜单方向自动继承防遮挡、输入框右键聚焦保持，以及跨平台文件管理器文案适配与启动/实时切换语言时的 `mygo.SetLocale` 系统级同步（[#103](https://github.com/Ciao1019/ArcMD/pull/103)，感谢 `@tajiaoyezi`）。
- **Ray.so 风格代码块卡片与 120 Hz 平滑折叠/展开（`internal/editor`、`internal/document`、`internal/app/qamarkdownview.go`、`internal/i18n`）**：将文档与空间问答（`⌘J`）代码块全面重构为 12px 圆角卡片（柔和阴影、1px 镜面内描边、悬停提亮边框与 36px 独立顶栏，适配浅/深色与 `style.json` 纸面配色），配备静态单色、悬停渐暖为红黄绿三色的窗口圆点、旋转折叠箭头、内嵌语言选择胶囊、等宽对齐行号、换行/限高开关与弹簧「复制 / 已复制」反馈；为所有普通代码块引入单行预览加 `N 行` 胶囊的折叠能力（排除 `mermaid`、`excalidraw`、`whiteboard`），支持顶栏箭头、预览区点击、顶栏双击、块手柄菜单与折叠命令切换，编辑、方向键进入与页内查找（`⌘F`）时自动平滑展开，遵守系统 `ReduceMotion` 偏好，并将语法高亮扩展至 9 类语义角色（新增常量、装饰器与运算符，同步覆盖 HTML 与始终完整展开打印的矢量 PDF 导出）（[#101](https://github.com/Ciao1019/ArcMD/pull/101)）。
- **段落与文本块背景颜色（`internal/document`、`internal/editor`、`internal/app`、`internal/prefs`、`internal/i18n`）**：为段落、1–6 级标题、无序/有序/任务列表、引用、折叠块、脚注及多栏子块新增 15 种自适应浅色与深色纸面的柔和块背景色（外扩圆角底色带，零基线与换行偏移，提升深色纸面已完成任务与引用竖线对比度）；提供单块手柄菜单 `2×8` 色板、多块选中菜单、正文右键实时预览色点、「更多格式 › 段落 › 背景颜色」与命令栏入口；Markdown 持久化双写 `style="background-color:#HEX"` 与 `data-bg="<name>"`（兼容 Typora、Obsidian、VS Code 阅读与深浅纸面无损往返，折叠块仅染色 `<details>` 标题、嵌套列表仅染色当前父项），完整打通剪贴板/HTML 粘贴、深浅自适应 HTML 导出与原生矢量 PDF 导出（[#9](https://github.com/Ciao1019/ArcMD/issues/9)、[#99](https://github.com/Ciao1019/ArcMD/pull/99)，感谢 `@tajiaoyezi`）。
- **Markdown 块间显式空行 1:1 无损保留、实时渲染与独立 `<br>` 占位（`internal/editor/markdown.go`、`internal/document`、`internal/editor/htmlexport.go`、`internal/editor/html.go`、`internal/editor/clipboard.go`）**：将 Markdown 源码中块间、文首、文末、列表内、`<details>` 折叠块与多栏容器内 `N >= 3` 个连续换行的空白间隙精确映射为 `N - 2` 个空段落块（紧邻单换行与标准单空行 `N = 2` 保持零额外块兼容，代码块、数学块与 YAML Frontmatter 严格隔离），导出时按 `k + 2` 个换行精确还原，消除既有导入吞空行与连续回车导出 `2 + 2k` 膨胀问题；引入 `RawSpacer` 追踪独立 `<br>` 占位块以保持空行与 `<br>` 的相对顺序，优化新建文档标题末尾单次回车直入正文的交互，并在 HTML 导出/粘贴（`<p><br></p>`）、纯文本复制与矢量 PDF 导出中保持留白一致（[#102](https://github.com/Ciao1019/ArcMD/issues/102)、[#104](https://github.com/Ciao1019/ArcMD/pull/104)，感谢 `@tajiaoyezi`）。
- **行内 HTML `<img>`、`<picture>` 多源回退与纯 Go 原生 `<svg>` 渲染（`internal/document`、`internal/editor`、`internal/app`）**：文档模型升级至 v11，新增 `Run.Image` 行内图片表达，原生解析与无损往返句中行内 `<img>`、同行多图徽章排、Markdown/HTML 超链接包裹图片、`<picture>`（`<source>` / `<img>` 回退）、`<img align="left|right">` 对齐块与 `<div align="center">` 居中页眉，使 GitHub 风格 `README.md` 零原始 HTML 残留原样呈现且局部编辑不破坏未改动的表格尾竖线与空行；基于 `ui.ParseSVG` 零 cgo 原生渲染本地、远程无后缀徽章（如 `img.shields.io`）与 `.mdz` 包内 SVG，编辑态点击链接图片弹出「图片说明」与 URL 浮层、只读态（锁定 `.md` 与 `.mdz`）单击直达目标链接，并完整接入图片灯箱、拖拽缩放、图床上传、复制移动、`.mdz` 打包与矢量 PDF 导出（含缓存远程徽章与 SVG 栅格化）（[#94](https://github.com/Ciao1019/ArcMD/issues/94)、[#96](https://github.com/Ciao1019/ArcMD/pull/96)，感谢 `@tajiaoyezi`）。
- **便携目录 `style.json` 优先加载、TeX 公式底色配置与像素对齐 `\boxed`（`internal/app/stylecfg.go`、`internal/prefs/style.go`、`internal/editor/style.go`、`internal/editor/math.go`、`internal/tex`）**：启动与热重载时优先读取可执行文件同目录的便携 `style.json`（不存在时回退用户配置目录，`ARCMD_HOME` 隔离环境除外）；`style.json` 浅/深色板新增 `inlineTexFill` 与 `texBlockFill` 自定义行内公式与独立公式块渲染底色；行内与独立公式均支持 `\boxed{…}`（兼容框内分式、嵌套框与框外上下标），屏幕端单次整框像素对齐绘制消除滚动时的边线粗细跳变，PDF 导出保留矢量外框（[#98](https://github.com/Ciao1019/ArcMD/pull/98)，感谢 `@DevilGenius`）。
- **「复制为纯文本」（`⇧⌘C`）与默认纯文本复制开关（`internal/editor/clipboard.go`、`internal/prefs`、`internal/app`、`internal/i18n`）**：新增可重绑定的「复制为纯文本」动作（默认 `⇧⌘C` / `Ctrl+Shift+C`，覆盖正文右键菜单、命令栏、多块选择及只读 `.md` / `.mdz` 视图），一键剥离列表前缀、标题井号、行内格式与代码围栏并按制表符展开表格；「设置 › 通用 › 写作」新增「默认复制去除 Markdown 格式」开关，开启后常规 `⌘C` 对外部应用仅输出干净纯文本（不写入 HTML / Markdown 剪贴板类型），同时保留应用内私有片段格式以维持 ArcMD 内部富格式粘贴；顺带将英文界面「设置 › 外观 › Paper color」色卡改为纵向排布以消除逐字断行（[#68](https://github.com/Ciao1019/ArcMD/issues/68)、[#97](https://github.com/Ciao1019/ArcMD/pull/97)，感谢 `@tajiaoyezi`）。
- **顶部工具栏地址胶囊紧凑化与窗口拖拽留白（`internal/app/view.go`）**：将主窗口顶部工具栏文档地址胶囊从占满剩余宽度改为按内容自适应宽度（宽窗下限制最大占比 80%），在侧边栏展开与收起状态下均将胶囊右侧空白区归还给系统原生 `DragWindow()` 拖拽、双击缩放与工具栏右键菜单区域（[#100](https://github.com/Ciao1019/ArcMD/pull/100)）。

### 关键修复与稳定性优化

- **远程图片重定向协议校验、便携 `style.json` 安全边界与跨特性往返加固（`internal/app/remoteimage.go`、`stylecfg.go`、`imagehost.go`、`internal/editor`、`internal/document`、`internal/tex`）**：为远程图片与 SVG 抓取补齐重定向次数与 `http/https` 协议校验、阻断危险 URL 协议并加固异常 SVG 尺寸容错与缓存稳定性；拒绝读取符号链接形式的便携 `style.json` 并支持便携路径增删动态切换重载；修复单行内图片块背景色 Markdown 往返、有序列表块背景色自动编号保持、`<details>` 背景色作用域隔离、虚拟化标题/脚注块背景高度计算、纯文本复制剥离行内图片占位符（`\ufffc`）展开 `alt` 文本及图床本地行内图片上传路径归一化。
- **Liquid Glass 菜单边界交互、macOS 原生输入法候选框收起与线程安全加固（`internal/editor/contextmenu.go`、`ime_darwin.go`、`input.go`、`clipboard.go`、`internal/dbview`、`internal/mindmap`、`internal/app/source.go`）**：通过 `purego/objc` 在主线程自动释放池与 `NSApp` 就绪守卫下安全调用 `NSTextInputContext` 收起右键菜单与白板提交时残留的 macOS 拼音候选框，并在右键点击前提交活动 IME 预编辑以防 UTF-16 偏移漂移；修复右键点击已折叠 Ray.so 代码卡片误触展开、多块选中与只读模式下书签/菜单项状态、只读源码框两项菜单图标错位、`ReduceMotion` 下子菜单翻转收敛以及 `DangerTracker` 互斥锁保护。
- **显式空行输入上限、`O(M log M)` 分块导出与空间问答行号同步（`internal/editor/markdown.go`、`html.go`、`clipboard.go`、`internal/document/textedit.go`、`internal/spacefs/spacefs.go`、`internal/app/document.go`）**：为 Markdown 与 HTML（`<p><br></p>`）单段连续空行合成设置安全上限（`maxExplicitBlankLines = 1024`，未编辑文档仍原样无损导出），并在 `exportWithSourceChunks` 中以二分查找跳过已匹配空段落桶，杜绝极端换行文本阻塞 120 Hz 主线程；统一默认复制与应用内「粘贴为纯文本」（`⇧⌘V`）的空行拼接规则，完善独立 `<br>`（`RawSpacer`）在单叶快速输入、IME 提交、撤销/重做与首尾双侧编辑时的保留与清理，并同步修正 `spacefs` 空间问答引用行号（`[path#L...]`）及源码模式跳过 YAML Frontmatter 后的光标偏移映射。

### 贡献者

- 特别感谢 **`@tajiaoyezi`**（[#96](https://github.com/Ciao1019/ArcMD/pull/96)、[#97](https://github.com/Ciao1019/ArcMD/pull/97)、[#99](https://github.com/Ciao1019/ArcMD/pull/99)、[#103](https://github.com/Ciao1019/ArcMD/pull/103)、[#104](https://github.com/Ciao1019/ArcMD/pull/104)）与 **`@DevilGenius`**（[#98](https://github.com/Ciao1019/ArcMD/pull/98)）对本版本的贡献！

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

## 0.5.2

本版本正式推出 **浏览器剪藏宿主（Web Clipper Native Messaging Host）与全链路剪藏接入**（[#65](https://github.com/Ciao1019/ArcMD/issues/65)、[#95](https://github.com/Ciao1019/ArcMD/pull/95)，感谢 `@tajiaoyezi`），搭配官方扩展 [`Ciao1019/arcmd-clipper`](https://github.com/Ciao1019/arcmd-clipper) 即可将网页正文、4 色高亮批注与防盗链图片一键剪藏至本地空间或多维数据库；同时围绕个性化写作体验带来 **5 档内置浅/深纸面配色预设与 `style.json` 实时样式定制**、**可自定义文档右上角快捷工具栏**、**正文与 1–6 级标题快捷键自定义（含 Typora `⌘1–⌘6` 预设）** 以及 **首块原生 H2–H6 标题与默认一级标题开关**（[#92](https://github.com/Ciao1019/ArcMD/issues/92)）。

### 新功能与桌面体验

- **浏览器剪藏宿主与全链路剪藏接入（`internal/clipper`、`internal/app/clipper.go`、`cmd/arcmd/control.go`、`internal/app/agentctl*.go`、`internal/app/qasettings.go`）**：纯 Go 零常驻端口实现标准 Chrome Native Messaging 4-byte 帧协议（`com.cizai.arcmd.clipper`，入站 16 MiB / 出站 900 KiB 上限，自动识别 `chrome-extension://` 启动参数，不弹窗口、无 macOS Dock 跳动），支持在「设置 › AI › 浏览器剪藏」或通过 `arcmd clipper [status|install|uninstall]` 免管理员权限一键为用户态 Chrome、Arc、Edge、Brave、Vivaldi 与 Chromium 注册连接；提供 `clip.ping`、`clip.context`、`clip.check_url`、`clip.upload_asset`、`clip.save` 与后台非阻塞 `clip.ai` 六项控制端点，搭配 [`Ciao1019/arcmd-clipper`](https://github.com/Ciao1019/arcmd-clipper) 支持网页正文、划选内容、网页高亮批注与防盗链图片（魔数栅格图像校验与同目录字节级去重复用）写入新建文档、今日笔记、追加文档或 `.db.md` 多维数据库（含类型化字段与记录封面写入），支持跨空间 URL 归一化查重与 AI 摘要/标签生成，窗口打开时实时同步并保留 `⌘Z` 撤销栈，关闭时静默直写磁盘（[#65](https://github.com/Ciao1019/ArcMD/issues/65)、[#95](https://github.com/Ciao1019/ArcMD/pull/95)，感谢 `@tajiaoyezi`）。
- **5 档内置浅/深纸面配色预设与 `style.json` 实时样式定制（`internal/prefs/style.go`、`internal/app/stylecfg.go`、`internal/app/theme.go`、`internal/editor/style.go`、`internal/editor/view.go`）**：「设置 › 外观 › 纸面配色」与命令栏新增 **默认 / 暖米（`warm`）/ 宣纸（`sepia`）/ 竹青（`sage`）/ 雾灰（`slate`）** 5 档浅色与深色成对纸面配色，外观预览卡与正文实时同步；同时支持在配置目录通过 `style.json` 在预设之上精细覆盖浅/深纸面色板（纸面、正文、次要文字、代码块底色、引用竖线、表头底色、表格边框与斑马纹）、标题与粗体字重、表格与表头默认对齐方式及默认荧光笔高亮色，每 1.5s 按修改时间自动热重载，配置有误时保留上次有效样式并给出提示，支持从设置页或命令栏一键创建/打开与重新载入（[#92](https://github.com/Ciao1019/ArcMD/issues/92)）。
- **可自定义文档右上角快捷工具栏（`internal/app/custom_toolbar.go`、`internal/editor/quickactions.go`、`internal/prefs/prefs.go`、`internal/app/view.go`）**：支持在文档右上角工具栏按自定义顺序放置常用写作按钮（涵盖表格、代码块、链接、图片、公式块、行内公式、高亮块、任务/无序/有序列表、引用、折叠块、分隔线、双栏、Mermaid、白板、粗斜体、下划线、删除线、行内代码、手绘标注与源码模式共 23 项），窄窗自动折叠避让，只读与非 Markdown 视图自动隐藏编辑项；可从右上角 `T` 更多格式菜单、工具栏右键菜单、`⌘K` 命令栏或「设置 › 通用 › 写作」打开自定义弹窗，一键套用「常用写作工具」或自由增删调序，实时生效并持久化至 `prefs.json`（[#92](https://github.com/Ciao1019/ArcMD/issues/92)）。
- **正文与 1–6 级标题快捷键自定义及 Typora `⌘1–⌘6` 预设（`internal/app/keymap.go`、`internal/app/settings.go`、`internal/editor/commands.go`、`internal/editor/keys.go`、`internal/document/engine.go`）**：「设置 › 键盘快捷键」新增「正文」与「标题 1–6」快捷键绑定，放开 `⌘1–⌘6`（Windows / Linux `Ctrl+1–Ctrl+6`）供标题绑定并在冲突时自动让出空间切换（`⌃1–⌃9` 始终可用），提供一键「Typora 标题键」预设；支持对当前块、跨多块选区及块选状态一键切换正文或各级标题并单步撤销（[#92](https://github.com/Ciao1019/ArcMD/issues/92)）。
- **首块原生支持 H2–H6 标题与默认一级标题开关（`internal/document/page.go`、`internal/editor/starter.go`、`internal/editor/input.go`、`internal/editor/view.go`、`internal/app/settings.go`）**：允许文档首块（`Blocks[0]`）直接作为二级至六级标题（按 26/22/20/18/16px 正常级别渲染，不再强制放大为 34px 页面标题），空首块可直接输入 `## `、通过块手柄菜单、斜杠菜单、退格键或标题快捷键转为 H2–H6 或正文，文档无 H1 时自动回退提取首个 H2 作为未命名建议标题；「设置 › 通用 › 写作」新增「新建文档默认使用一级标题」开关，关闭后新建空白文档直接从空正文开始（[#92](https://github.com/Ciao1019/ArcMD/issues/92)）。

### 贡献者

- 特别感谢 **`@tajiaoyezi`**（[#95](https://github.com/Ciao1019/ArcMD/pull/95)）对本版本的贡献！

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

## 0.5.1

本版本聚焦 **冷启动提速与默认空间目录迁移**（[#82](https://github.com/Ciao1019/ArcMD/issues/82)）、**外部空间失效文件一键清理**（[#84](https://github.com/Ciao1019/ArcMD/issues/84)、[#86](https://github.com/Ciao1019/ArcMD/pull/86)，感谢 `@tajiaoyezi`）与 **Mermaid 状态图（`stateDiagram` / `stateDiagram-v2`）原生渲染**（[#89](https://github.com/Ciao1019/ArcMD/issues/89)）；同时改进了 **电子表格复制粘贴为原生 Markdown 表格** 与 **正文两侧空白区点击失焦**（[#87](https://github.com/Ciao1019/ArcMD/issues/87)），并彻底修复了 **数字开头及紧邻字面 `$` 时的行内公式渲染与保存往返异常**（[#91](https://github.com/Ciao1019/ArcMD/issues/91)）。

### 新功能与桌面体验

- **外部空间失效文件一键清理（`internal/app/external.go`、`sidebar.go`、`library.go`、`palette.go`、`internal/vault/files.go`）**：为外部空间自动探测已被外部删除的引用项，在侧边栏、资料库卡片与命令栏提供失效状态提示及「一键清理」入口，并在清理前后做好资料库缓存同步、拖拽回弹淡显、未保存/正在落盘文档保护以及分屏与独立窗口的失效文档收口（[#84](https://github.com/Ciao1019/ArcMD/issues/84)、[#86](https://github.com/Ciao1019/ArcMD/pull/86)，感谢 `@tajiaoyezi`）。
- **Mermaid 状态图原生支持（`internal/mermaid/state.go`、`internal/editor/mermaid.go`、`board_mermaid.go`、`menus.go`、`tools.go`、`vectorpdf.go`、`htmlexport.go`）**：纯 Go 原生排版与绘制 `stateDiagram` / `stateDiagram-v2`，支持起止态、状态说明、嵌套复合状态、并发分区、分支/汇合/选择/备注节点及带标签转移边；完整接入编辑器实时预览、转入白板、`/` 菜单、命令栏以及矢量 PDF 与 HTML 导出（[#89](https://github.com/Ciao1019/ArcMD/issues/89)）。
- **电子表格复制粘贴优先还原原生表格（`internal/editor/clipboard.go`、`csvpaste.go`、`html.go`）**：从 Excel、WPS、Numbers 与 LibreOffice Calc 复制单元格并粘贴进文档时，优先解析剪贴板里的原生 HTML / TSV 表格数据而非回退为截屏图片（单个单元格自动展开为文本），同时保留浏览器「复制图片」直接粘贴原图的行为。

### 关键修复与性能提升

- **冷启动大幅提速与默认空间目录迁移（`cmd/arcmd/main.go`、`internal/app/migrate_spaces.go`、`plugins.go`、`splitstore.go`、`internal/vault`、`internal/search`、`internal/app/assets/ghost/`）**：将默认空间目录从 `~/Documents/ArcMD` 迁至 `~/.arcmd/spaces`，避开 macOS 文稿目录权限检查与 iCloud 同步导致的冷启动卡顿（启动时自动迁移既有非外部空间并给出提示）；延迟初始化 WASM 插件宿主至首次调用插件、延迟恢复非活动空间的分屏会话、消除文件树构建与增量搜索刷新中的重复 `os.Stat`、压缩内嵌动画 PNG 资源，并在初始化应用前先获取单实例锁（[#82](https://github.com/Ciao1019/ArcMD/issues/82)）。
- **正文两侧空白区点击失焦与框选保护（`internal/editor/view.go`、`input.go`、`blockselect.go`）**：点击编辑区左右空白边距可立即取消正文聚焦与光标选区，同时保留在左侧空白处按住并拖动超过阈值时触发多块框选的原有手感（[#87](https://github.com/Ciao1019/ArcMD/issues/87)）。
- **修复行内数学公式渲染与保存往返异常（`internal/editor/markdown.go`、`inline.go`、`livecompile.go`、`outline.go`、`virtualize.go`）**：修复以数字开头的行内公式（如 `$1$`、`$0$`、`$1 \le i \le n$`、`$2a_i$`）导入失败并与后继 `$a_i$` 错配为 `$a_i\$` 的问题；按 Run 样式隔离行内代码、键帽、链接与字面转义 `$` 对同段后续公式扫描的干扰，并规范 `\(...\)` 与行内 `$$...$$` 内部首尾空白（[#91](https://github.com/Ciao1019/ArcMD/issues/91)）。
- **完善安装包构建元数据（`mygo.json`）**：补充版权声明并在打包资源中排除重复图标文件。

### 贡献者

- 特别感谢 **`@tajiaoyezi`**（[#86](https://github.com/Ciao1019/ArcMD/pull/86)）对本版本的贡献！

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

## 0.5.0

本版本正式推出 **MDZip（`.mdz`）v1.2.0 单文件打包导出与原地只读阅读**（[#79](https://github.com/Ciao1019/ArcMD/issues/79)、[#85](https://github.com/Ciao1019/ArcMD/pull/85)，感谢 `@tajiaoyezi`）、**原生 Markdown 源码编辑模式（带语法高亮、查找替换与分栏实时预览）**（[#37](https://github.com/Ciao1019/ArcMD/issues/37)）、**YAML Frontmatter 元数据头可视化卡片**（[#83](https://github.com/Ciao1019/ArcMD/issues/83)）以及 **资料库点击切换空间与跨空间拖拽移动**（[#81](https://github.com/Ciao1019/ArcMD/issues/81)）；同时扩展了 **LaTeX 数学公式语法兼容与大纲标题公式渲染**（[#78](https://github.com/Ciao1019/ArcMD/issues/78)），并修复了 **超 800 块长文档目录跳转闪退**（[#76](https://github.com/Ciao1019/ArcMD/issues/76)）、**菜单弹窗鼠标悬停穿透编辑区**（[#77](https://github.com/Ciao1019/ArcMD/issues/77)）与 **macOS 视图菜单快捷键拦截缩放/重载** 等核心体验问题。

### 新功能与桌面体验

- **MDZip（`.mdz`）导出打包、原地只读阅读与一键解包（`internal/mdz`、`internal/app/mdz.go`、`mygo.json`）**：纯 Go（零 cgo、零磁盘临时解压）实现 MDZip v1.2.0 规范编解码。支持通过「⋯ › 导出 › 导出 MDZip (.mdz)」或命令栏将当前文档连同封面、本地图片、内嵌白板/PDF/书籍及本地非 Markdown 附件打包为单个 `.mdz` 文件（同目录 `assets/` 保持原相对路径，自定义附件目录自动归并至 `assets/` 并仅在导出副本重写链接，自动编号永不覆盖）；支持直接原地只读打开 `.mdz`、多页 `project` 模式折叠式包内文件栏与页内相对链接/锚点跳转、无入口歧义选择器、损坏/加密归档提示卡以及右上角一键「解包另存为文档」；完整接入系统文件关联、外部拖放导入、悬停预览、空间全文检索、空间问答 Agent 与本地 MCP/CLI `doc_read`（[#79](https://github.com/Ciao1019/ArcMD/issues/79)、[#85](https://github.com/Ciao1019/ArcMD/pull/85)，感谢 `@tajiaoyezi`）。
- **Markdown 源码编辑模式、语法高亮与分栏实时预览（`internal/app/source.go`、`internal/editor/source_highlight.go`、`internal/app/document.go`）**：将原有只读导出预览升级为可编辑的 Markdown 源码模式（`⇧⌘M` / 「⋯」菜单 / 命令栏），支持原生 Markdown 语法高亮、页内查找与替换、Tab 缩进/反缩进、可拖拽比例且支持左右对调的「源码 + 富文本实时预览」分栏，以及原始 Markdown 文本直接保存（修改不兼容语法时不被富文本重排改写）；与专注模式、独立窗口、自动保存、全文搜索、空间问答及 `.mdz` 导出无缝同步（[#37](https://github.com/Ciao1019/ArcMD/issues/37)）。
- **YAML Frontmatter 元数据头可视化卡片（`internal/editor/frontmatter.go`、`internal/editor/header.go`）**：为带 YAML Frontmatter 的普通 Markdown 文档在正文顶部呈现可折叠、带 YAML 语法高亮的元数据卡片，支持一键复制、点击或命令栏内联编辑、新增与移除元数据并纳入撤销/重做栈；数据库关联记录页自动隐藏以避免与属性栏重复，只读模式与 `.mdz` 归档保持只读查看与复制（[#83](https://github.com/Ciao1019/ArcMD/issues/83)）。
- **资料库点击切换空间与跨空间拖拽整理（`internal/app/library.go`）**：在资料库空间总览中支持直接点击任意非当前空间卡片切换空间；支持在卡片内拖拽文件/文件夹调整目录、悬停折叠文件夹自动弹簧展开，以及跨空间直接拖拽移动文件或文件夹并附带一键撤销（[#81](https://github.com/Ciao1019/ArcMD/issues/81)）。
- **LaTeX 数学公式兼容扩展与大纲标题公式渲染（`internal/tex`、`internal/editor/outline.go`）**：支持 `\\[8pt]` 等多行环境换行间距参数、独立使用的 `\lvert` / `\rvert` / `\lVert` / `\rVert`、`\not` 否定关系符与多组长箭头/集合/逻辑符号；左侧文档大纲支持直接原生渲染标题中的行内公式（[#78](https://github.com/Ciao1019/ArcMD/issues/78)）。

### 关键修复与稳定性优化

- **修复超 800 块长文档点击目录跳转闪退（`internal/editor/virtualize.go`、`internal/editor/outline.go`）**：将 `materializeViewport` 与 `ensureVisibleShaped` 的单轮延迟排版改为多轮收敛循环，杜绝跳转后因高度变化导致视口内出现未排版行（`r.layout == nil`）而引发空指针崩溃；目录跳转动画实时追踪排版后目标位置（[#76](https://github.com/Ciao1019/ArcMD/issues/76)）。
- **修复浮层菜单鼠标悬停穿透编辑区（`internal/editor/view.go`）**：当右侧「更多」菜单或任意上层浮层覆盖指针时正确阻断底层编辑区 `hoverID` 更新，避免底层段落同步浮现 `+ ⋮⋮ ▾` 块级操作手柄，同时保持页眉操作按钮正常悬停不闪烁（[#77](https://github.com/Ciao1019/ArcMD/issues/77)）。
- **修复 macOS 视图菜单快捷键拦截与 MDZ 边界问题（`internal/app/app.go`、`internal/app/mdz.go`、`internal/app/focus.go`、`internal/app/agentctl_space_doc.go`、`internal/app/bookmarks.go`、`internal/app/filedrop.go`）**：自定义 `viewMenu` 避开系统 `NSMenu` 对缩放（`⌘=` / `⌘-` / `⌘0`）和重载（`⌘R`）快捷键的抢占；修复 `.mdz` 归档在 MCP `doc_read`、多页目录栏互斥切换、子目录封面路径解析、内嵌 HTML 相对图片、只读页书签/模板防护、同名 `assets` 文件导出防冲突与拖放导入等边界问题。

### 贡献者

- 特别感谢 **`@tajiaoyezi`**（[#85](https://github.com/Ciao1019/ArcMD/pull/85)）对本版本的贡献！

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

## 0.4.0

本版本正式推出 **本地编码 Agent 协同体系（`arcmd mcp` 原生 MCP 服务、全功能 CLI 控制子命令、活动窗口实时 IPC 桥接与一键安装 `SKILL.md`）**，让 Claude Code、Codex、Gemini CLI、Cursor、Antigravity 等本机 Agent 直接协同读写空间、富文本笔记、手绘白板与多维数据库，并在桌面窗口中实时同步且完整保留 `⌘Z` 撤销栈；同时合入 **整页等比缩放（`50%–200%`）**（[#12](https://github.com/Ciao1019/ArcMD/issues/12)、[#74](https://github.com/Ciao1019/ArcMD/pull/74)，感谢 `@tajiaoyezi`）与 **一键清除样式（`⇧⌘\`）**（[#69](https://github.com/Ciao1019/ArcMD/issues/69)、[#72](https://github.com/Ciao1019/ArcMD/pull/72)，感谢 `@tajiaoyezi`），带来 **侧边栏三档行高密度、安静单色文件类型图标、看板 120 Hz 弹簧拖拽重构与 EPUB 键盘翻章滚动**，并集中完成了 **120 Hz 帧循环零磁盘阻塞、数据库封面纹理缓存、跨平台句柄释放与 WASM 插件沙箱加固** 等 30 余项稳定性优化。

### 新功能与桌面体验

- **本地编码 Agent 协同：原生 `arcmd mcp`、CLI 子命令与一键安装 `SKILL.md`（`internal/agentmcp`、`cmd/arcmd/control.go`、`internal/app/agentctl*.go`、`internal/app/qasettings.go`）**：内置零额外依赖的 stdio MCP JSON-RPC 2.0 服务（自动兼容行分隔与 `Content-Length` 帧协议，提供空间、富文本文档、Excalidraw 白板与多维数据库的 20 项结构化工具）及 `arcmd space / doc / board / db / skill` CLI 控制子命令；桌面窗口打开时通过本机 `127.0.0.1` 鉴权 IPC 直接在内存模型上实时更新并保留完整 `⌘Z` 撤销/重做历史，窗口未运行时自动回退无头模式安全读写本地文件；「设置 › 本地 Agent 接入」支持自动探测并一键安装或更新 Claude Code、Codex、Gemini CLI、Antigravity、Cursor 与 OpenCode 的 `SKILL.md` 技能包与富格式规范。
- **整页等比缩放与比例药丸菜单（`internal/prefs`、`internal/editor/view.go`、`internal/app/app.go`）**：支持通过 `⌘=` / `⌘-` / `⌘0`（Windows / Linux `Ctrl+=` / `Ctrl+-` / `Ctrl+0`，避让 `Ctrl+Shift+=` 分屏快捷键）、`⌘/Ctrl + 鼠标滚轮` 或触控板捏合手势在 `50%–200%` 间按 `10%` 步进等比缩放 Markdown 文档与纯 Go 书籍视图（标题、正文、列表标记、代码块、表格、公式、Mermaid 与图片同步缩放并保持阅读锚点，PDF 打印导出恒定保持 `100%`）；非 `100%` 时右上角显示比例药丸并可展开预设菜单（[#12](https://github.com/Ciao1019/ArcMD/issues/12)、[#74](https://github.com/Ciao1019/ArcMD/pull/74)，感谢 `@tajiaoyezi`）。
- **一键清除样式（`internal/document`、`internal/editor`、`internal/app`）**：支持通过选中文本浮动工具栏 `T×` 按钮、正文右键菜单、命令栏或可自定义快捷键 `⇧⌘\`（Windows / Linux `Ctrl+Shift+\`）一键清除粗斜体、下划线、删除线、代码、键帽、上下标、超链接、文字颜色、背景高亮与手绘批注（支持跨多块与表格选区单步撤销，完整保留标题、列表与表格等块结构；光标折叠态下重置后续输入样式）（[#69](https://github.com/Ciao1019/ArcMD/issues/69)、[#72](https://github.com/Ciao1019/ArcMD/pull/72)，感谢 `@tajiaoyezi`）。
- **侧边栏三档行高密度、安静单色类型图标与阅读交互升级（`internal/prefs`、`internal/app/sidebar.go`、`internal/app/docicon.go`、`internal/dbview/board_drag.go`、`internal/editor/bookview.go`）**：「设置 › 外观 › 侧边栏行高」新增紧凑（28px）/ 标准（32px）/ 舒适（40px）三档密度；无 Emoji 前缀的侧边栏文档与收藏磁贴统一采用安静克制的单色 Lucide 文件类型图标（区分 Markdown、数据库、白板、PDF、EPUB 与 HTML）；重构看板列内与跨列 120 Hz 弹簧拖拽控制器（支持多值属性分组列独立插槽预览与落位回弹）；EPUB 与纯 Go 书籍阅读器新增 `←` / `→` 切换章节及 `↑` / `↓` / `PageUp` / `PageDown` 键盘滚动与跨章翻页。

### 性能、沙箱与跨平台加固

- **120 Hz 帧循环零磁盘阻塞与 GPU 纹理缓存治理（`internal/app/database.go`、`gitmerge.go`、`sidebar.go`、`qasettings.go`、`updateview.go`、`qabot.go`、`internal/database/schema.go`）**：为数据库画廊与看板封面建立 128 项上限的缩略图 `Bitmap` 缓存并在淘汰时释放像素内存，引入轻量 `SchemaSnapshot()` 消除每帧深拷贝行内记录；缓存 `conflicts.json`、侧边栏数据库子视图修改时间、命令栏预览与本地 Agent 技能检测结果，彻底消除每帧磁盘 `stat` 与读取；收敛更新横幅、问答空态与零宽日历的常驻 `AnimationFrame` 空转重绘，并将 `dbview` 与 PDF 搜索高亮统一收敛至主题 Token。
- **数据库控制一致性、IPC 防双写与筛选态排序保护（`internal/database/store.go`、`history.go`、`internal/dbview`、`internal/app/agentctl_ipc.go`、`internal/app/agentctl_board_db.go`）**：筛选或搜索状态下拖拽排序改为局部插槽重排，完整保留隐藏记录的手动顺序；修复撤销栈满 100 步后跨列拖拽无法撤销排序的问题；挂载无头控制模式下的 `appRelationHost` 以支持跨库 `Rollup`、`Formula` 与双向 `Relation`，并将 `update_view` 改为增量更新；区分本地 IPC 拨号拒绝与建连后超时取消，杜绝误删 `agent-ipc.json`、双写冲突与关窗主线程互锁。
- **跨平台文件系统兼容、PDF 句柄释放与插件沙箱加固（`internal/fsutil`、`internal/vault`、`internal/app/pdfviewer.go`、`internal/plugin`、`internal/agent`、`mygo.json`）**：`CreateFileAtomic` 在不支持硬链接的 exFAT / FAT32 / SMB 卷自动回退至排他新建；重命名或移动前主动释放驻留 PDF 句柄，Windows 回收站改用静默 `SHFileOperationW`，补齐 Windows 保留设备名过滤与 `.excalidraw` / `.pdf` / `.epub` / `.html` 系统文件关联；为 `wazero` WASM 插件运行时补齐 256 MiB 内存上限、上下文联动终止、日志限流与 ZIP 真实解压字节上限防护，并增强空间问答流式 SSE 断流重试与含 `#` 文件名引用解析。

### 贡献者

- 特别感谢 **`@tajiaoyezi`**（[#72](https://github.com/Ciao1019/ArcMD/pull/72)、[#74](https://github.com/Ciao1019/ArcMD/pull/74)）对本版本的贡献！

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

## 0.3.0

本版本正式推出 **纯 Go 原生两栖多维数据库引擎（`.db.md`）与 9 种高帧交互视图**，将 Notion / 飞书多维表格风格的结构化数据管理完整融入本地纯文本 Markdown 工作流——每条记录都是标准 `.md` 文件（YAML Frontmatter 双向同步属性），数据库文件自带可离线阅读的 GFM Markdown 表格快照；同时引入 **统一新建向导弹窗**、**文档内嵌数据库 Linked View 两栖块**、**侧边预览 / 居中弹窗 / 整页打开三模式**，以及对齐编辑器手感的 **120 Hz 弹簧微动效与悬浮拖拽落位引擎**。

### 新功能与桌面体验

- **两栖多维数据库内核（`internal/database`）**：支持文件夹记录源与内联行记录源，提供 18 种属性类型（标题、文本、数字/进度条/环形图、单选、多选、状态分组、日期与时间范围、复选框、负责人、URL、邮箱、电话、文件、自增编号 `UniqueID`、跨库双向 `Relation`、汇总 `Rollup`、`Formula 2.0` 表达式引擎与创建/修改时间）；支持多层筛选规则与相对日期过滤、多列排序、按属性分组、列统计聚合、条件行着色、记录模板、完整撤销/重做栈，以及 CSV / Notion ZIP 导出目录一键导入与 CSV / Markdown 导出。
- **9 种纯 Go 原生多视图与高帧动效引擎（`internal/dbview`）**：
  - **表格视图**：首列冻结、虚拟滚动、列宽拖拽调节、行列拖拽换位、行内与浮层属性编辑、条件着色与列统计底栏；支持 `KeepOffset` 保持排序滚动位置与弹簧换位过渡。
  - **看板视图**：泳道与状态/分类分组着色、卡片悬停微抬升、跨列拖拽修改状态、`Match / Fly` 跨列飞行过渡、列内键盘移动与内联新建卡片。
  - **日历视图**：支持「日 / 周 / 月 / 年（固定周与连续画布）/ 日程」五种模式、迷你月历与分类筛选侧栏、日程拖拽改期与边缘拉伸、单日详情弹窗。
  - **甘特时间轴视图**：支持日 / 周 / 月 / 季缩放、左右边缘拖拽调整起止排期、未排期抽屉与左侧属性表联动。
  - **列表、画廊、图表、动态流与表单视图**：画廊弹性多列封面卡片；原生柱状图 / 条形图 / 折线图 / 环形图；动态流快速发布；可视化表单构建与提交入库。
  - **120 Hz 物理微交互与无障碍**：基于 `ui.Overlay` 的悬浮拖拽预览卡（随指针速度轻微倾角与松手弹簧落位）、新建记录高亮脉冲、分段滑块 `Match` 平滑切换、统一玻璃风格弹出浮层，并全面遵守系统 `ReduceMotion` 偏好设置。
- **文档内嵌 Linked View 两栖块与三模式记录预览（`internal/editor/db_block.go`、`internal/app/database.go`）**：支持在任意 Markdown 文档中通过 `/` 菜单或命令栏嵌入已有数据库视图并调节高度，实时同步读写且自动写出 GFM 快照并支持矢量 PDF 打印；点击记录支持「侧边预览抽屉（可调宽） / 居中弹窗 / 整页打开」，在侧边栏中可直接展开数据库视图树并折叠同名记录文件夹。
- **统一新建向导与空间生态打通（`internal/app/newmodal.go`、`internal/app/search.go`、`internal/app/qa.go`）**：侧边栏与命令栏提供全新「新建」面板，一站式创建文档、数据库、白板、文件夹、套用模板或导入 CSV / Notion；数据库 Schema 与记录 Frontmatter 完整接入全局全文检索（`⌘K`）、空间问答 Agent（`⌘J`）与侧边栏重命名/移动联动。

### 关键修复与优化

- **修复排序后表格自动滚到底部的问题（`internal/dbview/table.go`、`list.go`、`timeline.go`）**：为表格、列表与时间轴虚拟列表开启 `KeepOffset` 与 `MoveAnimation`，避免因首行 key 移至表尾而带动视口跳转到底部。
- **修复整页打开数据库记录时侧边栏伴随文件夹无法收起的问题（`internal/app/sidebar.go`、`internal/app/opendocs.go`）**：打开数据库下的单条记录时不再强行永久展开已折叠的记录目录，保持「仅露出当前打开项」的 Arc FolderPeek 行为，点击折叠箭头或「关闭并保持置顶」均可正常收起。
- **补全中英文界面翻译与第三方归属说明（`internal/i18n/en.go`、`internal/database/query.go`、`third_party/README.md`）**：补齐数据库分组、统计标签、公式示例与工具栏缺失英文翻译，并同步更新 `third_party/README.md`。

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

## 0.2.8

本版本新增 **HTML 与 EPUB 原生阅读、文档内嵌预览与空间检索**（[#64](https://github.com/Ciao1019/ArcMD/issues/64)）、**飞书风格有序列表编号值编辑**（[#62](https://github.com/Ciao1019/ArcMD/issues/62)）、**系统代理自动识别与插件市场失败重试**，以及 **Arch Linux 原生 `.pkg.tar.zst` 安装包与 CI 自动构建**（[#63](https://github.com/Ciao1019/ArcMD/pull/63)，感谢 `@Lyrecoul`）；同时彻底加固了 **输入 `/` 后粘贴文本与修饰键下的浮层行为**（[#64](https://github.com/Ciao1019/ArcMD/issues/64)）、**上下方向键跨块纵向导航** 与 **内嵌白板 / PDF / HTML / EPUB 块的选中删除体验**。

### 新功能与桌面体验

- **HTML 与 EPUB 原生阅读、文档内嵌与空间检索（`internal/bookdoc`、`internal/editor/bookview.go`、`internal/editor/book_block.go`、`internal/app/bookviewer.go`、`internal/app/htmlwebview.go`）**：支持在空间侧边栏、外部打开与拖放导入中直接阅读 `.epub`、`.html` 与 `.htm` 文件。EPUB 纯 Go 解析 EPUB 2（NCX）/ EPUB 3（Nav）目录、封面与内嵌图片，支持章节切换、目录侧栏、跨章与页内查找、页面宽度调节、DRM 加密与损坏提示，以及将当前章节另存为 Markdown 笔记；HTML 支持字符编码自动探测、标题大纲提取、沙箱化原生 WebView 忠实渲染（`Untrusted` 隔离并限制同目录本地资源访问）、阅读/源码视图切换、在默认浏览器中打开与另存为 Markdown。同时支持通过 `/` 菜单、命令栏或拖放将 HTML / EPUB 内嵌至 Markdown 文档就地浏览或弹窗放大，并完整接入空间全文检索、悬停预览卡片、矢量 PDF 导出与空间问答 Agent（`⌘J`）检索及引用跳转（[#64](https://github.com/Ciao1019/ArcMD/issues/64)）。
- **有序列表编号值编辑（`internal/document`、`internal/editor/listnum.go`、`internal/editor/menus.go`、`internal/editor/markdown.go`、`internal/editor/mindmap.go`）**：文档模型升级至 v10，支持 `1–999999` 起始编号，键入任意 `N. ` 自动按 `N` 起始；支持点击有序列表序号弹出编号设置浮层，或从块手柄菜单进入「编号设置 ›」执行「继续之前的编号」、「开始新列表」与「修改编号值」（含完整撤销/重做），并在 Markdown 导入导出（自动切换 `.` / `)` 分隔符无损保留分段起始号）、HTML 导入导出与思维导图中保持一致（[#62](https://github.com/Ciao1019/ArcMD/issues/62)）。
- **Arch Linux 原生打包与 CI 自动构建（`mygo.json`、`.github/workflows/build.yml`、`docs/building.md`）**：在 CI 的 `linux-amd64` 流程中通过固定镜像的离线 Arch Linux 容器自动构建 `.pkg.tar.zst` 安装包并生成 `SHA256SUMS` 校验，补全应用分类与运行时依赖（`hicolor-icon-theme`、`poppler-glib`）及本地 `makepkg` / `pacman -U` 安装文档（[#63](https://github.com/Ciao1019/ArcMD/pull/63)，感谢 `@Lyrecoul`）。
- **系统代理自动识别与插件市场重试（`internal/sysproxy`、`cmd/arcmd/main.go`、`internal/app/plugins.go`）**：启动时自动为标准 HTTP 客户端接入代理：优先遵循 `HTTP_PROXY` / `HTTPS_PROXY` 环境变量，未配置时回退读取操作系统代理设置（macOS 通过 `scutil --proxy` 支持 HTTP / HTTPS / SOCKS5，Windows 读取注册表 `Internet Settings`，带 5 秒缓存与本地地址绕过），让插件市场、空间问答 Agent、云端同步与软件更新自动走系统代理；同时将插件市场目录请求超时放宽至 30 秒，并在加载失败时提供「重试」按钮。

### 关键修复

- **彻底修复输入 `/` 后粘贴文本及修饰键下的浮层方向键问题（`internal/editor/tools.go`、`internal/editor/input.go`、`internal/editor/csvpaste.go`、`internal/editor/complete.go`、`internal/editor/wikilinks.go`）**：将斜杠菜单关闭状态改为按块 ID 记录，普通粘贴（含多行或以 `/` 开头的文本）、无格式粘贴及 CSV/TSV 粘贴建表后统一收起斜杠、`[[` 双链与自动补全菜单，不再拦截方向键；放行带修饰键的方向键组合，且删除 `/` 后可正常重新唤出菜单（[#64](https://github.com/Ciao1019/ArcMD/issues/64)）。
- **重写上下方向键纵向光标导航（`internal/editor/input.go`、`internal/editor/spatial.go`）**：基于空间索引实现 `moveVertical` 与 `nearestVertical`，按视觉行与块边界精确上下移动光标，修复跨标题、代码块、高亮块、表格列与图片/白板块时上下移动跳行或卡住的问题。
- **统一内嵌白板、PDF、HTML/EPUB 与异常图片块的选中与删除体验（`internal/editor/board_block.go`、`internal/editor/input.go`、`internal/editor/images.go`、`internal/editor/pdf_block.go`、`internal/editor/selection_scroll.go`、`internal/document/engine.go`）**：支持点击聚焦边框高亮、跨块拖选整块覆盖、`Backspace` / `Delete` 直接删除、`⌘C` / `⌘X` 复制剪切与撤销；加载失败的图片占位框支持点击聚焦和右键菜单（重新选择、显示文件、删除），白板悬停操作栏改为原生按钮控件以提升点击稳定性。
- **思维导图默认快捷键避让与工具栏角标对齐修复（`internal/app/keymap.go`、`internal/app/pdfviewer.go`、`internal/app/bookviewer.go`）**：将思维导图默认快捷键调整为 `⌃⌘M`（Windows / Linux `Ctrl+Alt+M`），并在 macOS 上将系统窗口快捷键 `⌘M` / `⌥⌘M` 设为保留组合；同时修复顶部工具栏中 PDF 页数与 EPUB 章节数角标垂直偏高的问题。

### 贡献者

- 特别感谢 **`@Lyrecoul`**（[#63](https://github.com/Ciao1019/ArcMD/pull/63)）对本版本的贡献！

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 `.deb` / `.tar.gz` / Arch Linux `.pkg.tar.zst`，ARM64 `.deb` / `.tar.gz`）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

## 0.2.7

本版本紧急修复了 **macOS 空间内含损坏/异常 PDF 时启动后闪退及 PDF 解析器并发竞态问题**（[#57](https://github.com/Ciao1019/ArcMD/issues/57)、[#60](https://github.com/Ciao1019/ArcMD/pull/60)）与 **输入 `/` 后粘贴或无匹配结果时方向键失效的问题**（[#58](https://github.com/Ciao1019/ArcMD/pull/58)），同时新增 **飞书 / Notion 风格全宽页面模式与右上角页面宽度快速切换按钮**（[#41](https://github.com/Ciao1019/ArcMD/issues/41)、[#59](https://github.com/Ciao1019/ArcMD/pull/59)，感谢 `@tajiaoyezi`），并为 **Linux KDE Wayland 将窗口控制按钮融合进顶部工具栏**（[#56](https://github.com/Ciao1019/ArcMD/pull/56)，感谢 `@Lyrecoul`）。

### 新功能与桌面体验

- **全宽页面模式与右上角页面宽度切换（`internal/prefs`、`internal/editor/view.go`、`internal/app/pagewidth.go`）**：支持在文档右上角工具栏、专注模式顶栏、「⋯」更多菜单、「设置 › 外观」、命令栏与快捷键 `⌥⌘P`（Windows / Linux `Ctrl+Alt+P`）一键切换「窄（680）/ 标准（820）/ 较宽（1040）/ 全宽（铺满视口）」，全宽模式下自动保留左侧块手柄安全留白并避让大纲按钮，再次按下 `⌥⌘P` 自动恢复进入全宽前的栏宽（[#41](https://github.com/Ciao1019/ArcMD/issues/41)、[#59](https://github.com/Ciao1019/ArcMD/pull/59)，感谢 `@tajiaoyezi`）。
- **KDE Wayland 窗口控制按钮融合进工具栏（`internal/app/windowframe_linux.go`、`internal/app/windowbuttons.go`）**：在支持透明合成的 KDE Wayland 会话下启用客户端圆角边框，将最小化、最大化/还原与关闭按钮直接嵌入主窗口与独立文档窗口的顶部工具栏右侧（问答面板展开、分屏与窄窗下均保持可达，全屏自动隐藏，`Alt`/`F10` 唤出原生菜单），省去额外的系统标题栏，不影响 macOS、Windows 与其他 Linux 会话（[#56](https://github.com/Ciao1019/ArcMD/pull/56)，感谢 `@Lyrecoul`）。

### 关键修复

- **修复 macOS 空间内含损坏/异常 PDF 时启动闪退及解析器并发竞态（`internal/pdfdoc`）**：修复 `render_darwin.go` 打开失败或 0 页 PDF 时返回带类型的 `nil` 接口导致后台搜索索引及打开 PDF 时触发 `SIGSEGV` 空指针闪退的问题；为纯 Go `rawPDF` 解析缓存增加互斥锁消除并发读写 `map` 竞态，并加固内容流/CMap 孤立分隔符游标推进与交叉引用表边界防护（[#57](https://github.com/Ciao1019/ArcMD/issues/57)、[#60](https://github.com/Ciao1019/ArcMD/pull/60)）。
- **修复斜杠菜单与补全浮层拦截方向键的问题（`internal/editor/input.go`、`internal/editor/tools.go`）**：输入 `/` 后粘贴文本时立即关闭斜杠菜单；当 `/`、`[[`、`:`、`@` 过滤无匹配结果时放行上下左右与回车键，且在单列过滤列表中保留 `←` / `→` 移动查询光标（[#58](https://github.com/Ciao1019/ArcMD/pull/58)）。

### 贡献者

- 特别感谢 **`@tajiaoyezi`**（[#59](https://github.com/Ciao1019/ArcMD/pull/59)）与 **`@Lyrecoul`**（[#56](https://github.com/Ciao1019/ArcMD/pull/56)）对本版本的贡献！

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 / ARM64）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件可在应用「设置 › 插件」按需从 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 下载或更新。

## 0.2.6

本版本新增 **原生零 CGO PDF 阅读器与文档内嵌 PDF 块、思维导图编辑与右键菜单、外部 `.md`/`.pdf` 拖拽导入**（[#36](https://github.com/Ciao1019/ArcMD/issues/36)、[#40](https://github.com/Ciao1019/ArcMD/issues/40)、[#44](https://github.com/Ciao1019/ArcMD/pull/44)），将官方扩展拆分为 **独立远程插件市场与图床自动上传**（[`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins)，[#45](https://github.com/Ciao1019/ArcMD/pull/45)），新增 **长代码块与长图片紧凑高度折叠与块内滚动**（[#43](https://github.com/Ciao1019/ArcMD/issues/43)、[#46](https://github.com/Ciao1019/ArcMD/pull/46)），并为 **独立 HTML 导出补齐代码语法高亮与 Mermaid 内联矢量 SVG**（[#51](https://github.com/Ciao1019/ArcMD/issues/51)、[#52](https://github.com/Ciao1019/ArcMD/pull/52)，感谢 `@NeverKnowsTomorrow`）；同时集中修复了侧栏误触、正文左侧 `+` 按钮裁切、白板画笔连续绘制与思维导图有序列表编号等多项体验问题（[#42](https://github.com/Ciao1019/ArcMD/issues/42)、[#47](https://github.com/Ciao1019/ArcMD/pull/47)、[#48](https://github.com/Ciao1019/ArcMD/pull/48)、[#49](https://github.com/Ciao1019/ArcMD/pull/49)、[#50](https://github.com/Ciao1019/ArcMD/pull/50)）。

### 新功能与生态

- **原生零 CGO PDF 阅读器、思维导图编辑与外部文件拖入（`internal/pdfdoc`、`internal/editor/pdfview.go`、`internal/editor/mindmap_actions.go`、`internal/app/filedrop.go`）**：基于系统原生能力（macOS PDFKit / Linux Poppler / Windows WinRT）实现零 CGO PDF 渲染与大纲/文本/全文检索集成；支持思维导图节点右键菜单、分支聚焦与结构化增删移动并导出 PNG/SVG；支持从系统访达/文件管理器拖拽 `.md` 与 `.pdf` 到窗口或侧边栏文件夹安全导入并支持一键撤销（[#36](https://github.com/Ciao1019/ArcMD/issues/36)、[#40](https://github.com/Ciao1019/ArcMD/issues/40)、[#44](https://github.com/Ciao1019/ArcMD/pull/44)）。
- **独立插件市场（`arcmd-plugins`）与图床自动上传插件（`internal/plugin`、`internal/app/imagehost.go`、`internal/app/remoteimage.go`）**：将内置插件剥离至独立仓库 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins) 并按需从 `catalog` Release 下载安装（SHA-256 校验），减小主程序安装包体积；新增官方「图床上传（`dev.arcmd.image-host`）」插件，支持粘贴/拖入图片自动上传 S3 兼容存储或自定义 HTTP 图床并改写外链、本地独立目录懒加载缓存、上传失败回退本地与单步撤销迁移（[#45](https://github.com/Ciao1019/ArcMD/pull/45)）。
- **长代码块与长图片紧凑高度及块内滚动（`internal/prefs`、`internal/editor/codewrap.go`、`internal/editor/images.go`、`internal/app/settings.go`）**：可在「设置 › 通用 › 写作」为长代码块和长图片分别配置紧凑最大高度与启用块内滚动，阅读时也可随时点击右上角展开/收起完整内容，且完全不污染原始 `.md` 文本或 PDF 打印输出（[#43](https://github.com/Ciao1019/ArcMD/issues/43)、[#46](https://github.com/Ciao1019/ArcMD/pull/46)）。
- **HTML 网页导出支持代码语法高亮与 Mermaid 内联矢量 SVG（`internal/mermaid/svg.go`、`internal/editor/htmlexport.go`、`internal/app/export.go`）**：导出 `.html` 网页沿用编辑器词法高亮与主题 Token，并将 Mermaid 流程图/时序图渲染为跟随系统明暗切换的 crisp 内联 SVG（解析失败时保留源码）；复制到剪贴板的语义 HTML 保持纯文本代码与 Mermaid 源码不变（[#51](https://github.com/Ciao1019/ArcMD/issues/51)、[#52](https://github.com/Ciao1019/ArcMD/pull/52)，感谢 `@NeverKnowsTomorrow`）。

### 体验优化与问题修复

- **移除侧边栏文件缝隙悬停「+ 新建文档」按钮（`internal/app/sidebar.go`）**：取消鼠标在左侧文档列表项之间停留时弹出的内联新建按钮，保留列表末尾稳定的新建文档入口与文件夹右键菜单，避免浏览文档时频繁误触干扰（[#47](https://github.com/Ciao1019/ArcMD/pull/47)）。
- **修复正文左侧 `+` 按钮裁切与点击拦截（`internal/editor/view.go`、`internal/editor/virtualize.go`、`internal/editor/blockselect.go`）**：将非打印布局左留白下限提升至 `80px`（窄分屏右侧自适应收敛），保证在打开思维导图、分屏、AI 问答、大纲或宽页面时，普通块、可折叠标题与表格左侧的 `+` 按钮完整可见，且不再被左空白拖拽框选拦截点击（[#48](https://github.com/Ciao1019/ArcMD/pull/48)）。
- **手绘白板自由画笔支持无框连续绘制（`internal/editor/board.go`、`internal/editor/board_view.go`）**：切换至自由画笔或落笔绘制期间不再选中元素并绘制控制框，且未锁定工具时画完一笔仍保持画笔状态以便连续手绘，切换回选择工具后点选再显示编辑框，对齐网页版 Excalidraw 交互（[#42](https://github.com/Ciao1019/ArcMD/issues/42)、[#49](https://github.com/Ciao1019/ArcMD/pull/49)）。
- **修复思维导图有序列表编号显示异常（`internal/editor/mindmap.go`、`internal/editor/view.go`）**：导图节点改为继承全文有序列表上下文计数器与原始缩进层级，修复所有条目都显示为 `1.` 的问题，并正确呈现嵌套 `a.` / `i.` 及两位数以上序号（[#50](https://github.com/Ciao1019/ArcMD/pull/50)）。

### 贡献者

- 特别感谢 **`@NeverKnowsTomorrow`**（[#52](https://github.com/Ciao1019/ArcMD/pull/52)）对本版本的贡献！

### 下载说明

提供 macOS（Apple Silicon / Intel）、Windows x64 与 Linux（x64 / ARM64）原生安装包，可使用 `SHA256SUMS.txt` 校验完整性，已安装版本支持应用内签名自动更新。官方插件随 [`Ciao1019/arcmd-plugins`](https://github.com/Ciao1019/arcmd-plugins)（`v0.1.1`）同步更新，可在应用「设置 › 插件」按需下载或更新。

## 0.2.5

This release adds **Sidebar Copy, Paste, and Duplicate** for documents, folders, and multi-selections ([#10](https://github.com/Ciao1019/ArcMD/issues/10), [#39](https://github.com/Ciao1019/ArcMD/pull/39)), **streaming Responses & Chat Completions protocol support** for Space Q&A ([#23](https://github.com/Ciao1019/ArcMD/pull/23)), **crisp math formula rendering, content-aware expanding tables, narrow-window sidebar hysteresis, and an optional Autosave toggle** ([#32](https://github.com/Ciao1019/ArcMD/issues/32)), plus targeted fixes for table row selection crashes ([#34](https://github.com/Ciao1019/ArcMD/issues/34), [#35](https://github.com/Ciao1019/ArcMD/pull/35)) and literal plain-text clipboard copying.

### Sidebar, Space Q&A, and Writing Workflow

- **Sidebar Copy, Paste, and Duplicate (`internal/vault/copy.go`, `internal/app/copy.go`, `internal/app/sidebar.go`)**: Right-click or use `⌘C` / `⌘V` (`Ctrl+C` / `Ctrl+V`) in the sidebar to copy, paste, or duplicate documents, nested folders, multi-selections, and favorite tiles within or across Spaces. Duplicate enters inline rename and opens the copy focused in the body; cross-folder and cross-Space pastes preserve or rebase attachments and covers safely with one-click Undo via Trash ([#10](https://github.com/Ciao1019/ArcMD/issues/10), [#39](https://github.com/Ciao1019/ArcMD/pull/39), thanks to `@tajiaoyezi`).
- **Streaming Responses and Chat Completions for Space Q&A (`internal/agent/responses.go`, `internal/app/qasettings.go`, `cmd/arcmd/ask.go`)**: Choose **Automatic**, **Chat Completions**, or **Responses** in Settings → AI Q&A or via `arcmd ask -protocol`. Automatic selects stateless streaming Responses for recognized reasoning models on OpenAI and OpenRouter while preserving pending tool-call results and encrypted reasoning replay ([#23](https://github.com/Ciao1019/ArcMD/pull/23), thanks to `@hyskr`).
- **Optional Autosave toggle with unsaved-changes guard (`internal/prefs/prefs.go`, `internal/app/unsaved.go`, `internal/app/settings.go`)**: Toggle background autosave in Settings → General → Writing or the command bar (`⌘K`). When disabled, edits remain in memory until explicitly saved (`⌘S`), and leaving or closing modified documents prompts **Save / Don't Save / Cancel** ([#32](https://github.com/Ciao1019/ArcMD/issues/32)).

### Math Rendering, Tables, and Clipboard Fixes

- **Crisp scaled math, wrapping equations, and content-aware tables (`internal/editor/math.go`, `internal/tex/layout.go`, `internal/editor/virtualize.go`, `internal/app/app.go`)**: Paint inline and display formulas directly at their target font size instead of raster-scaling pre-shaped glyphs, wrap long inline equations before shrinking, size table columns by natural content width and let wide formula tables expand past the standard prose column as the window widens, and add widening hysteresis so dragging a narrow window wider does not prematurely unfold the sidebar and squeeze the document ([#32](https://github.com/Ciao1019/ArcMD/issues/32)).
- **Fix table row selection panic (`internal/editor/table.go`)**: Guard column-index access in the table toolbar so selecting a row whose index exceeds the column count no longer triggers an out-of-range panic ([#34](https://github.com/Ciao1019/ArcMD/issues/34), [#35](https://github.com/Ciao1019/ArcMD/pull/35), thanks to `@Zzzt2003`).
- **Literal plain-text copy and cleaner Markdown escaping (`internal/editor/clipboard.go`, `internal/editor/markdown.go`)**: Copy literal characters without Markdown backslash escapes, backticks, or `<p align=...>` wrappers from table cells, inline code, and prose, and leave intraword underscores unescaped when exporting Markdown.

### Downloads

Packages are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`. Signed update archives and manifests support in-app updates.

## 0.2.4

This patch release fixes unbounded memory accumulation when switching repeatedly across Markdown documents, sidebar hover previews, and Spaces ([#33](https://github.com/Ciao1019/ArcMD/issues/33)).

### Memory and Resource Lifecycle Fixes

- **Reclaim closed documents and decoded image bitmaps on switch (`internal/app/app.go`, `internal/app/document.go`, `internal/app/opendocs.go`, `internal/app/split.go`, `internal/app/windows.go`, `internal/editor/images.go`)**: Retire closed `*document` instances and evict non-resident entries from `imgResolved` and `search.liveDocs` whenever switching notes, closing split panes or secondary windows, reloading, or unpinning tabs so closed editors and multi-megabyte RGBA `*ui.Bitmap` buffers are immediately eligible for garbage collection ([#33](https://github.com/Ciao1019/ArcMD/issues/33)).
- **Bounded async image decode concurrency and CPU pixel release (`internal/app/document.go`, `internal/app/view.go`)**: Cap concurrent background image decoders to 4 goroutines, abort queued or in-flight decodes as soon as a superseded document closes, and call `Bitmap.ReleasePixels()` after GPU texture upload on live windows so uncompressed RGBA/mipmap buffers do not remain duplicated in system RAM ([#33](https://github.com/Ciao1019/ArcMD/issues/33)).
- **Bounded sidebar thumbnail LRU cache and scaled preview decoding (`internal/app/preview.go`, `internal/app/document.go`, `internal/app/links.go`)**: Bound `preview.thumbs` to an 8-entry LRU cache, drop transient `open/...` clones when previews close, decode sidebar thumbnail images via `ui.DecodeBitmapScaled(data, 640)` instead of full-resolution bitmaps, and read `[[wiki-link]]` hover previews directly from the search index / text extractor without allocating thumbnail editors ([#33](https://github.com/Ciao1019/ArcMD/issues/33)).
- **Active Space session slot, whiteboard cache, and modal cleanup (`internal/app/app.go`, `internal/app/whiteboard.go`, `internal/app/versions.go`, `internal/app/gitmerge.go`)**: Clear the active Space's suspended `session.doc` reference upon returning to a Space, bound `wbCache` to 16 entries, and release retained document/diff state when the Version History, Git Changes, or 3-Way Merge modals close ([#33](https://github.com/Ciao1019/ArcMD/issues/33)).

### Downloads

Packages are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`. Signed update archives and manifests support in-app updates.

## 0.2.3

This release introduces a pure-Go WebAssembly plugin sandbox (`wazero`) with a bundled official **Cloud Sync** plugin (S3 SigV4 & WebDAV incremental bidirectional sync), an IDEA-style **3-Way Merge** and Git diff view, a navigable **Document Mind Map**, per-Space **Attachments Folders** with automatic relinking, native **`<kbd>` keycaps** and raw HTML / comment rendering, **Sidebar Multi-Select** batch file management, and targeted fixes across Mermaid sequence diagrams, TeX `\tag` numbering, Windows hardlinks, inline rename contrast, and macOS window lifecycle.

### Plugins, Cloud Sync, and 3-Way Merge

- **Pure-Go WASM plugin sandbox (`internal/plugin`, `internal/app/plugins.go`)**: Execute plugins safely inside a zero-cgo `wazero` WebAssembly sandbox with explicit permission confirmation (`document:read/write`, `space:read/write`, `network`, `secrets`, `ui:panel`), isolated local secret storage (`credentials/plugin-<id>-<key>`), declarative native settings forms, command-bar integration, and local `.zip` package installation.
- **Official Cloud Sync plugin (`plugins/cloud-sync`, `dev.arcmd.cloud-sync`)**: Built-in one-click installable WASM plugin providing three-way incremental bidirectional sync for Space documents and attachments over **S3** (AWS S3, Cloudflare R2, Alibaba Cloud OSS, Tencent Cloud COS, Backblaze B2, MinIO) and **WebDAV** (Jianguoyun, Nextcloud, Alist/OpenList), with 15-second post-save debounced sync and periodic background auto-sync.
- **Git-style Changes view and IDEA 3-Way Merge (`internal/merge`, `internal/app/gitmerge.go`)**: Inspect modified documents and sync conflicts as collapsible unified Git diff hunks with grapheme-level inline highlights, and resolve concurrent edits or cloud conflict copies in a three-pane **Yours / Result / Theirs** merge view with one-click connector arrows, auto-merge for non-conflicting hunks, and inline result fine-tuning.

### Document Mind Map, Raw HTML & `<kbd>`, and Space Management

- **Navigable document mind map (`internal/mindmap`, `internal/editor/mindmap.go`)**: Toggle a live, read-only mind map of any document (`⌥⌘M` / `Ctrl+Alt+M`, toolbar, or command bar) with single-sided and balanced two-sided tree layouts, smooth branch bezier curves, rich TeX/code/table node previews, viewport culling, zoom/pan controls, keyboard navigation, and click-to-jump editor synchronization ([#26](https://github.com/Ciao1019/ArcMD/pull/26), thanks to `@hyskr`).
- **Per-Space attachments folder and automatic relinking (`internal/app/attachmentdir.go`, `internal/space/space.go`)**: Configure a dedicated Space-wide attachments directory (`spaces.json` v10) from the Space menu or command bar, hide the attachments folder from the sidebar note tree, recalculate relative paths without duplicating files when moving notes within a Space, and automatically relink open and closed Markdown notes in the background when attachments are moved or renamed ([#27](https://github.com/Ciao1019/ArcMD/pull/27), [#25](https://github.com/Ciao1019/ArcMD/issues/25), thanks to `@Frieren924`).
- **Native `<kbd>` keycaps, raw HTML rendering, and HTML comments (`internal/document`, `internal/editor/mdstyle.go`, `internal/editor/markdown.go`, `internal/editor/livecompile.go`, `internal/editor/view.go`, `internal/editor/vectorpdf.go`)**: Render 3D rounded `<kbd>` keycaps across light/dark themes and vector PDF export (`Style.Kbd`, document format **9**), compile `<kbd>…</kbd>` and semantic inline HTML tags (`<u>`, `<ins>`, `<sup>`, `<sub>`, `<mark>`, `<br>`, `<q>`, `<var>`, `<dfn>`, `<cite>`, `<small>`, `<abbr>`, `<samp>`, `<tt>`, `<font color>`) live as you type with single-Backspace rollback, support `<div align="center|right">`, `<center>`, and `<hr>` blocks, and preserve both inline and standalone `<!-- ... -->` HTML comments losslessly while excluding hidden comments from HTML/PDF export, word counts, `#tags`, `[[wiki-links]]`, and mind maps ([#28](https://github.com/Ciao1019/ArcMD/pull/28), [#20](https://github.com/Ciao1019/ArcMD/issues/20), thanks to `@tajiaoyezi`).
- **Sidebar multi-select and batch file actions (`internal/app/multiselect.go`, `internal/app/treedrag.go`, `internal/app/crossspace.go`, `internal/app/palette.go`)**: Select multiple documents and folders with `⌘`-click (`Ctrl`-click on Windows/Linux) and `⇧`-click range selection, drag stacked selection cards with item-count pills to reorder, pin/unpin, move into folders, move across Spaces, add to Favorites, or open 2–4 selected notes in Split View, create a new folder containing the selected items, and undo batch moves or deletions in one click ([#21](https://github.com/Ciao1019/ArcMD/issues/21)).

### Mermaid, Math, Editor, and Platform Fixes

- **Full-width Mermaid sequence diagrams, `rect` shading, and vector zoom lightbox (`internal/mermaid/sequence.go`, `internal/editor/mermaid.go`)**: Lay out multi-phase `sequenceDiagram` blocks naturally across the text column without height-clamping shrinkage, render `rect rgb(...)` / `rgba(...)` phase background shading, and add a hover **Zoom** button (or double-click) opening a lossless vector zoom-and-pan diagram viewer ([#29](https://github.com/Ciao1019/ArcMD/issues/29)).
- **Display math `\tag` / `\tag*` equation numbering (`internal/tex`, `internal/editor/math.go`, `internal/editor/vectorpdf.go`)**: Parse and render right-aligned `\tag{...}` and unparenthesized `\tag*{...}` equation labels across single-line and multi-line display math blocks and vector PDF export ([#31](https://github.com/Ciao1019/ArcMD/issues/31)).
- **Preserve Windows and Unix hardlinks on save (`internal/fsutil`)**: Detect regular files with multiple hardlinks (`LinkCount > 1`) in `WriteFileAtomic` and fall back to in-place overwrite and truncation so saving hardlinked notes on Windows and Unix never breaks existing links ([#31](https://github.com/Ciao1019/ArcMD/issues/31)).
- **Readable inline rename contrast on selected items (`internal/app/sidebar.go`, `internal/app/favorites.go`)**: Clear selected-row light text overrides while renaming inline so document and folder names remain high-contrast and legible in both light and dark themes ([#30](https://github.com/Ciao1019/ArcMD/issues/30)).
- **Link boundary typing and macOS `⌘W` Dock lifecycle (`internal/document/engine.go`, `internal/editor/linkpopover.go`, `internal/app/app.go`)**: Avoid opening the link popover or extending link marks when clicking blank space after a link or typing at link start/end boundaries, and hide the main window on macOS `⌘W` / close button so ArcMD stays running in the Dock until `⌘Q` (restorable via Dock click or `⌘0`).

### Contributors

Special thanks to **`@hyskr`** ([#26](https://github.com/Ciao1019/ArcMD/pull/26)), **`@Frieren924`** ([#27](https://github.com/Ciao1019/ArcMD/pull/27)), and **`@tajiaoyezi`** ([#28](https://github.com/Ciao1019/ArcMD/pull/28)) for their merged pull requests in this release!

### Documentation

- Update `README.md`, `README.en.md`, `AGENTS.md`, `docs/architecture.md`, `docs/plugins.md`, and `tools/dev` for version `0.2.3`, WASM plugins and Cloud Sync, document mind maps, per-Space attachments folders, `<kbd>` / raw HTML support, and sidebar multi-selection.

### Data compatibility

Markdown (`.md`, `.markdown`, `.mdx`) remains the primary in-place format. Legacy `.arcmd` JSON advances to format **9** (adding optional `Style.Kbd` and `Block.Comments`, with automatic migration from formats **1–8**), and Space configuration (`spaces.json`) advances to format **10** (adding optional per-Space `attachmentsDir`, with automatic migration from earlier formats). Plugin configuration and state live under `plugins/`, while plugin secrets are stored separately in `credentials/` (`0600`).

### Downloads

Packages are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`. Signed update archives and manifests support in-app updates. The pure-Go WASM plugin sandbox (`wazero`), local `.zip` plugin installer, and bundled official Cloud Sync plugin (`dev.arcmd.cloud-sync`) are included; the remote plugin marketplace index and `process` runtime remain in development.

## 0.2.2

This release introduces pure-Go Excalidraw-compatible hand-drawn whiteboards across standalone files and Markdown documents, upgrades the MyGo UI runtime to `v0.10.0`, and resolves key editing bugs covering code block indentation, hierarchical `⌘A` / `Ctrl+A` selection, nested list indentation with single-Backspace tabs, and `Space` key viewport jumping.

### Native hand-drawn whiteboards

- **Pure-Go Excalidraw whiteboard engine (`internal/whiteboard`, `internal/editor/board*.go`, `internal/app/whiteboard.go`)**: Create standalone amphibious `.excalidraw.svg` (and `.excalidraw`) whiteboard documents (`⌥⌘B` / `Ctrl+Alt+B`, sidebar, or command bar), insert inline ```` ```excalidraw ```` blocks from `/`, or embed `![[*.excalidraw.svg]]` boards inside Markdown documents with double-click / modal editing and one-click extraction to standalone files.
- **Hand-drawn shapes, connectors, libraries, and Workspace integration**: Draw with 19 shape and connector tools (including rectangle, diamond, ellipse, triangle, parallelogram, hexagon, cylinder, cloud, star, callout, document, stadium, actor, freedraw, text, sticky note, frame, arrow, and line plus eraser and laser pointer), Rough-style strokes with hachure/cross-hatch/solid fills, magnetic arrow bindings with sharp/curved/elbowed routing, smart snap guides, Mermaid-to-whiteboard conversion, built-in and importable `.excalidrawlib` shape libraries (`whiteboard-library.excalidrawlib`), `[[wiki-link]]` badges and backlinks, Space Q&A indexing and element-level citation jumps, version history/restore, and pure-Go vector PDF and standalone HTML export.

### Editor and keyboard fixes

- **Code block visual tabs, soft-wrap indentation, paste recovery, and Enter/Tab behavior (`internal/editor/input.go`, `internal/editor/clipboard.go`, `internal/editor/codewrap.go`, `internal/editor/style.go`, `internal/editor/vectorpdf.go`, `internal/document/engine.go`)**: Render leading `\t` tabs visually in code blocks and vector PDFs, preserve visual leading indentation across soft-wrapped long lines, preserve and recover leading indentation when pasting HTML code snippets (`<pre>` / `white-space: pre`), auto-indent on `Enter` in code blocks while cleaning abandoned blank-line indentation, and support literal `\t` insertion plus multi-line `Tab` / `Shift+Tab` indent/outdent ([#19](https://github.com/Ciao1019/ArcMD/issues/19)).
- **Hierarchical `⌘A` / `Ctrl+A` Select All (`internal/editor/input.go`)**: Expand selection progressively on repeated `⌘A` / `Ctrl+A`—inline math body → current block or table cell → enclosing column or table → full document (plus all top-level blocks in block selection mode)—without jumping the viewport scroll position ([#18](https://github.com/Ciao1019/ArcMD/issues/18)).
- **Nested list indentation and single-Backspace tabs (`internal/editor/input.go`, `internal/document/engine.go`, `internal/editor/markdown.go`)**: Indent and outdent single or multi-item bullet, numbered, and task lists cleanly with `Tab` / `Shift+Tab`, step down indentation before unstyling on `Backspace` or empty `Enter`, preserve nested ordered-list levels across Markdown round-trips, and insert `\t` in prose so a single `Backspace` deletes the whole tab ([#17](https://github.com/Ciao1019/ArcMD/issues/17)).
- **Prevent `Space` paging while editing (`internal/editor/input.go`, `internal/editor/view.go`, `internal/editor/buffer.go`, `internal/editor/reading.go`)**: Consume `Space` and `Shift+Space` key events in the editable writing surface so MyGo does not scroll the page while typing or composing IME text, while keeping `Space` / `Shift+Space` viewport paging working cleanly in read-only mode without triggering the locked-page notice ([#16](https://github.com/Ciao1019/ArcMD/pull/16), [#7](https://github.com/Ciao1019/ArcMD/issues/7), thanks to `@Raspercival`).

### Runtime and performance

- **MyGo `v0.10.0` and baseline tracking (`go.mod`, `go.sum`, `internal/document/engine.go`, `internal/app/document.go`, `tools/perf/overlay.go`)**: Upgrade `github.com/egoist/mygo` from `v0.7.4` to `v0.10.0`—measuring **0.248 ms P50** typing and **0.447 ms P50** scrolling on the 1M-character mixed benchmark—and add leaf-scoped baseline run tracking (`OnBeforeLeafChange`) to avoid full-document dirty recomputation on single-leaf edits.

### Documentation

- Update `README.md`, `README.en.md`, `AGENTS.md`, `docs/building.md`, `tools/dev.sh`, `tools/perf/README.md`, and `.github/workflows/build.yml` for version `0.2.2`, hand-drawn whiteboards, and MyGo `v0.10.0`.

### Data compatibility

Document (`.md` and legacy `.arcmd` format **8**) and Space configuration (`spaces.json` format **9**) formats are unchanged from 0.2.1. Spaces may also contain optional Excalidraw-compatible `.excalidraw.svg` / `.excalidraw` whiteboard files, and the configuration directory may store user whiteboard library items in `whiteboard-library.excalidrawlib`.

### Downloads

Packages are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`. Signed update archives and manifests support in-app updates. The plugin marketplace and plugin execution runtimes remain unavailable.

## 0.2.1

This release upgrades PDF export to a pure-Go vector pipeline with hierarchical outlines and clickable links, adds native Mermaid diagram rendering, `\boldsymbol` bold math fonts, and Obsidian `![[...]]` image embed compatibility, speeds up large-document editing and command-bar discovery with Pinyin/multi-keyword search and persistent caching, introduces named version milestones with grapheme-level inline diffs, and resolves Windows shortcut and path-handling issues.

### Vector PDF export and native Mermaid diagrams

- **Pure-Go vector PDF export (`internal/pdf`, `internal/editor/vectorpdf.go`)**: Export selectable, searchable PDFs directly as scalable vector paths, rectangles, and embedded Type 3 glyph subsets from KaTeX math (regular, bold, italic, and bold-italic) and system fonts with `/ToUnicode` mappings—eliminating full-page raster JPEG streams while embedding opaque images cleanly. Exported PDFs include hierarchical `/Outlines` bookmarks generated from document headings and clickable `/Link` annotations for external URLs and internal `#heading` anchors.
- **Native Mermaid diagrams (`internal/mermaid`, `internal/editor/mermaid.go`)**: Render `flowchart` / `graph` (layered layout, subgraphs, 11 node shapes, solid/dashed/thick labeled edges) and `sequenceDiagram` (participants, actors, sync/async arrows, activations, notes, and `alt`/`opt`/`loop`/`par` fragments) directly in Go with light/dark theme tokens—no JavaScript or webview. Focusing a Mermaid block opens an editing card with live diagram preview above a monospace source editor (`↵↵` or `Tab` exits below); diagrams insert from `/` or the command bar and export into both standalone HTML and vector PDFs.

### Search, code blocks, math, and version history

- **Mandarin Pinyin, multi-keyword search, and persistent index cache (`internal/pinyin`, `internal/fuzzy`, `internal/search`)**: Match Chinese document titles and Space/folder hints by full Pinyin or initials (e.g. `zb` or `zhoubao`), combine whitespace-separated tokens across titles and full-text search, jump directly to matched fallback terms in the editor, and persist an atomic `0600` disk index snapshot (`search-cache.bin`) for instant startup search.
- **Stateful incremental syntax highlighting and code soft-wrap toggle (`internal/editor/highlight.go`, `internal/editor/codewrap.go`)**: Upgrade code blocks to a line-cached stateful lexer supporting 17 languages (Go, Rust, C/C++/Java, JS/TS, Python, Ruby, PHP, Shell, JSON/JSONC, YAML, TOML, SQL, HTML, CSS, Markdown, and Mermaid), live ```` ```lang ```` fence conversion on Enter, a **Settings › General** default wrap preference (`codeNoWrap`), and per-block wrap toggles with horizontal scrolling.
- **Native `\boldsymbol` math rendering (`internal/tex`, `internal/editor/math.go`)**: Parse and render `\boldsymbol{...}` across display math, inline math, bookmark previews, and vector PDF export using embedded unmodified `KaTeX_Main-Bold.ttf` and `KaTeX_Math-BoldItalic.ttf` faces (`9b2280d`), carrying scoped bold styling and glyph cache keys while preserving operator spacing, limits, and integral upper-hook clearance ([#4](https://github.com/Ciao1019/ArcMD/pull/4), thanks to `@Raspercival`).
- **Version milestones, grapheme-level inline diffs, and Fenwick virtualization (`internal/history`, `internal/app/versions.go`, `internal/editor/fenwick.go`)**: Save, rename, and filter protected named milestones in `.arcmd/history` (`labels.json`), highlight exact intra-line character and word edits with Unicode grapheme-aware LCS diffing, and index virtualized row heights with an `O(log N)` Fenwick tree for large documents.

### Obsidian compatibility and Windows fixes

- **Obsidian `![[...]]` image embeds and Space attachment lookup (`internal/editor/markdown.go`, `internal/wiki/wiki.go`, `internal/app/document.go`, `internal/app/relocate.go`)**: Import standalone and back-to-back Obsidian image embeds (`![[image.png]]`, `![[folder/image.png|360]]`, `![[image.png|360x240]]`, and `![[image.png|caption|width]]`) into native image blocks while preserving untouched `![[...]]` source lines verbatim on save, excluding `![[...]]` embeds from note wiki-links and `[[` completion, and resolving Space-root or bare attachment filenames across non-hidden Space directories while keeping External Space isolation strict ([#6](https://github.com/Ciao1019/ArcMD/issues/6)).
- **Windows shortcut defaults, menu labels, and path error handling (`internal/editor/keys.go`, `internal/app/keymap.go`, `internal/fsutil/fsutil.go`, `internal/vault/vault.go`, `internal/prefs/secrets.go`, `internal/app/document.go`)**: Bind `overview`, `prev-bookmark`, and `next-bookmark` to `Ctrl+Alt+S` / `Ctrl+Alt+Up/Down` outside macOS so they do not collapse into `Ctrl+S` or `Ctrl+Up/Down`, format non-macOS `Combo.Label()` values as `Ctrl+Shift+K`, distinguish regular-file path blockers from missing files under Windows `ERROR_PATH_NOT_FOUND`, and run `go test ./...` on `windows-2022` in CI ([#5](https://github.com/Ciao1019/ArcMD/issues/5)).

### Documentation

- Update `README.md`, `README.en.md`, `AGENTS.md`, and `third_party/README.md` for version 0.2.1, vector PDF export, native Mermaid diagrams, `\boldsymbol`, Pinyin/cached search, version milestones, Obsidian `![[...]]` image embeds, and Windows fixes.

### Data compatibility

Document (`.md` and legacy `.arcmd` format **8**) and Space configuration (`spaces.json` format **9**) formats are unchanged from 0.2.0. Preferences (`prefs.json` v1) add an optional `codeNoWrap` boolean; document history adds an optional `.arcmd/history/<doc>/labels.json` milestone map; and the configuration directory stores an optional regenerable `search-cache.bin` snapshot.

### Downloads

Packages are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`. Signed update archives and manifests support in-app updates. The plugin marketplace and plugin execution runtimes remain unavailable.

## 0.2.0

This release introduces **Space Q&A**—a built-in, read-only AI research agent that searches and reads a Space's notes directly without a vector database—alongside viewport-aware floating menus, smarter live Markdown and display-math input, and large-document virtualization.

### Space Q&A

- **Zero-index agentic search and reading**: Press `⌘J` (or click the toolbar Q&A icon) to open a per-Space side panel. Instead of building a vector index, the agent explores a live, line-numbered Markdown projection of the Space—including unsaved edits in open documents and registered External space files—using parallel read-only tools (`glob`, case-insensitive and regex `grep`, `read`, `outline`, and `links` for wiki-links, backlinks, and `#tags`) within a bounded 16-step budget, treating note content strictly as untrusted data rather than instructions.
- **Interactive inline citations and gliding previews**: Answers cite exact `[path#L12-L18]` ranges rendered as inline monogram source chips with `+N` multi-source badges. Hovering or focusing a chip highlights the supporting claim in the answer and floats a gliding preview card beside the panel with the document icon, section heading, line range, and recalled excerpt; expanding the stacked-monogram **Sources** footer syncs hover highlights bidirectionally with inline claims, and clicking any chip or source jumps straight to the cited block in the editor with a highlight glow.
- **Paced streaming, exploration timeline, and native polish**: Streamed Markdown answers (headings, lists, blockquotes, code blocks, tables, and inline marks) use adaptive balanced pacing and per-character fade-in, paired with a collapsible step-by-step search/read timeline, a `Jump to latest` pill while reading earlier passages, localized error states with one-click retry (plus automatic retries on transient 429/5xx/stream cutoffs before text starts), and a pointer-tracking ghost avatar.
- **Bring-your-own Chat Completions model and CLI runner**: Configure **Settings › AI Q&A** with presets for **OpenAI**, **DeepSeek** (with automatic `reasoning_content` replay across tool calls), **OpenRouter**, local **Ollama** (keyless `localhost` HTTP supported; remote endpoints require `https://`), or any custom Chat Completions service, including one-click `/models` fetching and a searchable model picker. API keys are stored atomically outside `prefs.json` and Space folders in `credentials/ai-api-key` (`0600`). Run `arcmd ask` in the terminal to inspect tool traces and verify citations from the command line.

### Fixes and editor improvements

- **Viewport-aware floating menus and submenus**: Flip block-handle menus, `/`, `[[`, and `:`/`@` completion menus, callout color/icon pickers, and code-language pickers above the anchor when bottom viewport space is tight, clamp height with inner scrolling when neither side fits full height, keep side submenus (`Indent and Alignment`, `Color`) inside horizontal and vertical window bounds, and keep `/`, completion, and command-bar selections scrolled into view during arrow-key navigation ([#2](https://github.com/Ciao1019/ArcMD/issues/2)).
- **Reverse live Markdown and predictive display math**: Prepending block prefixes (`#`–`###### `, `> `, `- `, `1. `, `- [ ] `) or opening inline delimiters (`**`, `*`, `~~`, `` ` ``) before existing text now compiles in place while preserving trailing content, with single-Backspace rollback to literal syntax. Typing `$$` in an empty paragraph immediately opens a display-math card (`Backspace` or `Esc` restores literal `$$`), single-line `$$ … $$` compiles live, and `$$ ` opens display math even when auto-pairing is off.
- **Large-document virtualization and O(1) dirty tracking**: Virtualize offscreen paragraph shaping on documents exceeding 800 leaves or 120,000 characters with pointer-free 128-bit run fingerprints and bounded LRU caches; replace full-document JSON baseline clones with streaming digests and leaf-level dirty tracking; keep single-leaf IME composition and inline formatting clone-free; extract plain text directly from Markdown when indexing search; defer backlink/tag footer recomputation while actively typing in long documents; and ignore atomic-save temp-dotfile overwrites in the directory watcher.

### Documentation

- Refresh `README.md`, `README.en.md`, `AGENTS.md`, `docs/architecture.md`, `docs/plugins.md`, and `third_party/` notices for Space Q&A and version 0.2.0.

### Data compatibility

Document (`.md` and legacy `.arcmd` format **8**) and Space configuration (`spaces.json` format **9**) formats are unchanged from 0.1.0. Preferences (`prefs.json` v1) add optional `ai` service fields (`provider`, `baseURL`, `model`), while the API key is stored separately in `credentials/ai-api-key`. Older releases ignore unknown preference fields.

### Downloads

Packages are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`. Signed update archives and manifests support in-app updates. The plugin marketplace and plugin execution runtimes remain unavailable.

## 0.1.0

This release makes standard `.md` Markdown the primary document format, adds a built-in External space for standalone files, and brings fluid motion and tactile micro-interactions across typing, math, tables, images, and the sidebar.

### Native Markdown and external files

- Save and autosave `.md`, `.markdown`, and `.mdx` documents directly in place without creating sidecar `.arcmd` copies. Unmodified top-level blocks preserve their original Markdown formatting, while rich attributes—colors, highlights, hand-drawn annotations, callouts, toggles, merged or colored tables, custom two-column widths, and page icons, covers, and word goals—round-trip losslessly through standard Markdown, semantic HTML, and YAML frontmatter.
- Open standalone files outside any Space in a built-in **External** space (`Open File…` or OS file associations) without scanning parent folders. Edits save in place, images resolve relative to each file's folder, and removing an entry drops only the reference. Legacy `.arcmd` documents and snapshots remain supported.

### Fluid writing and micro-interactions

- Glide the caret smoothly across characters, lines, and math capsules; scroll with interruptible exponential damping for typewriter mode, edge tracking, and search or footnote jumps; and animate block, fold, indent, and table row/column displacement without disturbing document coordinates.
- Compile inline `**bold**`, `*italic*`, `~~strike~~`, `` `code` ``, `--`, `...`, and `---` live as you type, with one-keystroke Backspace rollback to literal text. Auto-pair brackets, smart curly quotes, and inline `$…$` math with soft scope highlights and `Tab` jump-out badges.
- Preview inline `$…$` TeX in a floating source capsule below the line without shifting baselines, and edit display math in a unified preview-and-source card (`↵↵` or `Tab` to continue prose).
- Unfold `| A | B |` pipe headers into native tables on Enter, drag table rows and columns to reorder, resize two-column seams alongside table columns and split panes with `50% · 50%` magnetic snap pills, and toggle task checkboxes with spring motion.
- Preview dragged images as tilted Polaroid cards that spring upright on drop, size local images immediately from file headers without layout jumps, open double-clicked images in a damped hero lightbox, and save documents and history snapshots asynchronously off the UI thread.
- Refine sidebar drag-and-drop with floating cards and dashed insertion slots, inline hover `+ New Document` seams, instant zero-blocking command bar opening, directional back/forward transitions, and synchronized rich-text ⇄ Markdown preview cross-fades.

### Documentation

- Refresh the Chinese and English READMEs around a top-of-page fluid writing showcase and rebuild all localized vector animations from a unified `tools/readme-art` generator.

### Data compatibility

ArcMD 0.1.0 writes Space configuration format **9** (adding the built-in External space map) and continues to read and write legacy `.arcmd` document format **8** alongside native `.md` files. Older releases cannot open `spaces.json` v9; keep a copy of your configuration directory if you need to return to an earlier version.

### Downloads

Packages are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`. Signed update archives and manifests support in-app updates. The plugin marketplace and plugin execution runtimes remain unavailable.

## 0.0.11

This release adds hand-drawn annotations, more ways to write and organize documents, and broad improvements to the editor's algorithms for long documents.

### Writing and expression

- Mark text with 12 hand-drawn styles, including circles, waves, highlights, arrows, brackets, and boxes. Choose colors, edit existing marks, and watch strokes draw themselves in.
- Select multiple blocks with the keyboard or margin, then move, indent, duplicate, convert, or delete them together. Add toggle blocks to fold a section of notes.
- Insert emoji with shortcodes such as `:smile:` and use `@` for dates and document links. Optional automatic spacing separates Chinese and Latin text.
- Set a document word goal and see estimated reading time. Choose Chinese or English UI, font family, page width, text size, and line height.
- Paste CSV or tab-separated content as tables and sort table rows by a column.

### Documents and media

- Create documents from Space templates, with date, time, weekday, and title placeholders. Open or create today's note with one command.
- Find and replace across documents, rename or merge tags, and sort folders by name or modification time. The command bar remembers recent commands.
- Move a document into its own native window while preserving its cursor, scroll position, and undo history.
- Play animated GIFs and crop still images into a new asset while keeping the original. Export documents as standalone HTML pages alongside Markdown and PDF.
- Undo document deletion and moves from the notification. Refine sidebar, Space, and document navigation behavior.

### Editor performance

- Index UTF-16 and UTF-8 positions with Fenwick trees, reuse stable block IDs, and read only the relevant text ranges for ordinary input and word navigation.
- Update local layouts, footnote references, word counts, and search results incrementally. Cull offscreen rows and decorations, virtualize long outlines, and avoid full-document snapshots during repeated IME candidate updates.
- On the million-character mixed fixture, CPU scene construction is **0.273 ms P50 / 0.291 ms P95** for typing and **0.271 ms / 0.306 ms** for backspace. Typing with search open takes **0.281 ms P50**, including event handling; repeated IME candidate updates take **0.264 ms P50**, excluding composition start and commit.
- These measurements cover native event handling and CPU scene construction as specified in the [performance report](https://github.com/Ciao1019/ArcMD/blob/v0.0.11/docs/performance.md), not GPU presentation or end-to-end display latency. Existing editing interactions and full-layout fallbacks are retained.

### Documentation

- Refresh both READMEs with the current feature set and optimized performance results, without test dates.
- Add smooth, looping Chinese and English annotation SVGs, original demo documents, and a Go artwork generator.

### Data compatibility

ArcMD 0.0.11 writes document format **8** and Space configuration format **8**, migrating older formats when saved. Documents gain annotations, toggle blocks, and word goals; Space configuration gains folder sorting. Older releases cannot open the upgraded formats. Keep a copy of documents and configuration if you need to return to an earlier version.

### Downloads

Packages are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`. Signed update archives and manifests support in-app updates. The plugin marketplace and plugin execution runtimes remain unavailable.

## 0.0.9

This update fixes jumping while selecting text across screens and replaces the README demonstrations with smooth vector animations.

### Fixes

- Keep the selection endpoint under the pointer while scrolling, even when the pointer stays still. Dragging and releasing no longer pull the page back to the caret, including in typewriter mode ([#1](https://github.com/Ciao1019/ArcMD/issues/1)).
- Scroll smoothly at the viewport edges, preserve manual mouse-wheel scrolling, and stop selection scrolling on release or window focus loss.
- Copy selected text without changing the viewport or selection.
- Add regression coverage for touchpad scrolling, mouse-wheel animation, reverse selection, viewport boundaries, multiple clicks, and inset editors with the outline open.

### Documentation

- Replace the Chinese and English theme and bookmark demonstrations with lightweight, self-contained SVG animations in the README hero's style.
- Animate theme colors, multi-color gradients, translucent frosted material, and light/dark appearance continuously. Animate bookmark placement, outline navigation, and the all-bookmarks command bar.
- Keep seamless loops and reduced-motion illustrations, and include a reproducible vector-art generator.

### Data compatibility

Document, Space configuration, and preference formats are unchanged from 0.0.8.

### Downloads

Packages are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`. Signed update archives and manifests support in-app updates.

## 0.0.8

This update fixes the cursor position after pasting rich content and adds native-client demonstrations to the README.

### Fixes

- Place the cursor at the end of the pasted content, including the final wrapped line, so continued typing appends to the paste instead of appearing at the start of its last block.
- Find the final editable leaf when pasting tables or columns, including merged table cells, while preserving the destination's surrounding text and undo/redo selection.
- Add regression coverage for native rich text, HTML, Markdown, plain text, CRLF line endings, emoji, and narrow and wide editor layouts.

### Documentation

- Update the Chinese and English READMEs with animated SVG demonstrations of space switching, theme colors and gradients, translucency, and bookmarks, captured from the locally installed client.
- Include a separately labeled material illustration for background blur and tint, plus reduced-motion support and capture provenance.

### Data compatibility

Document, Space configuration, and preference formats are unchanged from 0.0.7.

### Downloads

Packages are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`. Signed update archives and manifests support in-app updates.

## 0.0.7

This release adds a guided tour that introduces ArcMD the first time it opens.

### Guided tour

- A short tour walks through creating spaces, theme colors, swiping between spaces, bookmarks, pinned documents, and favorites. A spotlight glides to the part of the window each step is about, and every step has a small animated illustration in the space's own colors.
- The step on theme colors opens the real theme editor and gently moves its colors, so the whole window shows the live preview. Nothing is saved: the space keeps its theme when the step ends.
- The tour appears once: on the first launch of a new installation, and on the first launch after updating from an earlier version. Finishing or skipping it keeps it from appearing again; quitting halfway shows it on the next launch.
- Use ← and → to move between steps, Enter to continue, and Esc to skip. Replay it at any time from the command bar ("新手教程") or Settings › About.
- The tour only points: it does not change any space or document, and it honors the system's reduced-motion preference.

### Data compatibility

Document and Space configuration formats are unchanged from 0.0.6. Preferences gain a `tourSeen` flag; older ArcMD releases ignore it.

### Downloads

Packages are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`. Signed update archives and manifests support in-app updates from earlier releases.

ArcMD remains an early preview. macOS packages use ad-hoc signing and are not notarized; Windows packages are unsigned. The plugin marketplace and plugin execution runtimes remain unavailable.

## 0.0.6

This release brings the full set of new writing and reading features, together with all security and data-safety fixes from 0.0.5.

### Writing and navigation

- Bookmark passages, rename bookmarks, find them in the outline and global command bar, and jump between documents. Formula bookmarks include rendered previews.
- Write inline and block TeX with live source previews, `$$` input, and formula clipboard exchange. Native formula rendering includes embedded KaTeX fonts and their licenses; it supports ArcMD's TeX subset.
- Add footnotes with automatic numbering, jump to their definitions, and return to the reference.
- Use superscript and subscript, including Markdown and HTML interchange.
- Copy and paste rich Markdown and HTML content, including tables and columns.
- Edit links in an anchored popover and preview local wiki-link targets on hover.
- Resize images with the pointer or keyboard and save their widths with the document. The image viewer supports continuous zoom and panning.
- Automatically pair Chinese and English brackets and quotes, wrap selected text, and delete empty pairs together. Pairing can be disabled in settings.
- Adjust reading font size and line height in preferences.
- Lock individual editors or split panes for read-only viewing.
- Edit columns with clickable empty areas, Tab navigation, and responsive stacking in narrow layouts.
- Click gaps between or after closed blocks to insert a paragraph.
- Use reorganized More and settings menus. Rename sidebar documents and folders from their context menu; double-click no longer starts renaming.

### Security and data safety

All five fixes from 0.0.5 remain included: save-conflict read failures preserve unsaved edits; Space paths reject escaping symbolic links and stop folder-link cycles; malformed table cells produce load errors instead of panics; case-only renames cannot overwrite a different existing file; and plugin requests require HTTPS at every redirect. Regression tests, document-decoder fuzz coverage, and Linux case-sensitive filesystem checks are included.

### Data compatibility

ArcMD 0.0.6 writes document format **6** and Space configuration format **7**. It reads and migrates older formats. Documents are written in the new format when saved, and Space configuration is upgraded when persisted. Older ArcMD releases cannot read these upgraded files. Back up documents and configuration before upgrading if you need to return to an older release.

### Downloads

Packages are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`. Signed update archives, delta patches, and five `update-*.json` manifests support in-app updates.

ArcMD remains an early preview. macOS packages use ad-hoc signing and are not notarized; Windows packages are unsigned. Windows 32-bit, the plugin marketplace, and plugin execution runtimes remain unavailable. Keep `.arcmd` originals to preserve all rich-text features.

## 0.0.5

A security and data-safety patch release. Existing editing features, UI, and the document format remain unchanged from 0.0.4.

- Stop saving when the on-disk document cannot be read for conflict checking. Unsaved edits remain available, and external changes are not overwritten after a read failure.
- Reject document paths whose symbolic links resolve outside their Space, including paths for new files. Preserve valid links within a Space and stop recursive folder-link cycles. Relative Markdown images such as `../images/` remain supported.
- Reject malformed table cells with a document-load error instead of panicking. Damaged documents remain untouched on disk.
- Refuse case-only renames when the destination is a different existing file on a case-sensitive filesystem. Normal case-only renames remain supported.
- Require HTTPS for plugin index and package requests, including every redirect. The plugin marketplace and runtime remain unavailable in this release.
- Add regression coverage, document-decoder fuzz testing, and Linux CI coverage for case-sensitive file operations.

Downloads are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`.

## 0.0.4

A macOS application-icon correction for the hand-drawn beaver identity.

- Normalize the icon tile to the macOS grid and make its interior opaque, so macOS Tahoe no longer shrinks it inside an extra gray background.
- Preserve the approved beaver illustration and ivory paper background. The horizontal README artwork is unchanged.
- Application features remain the same as 0.0.2; unreleased plugin work is not included.

## 0.0.3

A logo-only release introducing ArcMD’s hand-drawn beaver identity.

- Replace the application icon with the new beaver artwork, including dedicated small-size macOS icons.
- Use the horizontal ArcMD logo in the Chinese and English READMEs.
- Application features remain the same as 0.0.2. The plugin marketplace/runtime work is not included.

Downloads are available for macOS (Apple Silicon and Intel), Windows x64, and Linux (x64 and ARM64). Verify downloads against `SHA256SUMS.txt`.

## 0.0.2

This release improves images, document moves, system file opening, and PDF export.

### Improvements

- Open ArcMD and Markdown documents through system file associations, Dock drops, or development command-line arguments. Files reuse the closest existing space, or add their parent folder as a space, without converting or copying the original on open.
- Display images at their natural proportions, with a full-size preview and editable descriptions. Missing or unreadable images now show recovery actions to choose a replacement or locate the original; replacements support undo and redo.
- Load local Markdown images from parent folders, including URL-encoded filenames and GIF first frames.
- Export PDFs page by page with progress and cancellation, keeping memory use bounded. Text and table content can now be selected, copied, and searched in the exported PDF.

### Fixes

- Keep images, covers, undo/redo states, and version history together when moving documents or folders, including across spaces. Shared images remain available, filename collisions are handled without overwriting, and resource failures roll back the move.
- Resolve wiki links in the source document's space first. Renaming a document updates links that resolved to it without changing links to same-named documents in other spaces.
- Keep toolbar controls clear of native window buttons in normal, focus, and split views, including narrow windows and long document titles.

### Downloads

| Platform | Architecture | Packages |
| --- | --- | --- |
| macOS | Apple Silicon | `arcmd-0.0.2-arm64.dmg` |
| macOS | Intel | `arcmd-0.0.2-amd64.dmg` |
| Windows | x64 | `arcmd-setup-0.0.2-amd64.exe`, `arcmd-0.0.2-windows-amd64.zip` |
| Linux | x64 | `arcmd_0.0.2_amd64.deb`, `arcmd-0.0.2-linux-amd64.tar.gz` |
| Linux | ARM64 | `arcmd_0.0.2_arm64.deb`, `arcmd-0.0.2-linux-arm64.tar.gz` |

Verify downloads against `SHA256SUMS.txt`. The additional `update-*.json` manifests and signed `.tar.gz` archives support application updates.

### Preview limitations

ArcMD remains an early preview. macOS packages use ad-hoc signing and are not notarized; Windows packages are unsigned. Windows 32-bit and the plugin marketplace/runtime are not yet available. GIFs display their first frame, and PDF formulas and images remain raster content. Keep `.arcmd` originals to preserve all rich-text features.

## 0.0.1

The first ArcMD release: a native rich-text editor built in Go, inspired by Arc.

- Organize local documents in colorful spaces with favorites, pinned documents, folders, and search.
- Reorder spaces by dragging their cards in the library or using the arrow keys; the space switcher follows the saved order.
- Write with headings, lists, tasks, tables, code blocks, images, callouts, and columns.
- Navigate with the command palette, document outlines, links, and up to four split panes.
- Import and export Markdown while keeping full document structure in local `.arcmd` files.
- Keep work with autosave, version history, external-change detection, and recently deleted items.
- Receive signed application updates through GitHub Releases.

### Downloads

| Platform | Architecture | Packages |
| --- | --- | --- |
| macOS | Apple Silicon | `arcmd-0.0.1-arm64.dmg` |
| macOS | Intel | `arcmd-0.0.1-amd64.dmg` |
| Windows | x64 | `arcmd-setup-0.0.1-amd64.exe`, `arcmd-0.0.1-windows-amd64.zip` |
| Linux | x64 | `arcmd_0.0.1_amd64.deb`, `arcmd-0.0.1-linux-amd64.tar.gz` |
| Linux | ARM64 | `arcmd_0.0.1_arm64.deb`, `arcmd-0.0.1-linux-arm64.tar.gz` |

Verify downloads against `SHA256SUMS.txt`. The additional `update-*.json` manifests and signed `.tar.gz` archives support application updates.

### Preview limitations

ArcMD is an early preview; macOS is the primary development platform. macOS packages use ad-hoc signing and are not notarized, and Windows packages are unsigned. Update signatures verify application updates; they do not replace operating-system code signing.

Windows 32-bit is unavailable because MyGo v0.7.4 has no working GUI backend for it. The plugin marketplace and plugin execution runtime are not yet available. Markdown export cannot preserve every rich-text feature; retain `.arcmd` files as the complete originals.
