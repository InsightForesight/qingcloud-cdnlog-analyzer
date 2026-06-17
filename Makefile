.PHONY: build clean run test install help

# 默认使用中国代理
GOPROXY=https://goproxy.cn,direct

build:
	GOPROXY=$(GOPROXY) go build -o qingcloud-cdnlog-analyzer

clean:
	rm -f qingcloud-cdnlog-analyzer

run: build
	./qingcloud-cdnlog-analyzer test/test.log

test: build
	./qingcloud-cdnlog-analyzer -n 10 test/test.log

install: build
	sudo cp qingcloud-cdnlog-analyzer /usr/local/bin/

help:
	@echo "QingCloud CDN Log Analyzer - Makefile Commands"
	@echo ""
	@echo "  make build   - 编译程序"
	@echo "  make clean   - 清理编译文件"
	@echo "  make run     - 使用测试文件运行"
	@echo "  make test    - 使用TOP 10运行测试"
	@echo "  make install - 安装到系统 (/usr/local/bin)"
	@echo "  make help    - 显示帮助信息"