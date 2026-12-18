package app

import (
	"flag"
	"fmt"
	"net/netip"
	"strings"
)

type Config struct {
	Listen        string
	ContainerHost string
	DataDir       string
	MarketEnabled bool
	RestoreFrom   string
	UpgradeFrom   string
	CheckUpgrade  bool
	HealthProbe   bool
	DevWeb        bool
}

func ParseConfig(args []string) (Config, error) {
	var config Config
	flags := flag.NewFlagSet("talon", flag.ContinueOnError)
	flags.BoolVar(&config.DevWeb, "dev-web", false, "从本机 Next 开发服务 3000 端口加载工作台")
	flags.StringVar(&config.Listen, "listen", "127.0.0.1:18760", "本机监听地址")
	flags.StringVar(&config.ContainerHost, "container-host", "", "Compose 显式桥接模式，填写 Windows 端回环地址，例如 127.0.0.1:18760")
	flags.StringVar(&config.DataDir, "data-dir", "./data", "应用数据目录")
	flags.StringVar(&config.RestoreFrom, "restore-from", "", "从备份恢复至新数据目录并退出")
	flags.StringVar(&config.UpgradeFrom, "upgrade-from", "", "创建旧版恢复点并升级到全新数据目录，完成后退出")
	flags.BoolVar(&config.CheckUpgrade, "check-upgrade", false, "只读检查数据目录的迁移状态，完成后退出")
	flags.BoolVar(&config.HealthProbe, "health-probe", false, "检查本地 TALON 就绪状态并退出")
	var offline bool
	flags.BoolVar(&offline, "offline", false, "使用本地目录，暂停外部采集")
	if err := flags.Parse(args); err != nil {
		return Config{}, err
	}
	if flags.NArg() != 0 {
		return Config{}, fmt.Errorf("不支持位置参数 %q，请用 -help 查看选项", flags.Arg(0))
	}
	config.MarketEnabled = !offline
	return config, config.validate()
}

func (config Config) validate() error {
	address, err := netip.ParseAddrPort(config.Listen)
	if config.DevWeb && (config.ContainerHost != "" || address.Port() == 3000) {
		return fmt.Errorf("开发代理需要独立的本机回环端口")
	}
	if err != nil || config.ContainerHost == "" && !address.Addr().IsLoopback() {
		return fmt.Errorf("监听地址 %q 必须为本机 IPv4 或 IPv6 回环地址，例如 127.0.0.1:18760", config.Listen)
	}
	if config.ContainerHost != "" {
		host, hostErr := netip.ParseAddrPort(config.ContainerHost)
		if hostErr != nil || host.Addr() != netip.AddrFrom4([4]byte{127, 0, 0, 1}) || host.Port() == 0 || config.ContainerHost != host.String() ||
			address.Addr() != netip.IPv4Unspecified() || address.Port() == 0 {
			return fmt.Errorf("容器桥接模式需要 -listen 0.0.0.0:<容器端口> 和 -container-host 127.0.0.1:<宿主端口>")
		}
	}
	if strings.TrimSpace(config.DataDir) == "" {
		return fmt.Errorf("数据目录不能为空，请用 -data-dir 指定可写目录")
	}
	if config.CheckUpgrade && (config.RestoreFrom != "" || config.UpgradeFrom != "" || config.HealthProbe) {
		return fmt.Errorf("迁移检查不能与恢复、升级或健康探针同时使用")
	}
	if config.RestoreFrom != "" && config.UpgradeFrom != "" {
		return fmt.Errorf("-restore-from 与 -upgrade-from 不能同时使用")
	}
	if config.HealthProbe && (config.RestoreFrom != "" || config.UpgradeFrom != "" || address.Port() == 0) {
		return fmt.Errorf("健康探针需要固定监听端口，且不能与升级或恢复同时使用")
	}
	return nil
}
