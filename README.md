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

```bash
# 分析单个文件
./qingcloud-cdnlog-analyzer log.txt

# 分析多个文件
./qingcloud-cdnlog-analyzer log1.txt log2.txt log3.txt

# 使用通配符
./qingcloud-cdnlog-analyzer *.log
./qingcloud-cdnlog-analyzer /var/log/nginx/access*.log

# 指定TOP N数量 (默认为100)
./qingcloud-cdnlog-analyzer -n 50 log.txt
./qingcloud-cdnlog-analyzer -n 20 *.log

# 安装到系统
make install
qingcloud-cdnlog-analyzer *.log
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