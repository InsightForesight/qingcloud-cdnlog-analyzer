# QingCloud CDN Log Analyzer

青云 CDN 日志分析工具 - 一个用于分析 CDN 日志文件的终端 TUI 工具。

## 功能特性

- ✅ 支持多个文件和通配符模式
- ✅ 统计总流量和总访问次数
- ✅ TOP N IP统计（含dig查询IP归属）
- ✅ TOP N User-Agent统计
- ✅ TOP N 被访问资源及各自流量
- ✅ TOP N 被拒绝访问的User-Agent (4xx状态码)
- ✅ 分屏展示，可切换屏幕
- ✅ 滚动浏览功能
- ✅ 批量下载 CDN 日志文件

## 编译

```bash
# 使用中国代理加速下载
GOPROXY=https://goproxy.cn,direct go mod tidy

# 编译程序
go build -o qingcloud-cdnlog-analyzer

# 或使用 Makefile
make build
```

## 使用方法

程序提供两个子命令：`analyze`（分析日志）和 `download`（批量下载）。

### 分析日志 (analyze)

```bash
# 分析单个文件
./qingcloud-cdnlog-analyzer analyze log.txt

# 分析多个文件
./qingcloud-cdnlog-analyzer analyze log1.txt log2.txt log3.txt

# 使用通配符
./qingcloud-cdnlog-analyzer analyze *.log
./qingcloud-cdnlog-analyzer analyze /var/log/nginx/access*.log

# 指定TOP N数量 (默认为100)
./qingcloud-cdnlog-analyzer analyze -n 50 log.txt
./qingcloud-cdnlog-analyzer analyze -n 20 *.log

# 简写模式（直接指定文件）
./qingcloud-cdnlog-analyzer log.txt
./qingcloud-cdnlog-analyzer -n 50 *.log

# 安装到系统
make install
qingcloud-cdnlog-analyzer analyze *.log
```

### 批量下载日志 (download)

从青云 CDN 日志下载页面的 HTML 表格中批量下载日志文件。

```bash
# 基本用法（下载后自动解压为 .log 文件）
./qingcloud-cdnlog-analyzer download -html table.html

# 指定输出目录（默认为 logs）
./qingcloud-cdnlog-analyzer download -html table.html -output mylogs

# 保留 .gz 文件不解压
./qingcloud-cdnlog-analyzer download -html table.html -no-decompress

# 指定并发下载数（默认为5）
./qingcloud-cdnlog-analyzer download -html table.html -concurrent 10

# 使用时间范围过滤
./qingcloud-cdnlog-analyzer download -html table.html -time 2026-06-16
./qingcloud-cdnlog-analyzer download -html table.html -time 2026-06-16-2230
./qingcloud-cdnlog-analyzer download -html table.html -time 2026-06-16-2030-2259
```

**注意：** 如果不指定 `-time` 参数，默认下载最近一天的日志文件。

#### 时间范围过滤

使用 `-time` 参数可以筛选指定时间段的日志：

| 格式 | 说明 | 示例 |
|------|------|------|
| `YYYY-MM-DD` | 下载当天的所有日志 | `-time 2026-06-16` |
| `YYYY-MM-DD-HHMM` | 下载指定时间点的日志 | `-time 2026-06-16-2230` |
| `YYYY-MM-DD-HHMM-HHMM` | 下载指定时间区间的日志 | `-time 2026-06-16-2030-2259` |

**示例说明：**
- `-time 2026-06-16`：下载 2026年6月16日 所有时段的日志文件
- `-time 2026-06-16-2230`：仅下载 22:30 时间段的日志
- `-time 2026-06-16-2030-2259`：下载 20:30 到 22:59 之间所有时段的日志

**时间格式支持：** 月份和日期可以不带前导零，如 `2026-6-16` 等同于 `2026-06-16`。

#### 中断处理

下载过程中按 `Ctrl+C` 中断时，程序会自动清理：
- 正在下载但未完成的 `.gz` 文件
- 已下载但未解压的 `.gz` 文件

已成功下载并解压的 `.log` 文件会保留。

#### 如何获取 table.html

table.html 文件需要从青云控制台获取：

1. 登录青云控制台：https://console.qingcloud.com
2. 进入 **CDN 服务** -> **日志下载** 页面
3. 在浏览器中查看日志列表表格
4. 右键点击表格 -> **检查元素** (Inspect)
5. 找到 `<table>` 元素（包含 `<tbody>`），复制整个 table 的 HTML
6. 将复制的内容保存为文件，例如 `table.html`

**示例 table.html 结构：**
```html
<table class="table table-bordered table-hover">
  <tbody>
    <tr>
      <td>2026-06-16 23:30-23:59</td>
      <td>12345678</td>
      <td><a href="http://.../xxx.log.gz?wskey=...">下载</a></td>
    </tr>
    <!-- 更多行... -->
  </tbody>
</table>
```

## 界面操作

### 屏幕切换
- `[` 或 `Left` 或 `h` - 上一个屏幕
- `]` 或 `Right` 或 `l` - 下一个屏幕
- `1-5` - 直接跳转到指定屏幕

### 内容滚动
- `↑` 或 `k` - 向上滚动
- `↓` 或 `j` - 向下滚动
- 鼠标滚轮 - 滚动内容

### 退出
- `q` 或 `Ctrl+C` - 退出程序

## 屏幕说明

### 1. Overview (概览)
显示基本信息：
- 分析的文件列表
- 总请求数
- 总流量大小
- **预估费用**（基于中国大陆阶梯计价）
- TOP N 设置值

#### CDN费用计算规则

中国大陆地区流量阶梯计价（按月累计）：

| 流量阶梯 | 价格（元/GB） |
|---------|-------------|
| [0GB, 3TB) | 0.23 |
| [3TB, 10TB) | 0.22 |
| [10TB, 50TB) | 0.21 |
| [50TB, 200TB) | 0.20 |
| [200TB, 500TB) | 0.18 |
| [500TB, +∞) | 0.15 |

**计费说明：**
- 流量按月累计，阶梯价格累进计算
- 每月初流量清零重新累计
- 程序显示的费用为预估金额，实际费用以服务商账单为准

### 2. Top IPs (TOP IP统计)
显示TOP N IP及其：
- 请求次数
- 传输流量
- IP归属 (通过dig查询)

### 3. Top UAs (TOP User-Agent统计)
显示TOP N User-Agent及其：
- 请求次数
- 传输流量

### 4. Top Resources (TOP 资源统计)
显示TOP N 被访问资源及其：
- 请求次数
- 传输流量

### 5. Blocked UAs (被拒绝的UA统计)
显示TOP N 被拒绝访问的User-Agent (状态码4xx)及其：
- 请求次数
- 传输流量

## 日志格式支持

支持标准的Nginx/Apache CDN日志格式：
```
IP - - [时间] "请求方法 URL HTTP版本" 状态码 流量 "Referer" "User-Agent"
```

示例：
```
102.217.85.162 - - [14/Jun/2026:20:05:54 +0800] "GET https://cdn.example.com/image.png HTTP/1.1" 403 2398 "-" "Mozilla/5.0 ..."
```

## IP归属查询

程序会使用以下命令查询IP归属：
- `dig +short -x <IP>` - DNS反向查询
- 如果dig查询失败，会尝试使用 `whois <IP>` 查询

## 性能说明

- 程序会并发查询TOP N IP的归属信息
- 对于大量日志文件，解析时间取决于文件大小
- 使用交替屏幕缓冲区，退出后不会留下残留内容

## 技术栈

- Go 1.21+
- Bubble Tea - TUI框架
- Bubbles - UI组件库
- Lip Gloss - 样式库