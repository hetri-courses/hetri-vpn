package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
	"golang.zx2c4.com/wireguard/windows/driver"
)

const (
	usTunnel  = "paw-us"
	amsTunnel = "paw-ams"
	fullCIDR  = "0.0.0.0/0"
	splitCIDR = "10.100.0.0/24"
	pipeName  = `\\.\pipe\HetriVPN`
	svcName   = "HetriVPNManager"
	// Our own service name. The embedded engine passes its internal
	// "WireGuardTunnel$..." name to the SCM dispatcher, but Windows ignores
	// that string for own-process services, so the registered name is ours.
	tunnelPrefix = "HetriVPNTunnel$"
	// Name used by older installs and the official client; cleaned up on connect.
	legacyPrefix = "WireGuardTunnel$"
	// Windows FILETIME epoch (1601) to Unix epoch offset, in 100ns units.
	filetimeToUnix = 116444736000000000
)

func machineConfDir() string {
	pd := os.Getenv("ProgramData")
	if pd == "" {
		pd = `C:\ProgramData`
	}
	return filepath.Join(pd, "HetriVPN")
}

func machineConfPath(tunnelName string) string {
	return filepath.Join(machineConfDir(), tunnelName+".conf")
}

// TunnelStatus is shared between the service (producer) and UI (consumer).
type TunnelStatus struct {
	Connected        bool   `json:"connected"`
	Tunnel           string `json:"tunnel"`
	Endpoint         string `json:"endpoint"`
	HandshakeAge     int64  `json:"handshakeAge"`
	RxBytes          int64  `json:"rxBytes"`
	TxBytes          int64  `json:"txBytes"`
	PublicIP         string `json:"publicIP"`
	Mode             string `json:"mode"`
	HasConfig        bool   `json:"hasConfig"`
	ServiceInstalled bool   `json:"serviceInstalled"`
	Error            string `json:"error,omitempty"`
}

func tunnelIsUp(tunnelName string) bool {
	m, err := mgr.Connect()
	if err != nil {
		return false
	}
	defer m.Disconnect()
	s, err := m.OpenService(tunnelPrefix + tunnelName)
	if err != nil {
		return false
	}
	defer s.Close()
	st, err := s.Query()
	return err == nil && st.State != svc.Stopped
}

// tunnelConnect registers (if needed) and starts the tunnel service, which
// is this same binary running the embedded engine via /tunnelservice.
func tunnelConnect(tunnelName string) string {
	if _, err := os.Stat(machineConfPath(tunnelName)); err != nil {
		return "No tunnel config at " + machineConfPath(tunnelName)
	}
	other := usTunnel
	if tunnelName == usTunnel {
		other = amsTunnel
	}
	if tunnelIsUp(other) || tunnelStatus(other).Connected {
		return "Disconnect the other server before connecting."
	}
	// A failed startup or an upgrade can leave a stopped automatic service.
	// Remove it so only the selected tunnel can start at the next boot.
	if msg := tunnelDisconnect(other); msg != "" {
		return msg
	}
	m, err := mgr.Connect()
	if err != nil {
		return err.Error()
	}
	defer m.Disconnect()

	// Remove a legacy-named tunnel service left by older installs so two
	// services never fight over the same adapter.
	if legacy, err := m.OpenService(legacyPrefix + tunnelName); err == nil {
		_, _ = legacy.Control(svc.Stop)
		for i := 0; i < 40; i++ {
			st, err := legacy.Query()
			if err != nil || st.State == svc.Stopped {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		_ = legacy.Delete()
		legacy.Close()
	}

	if s, err := m.OpenService(tunnelPrefix + tunnelName); err == nil {
		defer s.Close()
		if st, err := s.Query(); err == nil && st.State == svc.Running {
			return ""
		}
		// Heal services registered by older builds without the unrestricted
		// service SID (see comment on CreateService below); without it the
		// engine exits with ERROR_NO_SUCH_GROUP before the tunnel comes up.
		if cfg, err := s.Config(); err == nil && cfg.SidType != windows.SERVICE_SID_TYPE_UNRESTRICTED {
			cfg.SidType = windows.SERVICE_SID_TYPE_UNRESTRICTED
			if err := s.UpdateConfig(cfg); err != nil {
				return err.Error()
			}
		}
		if err := s.Start(); err != nil {
			return err.Error()
		}
		return ""
	}

	exe, err := os.Executable()
	if err != nil {
		return err.Error()
	}
	// SERVICE_SID_TYPE_UNRESTRICTED is required: the engine's firewall setup
	// (tunnel/firewall/helpers.go getCurrentProcessSecurityDescriptor) scans the
	// process token for the per-service NT SERVICE SID and exits with
	// ERROR_NO_SUCH_GROUP (1319, "The specified group does not exist") when the
	// SCM didn't add one. Mirrors upstream manager/install.go InstallTunnel.
	s, err := m.CreateService(tunnelPrefix+tunnelName, exe, mgr.Config{
		ServiceType:  windows.SERVICE_WIN32_OWN_PROCESS,
		StartType:    mgr.StartAutomatic,
		ErrorControl: mgr.ErrorNormal,
		DisplayName:  "Hetri VPN Tunnel: " + tunnelName,
		Dependencies: []string{"Nsi", "TcpIp"},
		SidType:      windows.SERVICE_SID_TYPE_UNRESTRICTED,
	}, "/tunnelservice", machineConfPath(tunnelName))
	if err != nil {
		return err.Error()
	}
	defer s.Close()
	if err := s.Start(); err != nil {
		return err.Error()
	}
	return ""
}

func tunnelDisconnect(tunnelName string) string {
	m, err := mgr.Connect()
	if err != nil {
		return err.Error()
	}
	defer m.Disconnect()
	s, err := m.OpenService(tunnelPrefix + tunnelName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return ""
	}
	if err != nil {
		return err.Error()
	}
	defer s.Close()
	_, _ = s.Control(svc.Stop)
	for i := 0; i < 40; i++ {
		st, err := s.Query()
		if err != nil || st.State == svc.Stopped {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err := s.Delete(); err != nil && !strings.Contains(err.Error(), "marked for deletion") {
		return err.Error()
	}
	return ""
}

func tunnelSetMode(tunnelName, mode string) string {
	if tunnelName == amsTunnel {
		return "Amsterdam uses the provisioned full-tunnel profile."
	}
	if mode != "full" && mode != "split" {
		return "Unknown routing mode"
	}
	target := fullCIDR
	if mode == "split" {
		target = splitCIDR
	}
	data, err := os.ReadFile(machineConfPath(tunnelName))
	if err != nil {
		return "Config not found"
	}
	re := regexp.MustCompile(`(?m)^AllowedIPs\s*=.*$`)
	updated := re.ReplaceAllString(string(data), "AllowedIPs = "+target)
	if err := os.WriteFile(machineConfPath(tunnelName), []byte(updated), 0o600); err != nil {
		return "Could not write config: " + err.Error()
	}
	if tunnelIsUp(tunnelName) {
		if msg := tunnelDisconnect(tunnelName); msg != "" {
			return msg
		}
		if msg := tunnelConnect(tunnelName); msg != "" {
			return msg
		}
	}
	return ""
}

func tunnelStatus(tunnelName string) TunnelStatus {
	s := TunnelStatus{Tunnel: tunnelName, HandshakeAge: -1, Mode: "full"}

	if data, err := os.ReadFile(machineConfPath(tunnelName)); err == nil {
		s.HasConfig = true
		conf := string(data)
		if strings.Contains(conf, "AllowedIPs = "+splitCIDR) {
			s.Mode = "split"
		}
		if m := regexp.MustCompile(`(?m)^Endpoint\s*=\s*(.+)$`).FindStringSubmatch(conf); m != nil {
			s.Endpoint = strings.TrimSpace(m[1])
		}
	}

	adapter, err := driver.OpenAdapter(tunnelName)
	if err != nil {
		return s
	}
	defer adapter.Close()
	cfg, err := adapter.Configuration()
	if err != nil {
		return s
	}
	s.Connected = true
	if peer := cfg.FirstPeer(); peer != nil {
		if peer.LastHandshake > 0 {
			unix := (int64(peer.LastHandshake) - filetimeToUnix) / 10_000_000
			s.HandshakeAge = time.Now().Unix() - unix
		}
		s.RxBytes = int64(peer.RxBytes)
		s.TxBytes = int64(peer.TxBytes)
	}
	return s
}

// errText kept for pipe/client call sites.
func errText(out string, err error) string {
	if out != "" {
		return out
	}
	return err.Error()
}

var _ = strconv.Itoa // retained import guard during refactors
