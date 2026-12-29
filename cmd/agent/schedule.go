package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"text/template"
)

// label names the launchd job.
const label = "com.afterdose.agent"

// job runs the agent every four hours and at login, because CareLink keeps
// notes for about a day. launchd runs a missed turn when the Mac wakes.
var job = template.Must(template.New("job").Funcs(template.FuncMap{"xml": escape}).Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>{{xml .Label}}</string>
	<key>ProgramArguments</key>
	<array>
		<string>{{xml .Program}}</string>
		<string>run</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>AGENT_DIR</key>
		<string>{{xml .Dir}}</string>
	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>StartInterval</key>
	<integer>14400</integer>
	<key>StandardOutPath</key>
	<string>{{xml .Log}}</string>
	<key>StandardErrorPath</key>
	<string>{{xml .Log}}</string>
</dict>
</plist>
`))

func escape(s string) (string, error) {
	var b strings.Builder
	err := xml.EscapeText(&b, []byte(s))
	return b.String(), err
}

// schedule installs the job and starts it once.
func schedule(cfg settings, _ []string) error {
	path, err := jobPath()
	if err != nil {
		return err
	}
	program, err := os.Executable()
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(cfg.Dir)
	if err != nil {
		return err
	}
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.MkdirAll(filepath.Dir(path), 0o755)); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	logPath := filepath.Join(dir, "agent.log")
	err = job.Execute(file, map[string]string{"Label": label, "Program": program, "Dir": dir, "Log": logPath})
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}

	// launchd refuses to load a job twice, so an earlier one goes first. None may be loaded.

	_ = exec.Command("launchctl", "bootout", domain()+"/"+label).Run()
	if out, err := exec.Command("launchctl", "bootstrap", domain(), path).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl: %w: %s", err, out)
	}
	log.Printf("scheduled every four hours. The log is %s", logPath)
	return nil
}

// unschedule stops the job and removes it.
func unschedule(settings, []string) error {
	path, err := jobPath()
	if err != nil {
		return err
	}
	_ = exec.Command("launchctl", "bootout", domain()+"/"+label).Run()
	if err := os.Remove(path); err != nil {
		return err
	}
	log.Print("the scheduled run is off")
	return nil
}

// domain is the launchd domain of the signed-in user.
func domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

func jobPath() (string, error) {
	if runtime.GOOS != "darwin" {
		return "", errors.New("schedule works on macOS only. Elsewhere, run glucose-agent run from cron")
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", label+".plist"), err
}
