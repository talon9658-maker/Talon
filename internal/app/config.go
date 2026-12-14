package app

import (
	"flag"
	"fmt"
	"net/netip"
	"strings"
)

type Config struct {
	Listen  string
	DataDir string
}

func ParseConfig(args []string) (Config, error) {
	var config Config
	flags := flag.NewFlagSet("talon", flag.ContinueOnError)
	flags.StringVar(&config.Listen, "listen", "127.0.0.1:18760", "本机监听地址")
	flags.StringVar(&config.DataDir, "data-dir", "./data", "应用数据目录")
	if err := flags.Parse(args); err != nil {
		return Config{}, err
	}
	if flags.NArg() != 0 {
		return Config{}, fmt.Errorf("不支持位置参数 %q，请用 -help 查看选项", flags.Arg(0))
	}
	return config, config.validate()
}

func (config Config) validate() error {
	address, err := netip.ParseAddrPort(config.Listen)
	if err != nil || !address.Addr().IsLoopback() {
		return fmt.Errorf("监听地址 %q 必须为本机 IPv4 或 IPv6 回环地址，例如 127.0.0.1:18760", config.Listen)
	}
	if strings.TrimSpace(config.DataDir) == "" {
		return fmt.Errorf("数据目录不能为空，请用 -data-dir 指定可写目录")
	}
	return nil
}
