package worker

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/harness"
)

// RenderLaunchdPlist generates a persistent macOS LaunchAgent plist for a dedicated 24/7 Mac Worker node
// that pulls ai-ready jobs from the Central GCP Hub over Tailscale using native macOS Claude/AGY keychains.
func RenderLaunchdPlist(dfBinary, hubURL, workerID string, maxSlots int, logDir string) string {
	if maxSlots <= 0 {
		maxSlots = 3
	}
	if logDir == "" {
		home, _ := os.UserHomeDir()
		logDir = filepath.Join(home, "Library", "Logs")
	}
	extPath := harness.ExtendedPATH()
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.exothermlabs.darkfactory-worker</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>worker</string>
    <string>--hub</string>
    <string>%s</string>
    <string>--id</string>
    <string>%s</string>
    <string>--max-slots</string>
    <string>%d</string>
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key>
    <string>%s</string>
  </dict>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>ThrottleInterval</key>
  <integer>15</integer>
  <key>StandardOutPath</key>
  <string>%s</string>
  <key>StandardErrorPath</key>
  <string>%s</string>
</dict>
</plist>
`, xmlEscape(dfBinary), xmlEscape(hubURL), xmlEscape(workerID), maxSlots, xmlEscape(extPath),
		xmlEscape(filepath.Join(logDir, "darkfactory-worker.out.log")),
		xmlEscape(filepath.Join(logDir, "darkfactory-worker.err.log")))
}

// InstallLaunchdPlist writes ~/Library/LaunchAgents/com.exothermlabs.darkfactory-worker.plist cleanly.
func InstallLaunchdPlist(dfBinary, hubURL, workerID string, maxSlots int) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	agentsDir := filepath.Join(home, "Library", "LaunchAgents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		return "", err
	}
	logDir := filepath.Join(home, "Library", "Logs")
	_ = os.MkdirAll(logDir, 0o755)
	plistPath := filepath.Join(agentsDir, "com.exothermlabs.darkfactory-worker.plist")
	content := RenderLaunchdPlist(dfBinary, hubURL, workerID, maxSlots, logDir)
	if err := os.WriteFile(plistPath, []byte(content), 0o644); err != nil {
		return "", err
	}
	return plistPath, nil
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return r.Replace(s)
}
