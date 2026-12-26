package gamemode

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const wifiCmdTimeout = 5 * time.Second

func (dbusBackend) acquireWiFiPowerSave() (func(), error) {
	iwPath, err := findIWBinary()
	if err != nil {
		return nil, err
	}

	ifaces := activeWiFiInterfaces("/sys/class/net")
	if len(ifaces) == 0 {
		return nil, nil
	}

	var changed []string
	var lastErr error
	for _, iface := range ifaces {
		enabled, err := getWiFiPowerSave(iwPath, iface)
		if err != nil {
			lastErr = err
			continue
		}
		if !enabled {
			continue
		}
		if err := setWiFiPowerSave(iwPath, iface, false); err != nil {
			lastErr = err
			continue
		}
		changed = append(changed, iface)
	}

	if len(changed) == 0 {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, nil
	}

	return func() {
		for _, iface := range changed {
			if err := setWiFiPowerSave(iwPath, iface, true); err != nil {
				log.Printf("Warning: Gaming Mode: failed to restore Wi-Fi power save on %s: %v", iface, err)
			}
		}
	}, nil
}

func findIWBinary() (string, error) {
	if p, err := exec.LookPath("iw"); err == nil {
		return p, nil
	}
	for _, candidate := range []string{"/usr/sbin/iw", "/sbin/iw", "/usr/bin/iw"} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("iw command not found (install the 'iw' package)")
}

func activeWiFiInterfaces(sysNetDir string) []string {
	entries, err := os.ReadDir(sysNetDir)
	if err != nil {
		return nil
	}
	var ifaces []string
	for _, entry := range entries {
		name := entry.Name()
		if name == "" || name == "lo" {
			continue
		}
		wirelessDir := filepath.Join(sysNetDir, name, "wireless")
		if info, err := os.Stat(wirelessDir); err != nil || !info.IsDir() {
			continue
		}
		stateBytes, err := os.ReadFile(filepath.Join(sysNetDir, name, "operstate"))
		if err != nil || strings.TrimSpace(string(stateBytes)) != "up" {
			continue
		}
		ifaces = append(ifaces, name)
	}
	return ifaces
}

func getWiFiPowerSave(iwPath, iface string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), wifiCmdTimeout)
	defer cancel()

	out, err := exec.CommandContext(ctx, iwPath, "dev", iface, "get", "power_save").CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("iw get power_save (%s): %w (%s)", iface, err, strings.TrimSpace(string(out)))
	}
	return parseWiFiPowerSaveEnabled(string(out)), nil
}

func parseWiFiPowerSaveEnabled(output string) bool {
	lower := strings.ToLower(strings.TrimSpace(output))
	return strings.Contains(lower, "power save: on")
}

func setWiFiPowerSave(iwPath, iface string, enable bool) error {
	mode := "off"
	if enable {
		mode = "on"
	}

	ctx, cancel := context.WithTimeout(context.Background(), wifiCmdTimeout)
	defer cancel()

	if out, err := exec.CommandContext(ctx, iwPath, "dev", iface, "set", "power_save", mode).CombinedOutput(); err == nil {
		return nil
	} else if sudoPath, lookErr := exec.LookPath("sudo"); lookErr == nil {
		ctxSudo, cancelSudo := context.WithTimeout(context.Background(), wifiCmdTimeout)
		defer cancelSudo()
		if sudoOut, sudoErr := exec.CommandContext(ctxSudo, sudoPath, "-n", iwPath, "dev", iface, "set", "power_save", mode).CombinedOutput(); sudoErr == nil {
			return nil
		} else {
			return fmt.Errorf("iw set power_save %s on %s requires CAP_NET_ADMIN or NOPASSWD sudoers rule (direct: %s; sudo -n: %s)",
				mode, iface, strings.TrimSpace(string(out)), strings.TrimSpace(string(sudoOut)))
		}
	} else {
		return fmt.Errorf("iw set power_save %s on %s failed: %w (%s)", mode, iface, err, strings.TrimSpace(string(out)))
	}
}
