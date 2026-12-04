package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"time"

	"overfield-launchers/internal/auth"
	"overfield-launchers/internal/packs"
)

type deploymentReport struct {
	Release            packs.Release            `json:"release"`
	Listen             string                   `json:"listen"`
	CheckListen        string                   `json:"check_listen"`
	LoloConfigured     bool                     `json:"lolo_configured"`
	TLSExpires         string                   `json:"tls_expires,omitempty"`
	GameListen         string                   `json:"game_listen,omitempty"`
	GameAdvertised     string                   `json:"game_advertised,omitempty"`
	DispatchListen     string                   `json:"dispatch_listen,omitempty"`
	AdditionalReleases map[string]packs.Release `json:"additional_releases,omitempty"`
}

func checkDeployment(cfg serverConfig, publicKey, hostname string, now time.Time) (deploymentReport, error) {
	var report deploymentReport
	if _, err := auth.New(cfg.Accounts); err != nil {
		return report, fmt.Errorf("accounts: %w", err)
	}
	release, err := packs.VerifyPublished(cfg.PackDir, publicKey)
	if err != nil {
		return report, fmt.Errorf("resource release: %w", err)
	}
	report = deploymentReport{
		Release: release, Listen: cfg.Listen, CheckListen: cfg.CheckListen, LoloConfigured: cfg.Lolo != nil,
	}
	if len(cfg.PackChannels) > 0 {
		report.AdditionalReleases = map[string]packs.Release{}
		for channel, directory := range cfg.PackChannels {
			release, err := packs.VerifyPublished(directory, publicKey)
			if err != nil {
				return report, fmt.Errorf("resource channel %s: %w", channel, err)
			}
			if release.Channel != channel {
				return report, fmt.Errorf("resource channel %s does not match signed manifest", channel)
			}
			report.AdditionalReleases[channel] = release
		}
	}
	if cfg.Lolo != nil {
		report.GameListen = cfg.Lolo.probeAddress
		report.GameAdvertised = cfg.Lolo.advertisedAddress
		report.DispatchListen = cfg.Lolo.dispatchAddress
	}
	if cfg.TLSCert == "" {
		if hostname != "" {
			return report, errors.New("tls-hostname requires a configured HTTPS certificate")
		}
		return report, nil
	}
	pair, err := tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey)
	if err != nil {
		return report, fmt.Errorf("HTTPS certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return report, fmt.Errorf("HTTPS certificate: %w", err)
	}
	if now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return report, errors.New("HTTPS certificate is outside its validity dates")
	}
	if hostname != "" {
		if err := cert.VerifyHostname(hostname); err != nil {
			return report, fmt.Errorf("HTTPS hostname: %w", err)
		}
	}
	report.TLSExpires = cert.NotAfter.UTC().Format(time.RFC3339)
	return report, nil
}
