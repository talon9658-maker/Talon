package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"time"
)

func ProbeHealth(ctx context.Context, config Config) error {
	if err := config.validate(); err != nil {
		return err
	}
	address, _ := netip.ParseAddrPort(config.Listen)
	host := config.Listen
	if config.ContainerHost != "" {
		address = netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), address.Port())
		host = config.ContainerHost
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address.String()+"/api/v1/health", nil)
	if err != nil {
		return err
	}
	request.Host = host
	client := http.Client{
		Timeout:       3 * time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("健康探针返回 HTTP %d", response.StatusCode)
	}
	var payload struct {
		Ready bool `json:"ready"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<16)).Decode(&payload); err != nil {
		return err
	}
	if !payload.Ready {
		return errors.New("TALON 尚未就绪")
	}
	return nil
}
