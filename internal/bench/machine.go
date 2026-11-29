package bench

import (
	"bufio"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// Machine describes the computer a benchmark ran on.
type Machine struct {
	CPU       string  `json:"cpu"`
	Cores     int     `json:"logical_cores"`
	RAMGB     float64 `json:"ram_gb"`
	OS        string  `json:"os"`
	GoVersion string  `json:"go_version"`
}

// DetectMachine fills Machine on a best-effort basis: /proc on Linux,
// PowerShell CIM queries on Windows, sysctl on macOS. Fields it cannot
// detect stay empty; cmd/bench lets the user override them with flags.
func DetectMachine() Machine {
	m := Machine{Cores: runtime.NumCPU(), OS: runtime.GOOS + "/" + runtime.GOARCH, GoVersion: runtime.Version()}
	switch runtime.GOOS {
	case "linux":
		m.CPU = procField("/proc/cpuinfo", "model name")
		if kb := procField("/proc/meminfo", "MemTotal"); kb != "" {
			if v, err := strconv.ParseFloat(strings.Fields(kb)[0], 64); err == nil {
				m.RAMGB = v / 1024 / 1024
			}
		}
	case "windows":
		m.CPU = run("powershell", "-NoProfile", "-Command", "(Get-CimInstance Win32_Processor | Select-Object -First 1).Name")
		if b := run("powershell", "-NoProfile", "-Command", "(Get-CimInstance Win32_ComputerSystem).TotalPhysicalMemory"); b != "" {
			if v, err := strconv.ParseFloat(b, 64); err == nil {
				m.RAMGB = v / (1 << 30)
			}
		}
	case "darwin":
		m.CPU = run("sysctl", "-n", "machdep.cpu.brand_string")
		if b := run("sysctl", "-n", "hw.memsize"); b != "" {
			if v, err := strconv.ParseFloat(b, 64); err == nil {
				m.RAMGB = v / (1 << 30)
			}
		}
	}
	m.RAMGB = float64(int(m.RAMGB*10+0.5)) / 10
	return m
}

func procField(path, key string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func run(name string, args ...string) string {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
