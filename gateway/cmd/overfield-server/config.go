package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
)

type serverConfig struct {
	SessionLimit  int `json:"session_limit,omitempty"`
	ResumeSeconds int `json:"resume_seconds,omitempty"`

	Listen       string            `json:"listen"`
	CheckListen  string            `json:"check_listen"`
	Accounts     string            `json:"accounts"`
	PackDir      string            `json:"pack_dir"`
	PackChannels map[string]string `json:"pack_channels,omitempty"`
	TLSCert      string            `json:"tls_cert"`
	TLSKey       string            `json:"tls_key"`
	Lolo         *loloConfig       `json:"lolo"`
}

type loloConfig struct {
	Executable       string `json:"executable"`
	WorkingDirectory string `json:"working_directory"`

	probeAddress      string
	advertisedAddress string
	dispatchAddress   string
	entranceMode      string
}

func readConfig(name string) (serverConfig, error) {
	var cfg serverConfig
	data, err := os.ReadFile(name)
	if err != nil {
		return cfg, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("server configuration: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return cfg, errors.New("server configuration must contain one JSON object")
	}

	dir, err := filepath.Abs(filepath.Dir(name))
	if err != nil {
		return cfg, err
	}
	resolvePath := func(path string) string {
		if path == "" || filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(dir, path)
	}
	cfg.Accounts = resolvePath(cfg.Accounts)
	cfg.PackDir = resolvePath(cfg.PackDir)
	for channel, path := range cfg.PackChannels {
		cfg.PackChannels[channel] = resolvePath(path)
	}
	cfg.TLSCert = resolvePath(cfg.TLSCert)
	cfg.TLSKey = resolvePath(cfg.TLSKey)
	if cfg.Lolo != nil {
		cfg.Lolo.Executable = resolvePath(cfg.Lolo.Executable)
		cfg.Lolo.WorkingDirectory = resolvePath(cfg.Lolo.WorkingDirectory)
	}
	return cfg, cfg.validate()
}

func listenHost(addr string) (netip.Addr, string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return netip.Addr{}, "", errors.New("expected a numeric IP address and port")
	}
	ip, err := netip.ParseAddr(host)
	num, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || ip.Zone() != "" || strconv.FormatUint(num, 10) != port {
		return netip.Addr{}, "", errors.New("expected a numeric IP address and port")
	}
	return ip, port, nil
}

func (cfg *serverConfig) validate() error {
	if cfg.SessionLimit < 0 || cfg.SessionLimit > 256 || cfg.ResumeSeconds < 0 || cfg.ResumeSeconds > 240 {
		return errors.New("session_limit must be 0..256 and resume_seconds 0..240")
	}
	publicIP, _, err := listenHost(cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	checkIP, checkPort, err := listenHost(cfg.CheckListen)
	if err != nil || !checkIP.IsLoopback() {
		return errors.New("check_listen must be an explicit loopback address and port")
	}
	if cfg.Accounts == "" || cfg.PackDir == "" {
		return errors.New("accounts and pack_dir are required")
	}
	if len(cfg.PackChannels) > 16 {
		return errors.New("at most 16 resource channels may be configured")
	}
	for channel, path := range cfg.PackChannels {
		if !channelName.MatchString(channel) || channel == "." || channel == ".." || path == "" {
			return errors.New("invalid resource channel or directory")
		}
	}
	if (cfg.TLSCert == "") != (cfg.TLSKey == "") {
		return errors.New("tls_cert and tls_key must be configured together")
	}
	if !publicIP.IsLoopback() && (cfg.TLSCert == "" || cfg.Lolo == nil) {
		return errors.New("a non-loopback listener requires TLS and a configured Lolo server")
	}
	if cfg.Lolo == nil {
		return nil
	}
	if checkPort == "0" {
		return errors.New("Lolo requires a fixed check_listen port")
	}
	return cfg.Lolo.validate("http://" + cfg.CheckListen + "/check-sdk-token")
}

func (cfg *loloConfig) validate(checkURL string) error {
	if cfg.Executable == "" || cfg.WorkingDirectory == "" {
		return errors.New("lolo.executable and lolo.working_directory are required")
	}
	bin, err := os.Stat(cfg.Executable)
	if err != nil {
		return fmt.Errorf("Lolo executable: %w", err)
	}
	if !bin.Mode().IsRegular() {
		return errors.New("Lolo executable must be a regular file")
	}
	data, err := os.ReadFile(filepath.Join(cfg.WorkingDirectory, "config.json"))
	if err != nil {
		return fmt.Errorf("Lolo configuration: %w", err)
	}
	var config struct {
		Gateway struct {
			Enabled   bool   `json:"CheckToken"`
			CheckURL  string `json:"CheckUrl"`
			OuterAddr string
			OuterIP   string `json:"OuterIp"`
			OuterPort int
		} `json:"GateWay"`
		HTTP struct {
			InnerIP   string `json:"InnerIp"`
			InnerPort string
		} `json:"HttpNet"`
		Game struct {
			EntranceMode   string `json:"EntranceMode"`
			AllAccountOpen *bool  `json:"AllAccountOpen"`
		} `json:"Game"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return fmt.Errorf("Lolo configuration: %w", err)
	}
	cfg.entranceMode = config.Game.EntranceMode
	if cfg.entranceMode == "" {
		cfg.entranceMode = "full" // Legacy native configurations predate this policy.
	}
	if cfg.entranceMode != "original" && cfg.entranceMode != "full" {
		return errors.New("game entrance mode must be original or full")
	}
	if config.Game.AllAccountOpen == nil || *config.Game.AllAccountOpen {
		cfg.entranceMode = "full"
	}
	gateway := config.Gateway
	if !gateway.Enabled || gateway.CheckURL != checkURL {
		return fmt.Errorf("Lolo GateWay must enable CheckToken and set CheckUrl to %s", checkURL)
	}
	ip, port, err := listenHost(gateway.OuterAddr)
	if err != nil || port == "0" {
		return errors.New("Lolo GateWay.OuterAddr must specify a numeric IP address and a fixed port")
	}
	if ip.IsUnspecified() {
		if ip.Is4() {
			ip = netip.MustParseAddr("127.0.0.1")
		} else {
			ip = netip.IPv6Loopback()
		}
	}
	cfg.probeAddress = net.JoinHostPort(ip.String(), port)
	if gateway.OuterIP != "" && gateway.OuterPort > 0 && gateway.OuterPort <= 65535 {
		cfg.advertisedAddress = net.JoinHostPort(gateway.OuterIP, strconv.Itoa(gateway.OuterPort))
	}
	if config.HTTP.InnerIP != "" && config.HTTP.InnerPort != "" {
		cfg.dispatchAddress = net.JoinHostPort(config.HTTP.InnerIP, config.HTTP.InnerPort)
	}
	return nil
}
