//go:build windows

package apps

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Detect finds the programs of the series that are installed for this user
// (their installers write HKCU\Software\<name>) or running in this session,
// with their versions.
func Detect() []App {
	var found []App
	for _, name := range installedNames() {
		if exe := installedExe(name); exe != "" {
			found = append(found, App{Name: name, Exe: exe, Version: FileVersion(exe)})
		}
	}
	for _, exe := range runningExes() {
		name := strings.TrimSuffix(strings.ToLower(filepath.Base(exe)), ".exe")
		found = append(found, App{Name: name, Exe: exe, Version: FileVersion(exe), Running: true})
	}
	return Merge(found)
}

// installedNames lists the subkeys of HKCU\Software that are programs of the
// series.
func installedNames() []string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	var out []string
	for _, n := range names {
		if n = strings.ToLower(n); IsSeries(n) {
			out = append(out, n)
		}
	}
	return out
}

// installedExe finds the exe of an installed program: App Paths, or the
// install folder of the MSI.
func installedExe(name string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\App Paths\`+name+`.exe`, registry.QUERY_VALUE)
	if err == nil {
		path, _, err := k.GetStringValue("")
		k.Close()
		if err == nil && isFile(path) {
			return path
		}
	}
	path := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", name, name+".exe")
	if isFile(path) {
		return path
	}
	return ""
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// runningExes lists the paths of the running programs of the series in the
// session of the user.
func runningExes() []string {
	var out []string
	for _, p := range running() {
		if path := processPath(p.pid); path != "" {
			out = append(out, path)
		}
	}
	return out
}

// Processes lists the running copies of a program in the session of the user.
func Processes(name string) []uint32 {
	var out []uint32
	for _, p := range running() {
		if p.name == name {
			out = append(out, p.pid)
		}
	}
	return out
}

type process struct {
	name string // note4win
	pid  uint32
}

func running() []process {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var session uint32
	windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session)

	var out []process
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		exe := strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
		name, ok := strings.CutSuffix(exe, ".exe")
		if !ok || !IsSeries(name) || pe.ProcessID == windows.GetCurrentProcessId() {
			continue
		}
		var s uint32
		if windows.ProcessIdToSessionId(pe.ProcessID, &s) != nil || s != session {
			continue
		}
		out = append(out, process{name, pe.ProcessID})
	}
	return out
}

func processPath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// FileVersion reads the product version of an exe, such as "0.1.12".
func FileVersion(exe string) string {
	info, err := win.VersionLoad(exe)
	if err != nil {
		return ""
	}
	if v := strings.TrimSpace(info.ProductVersion); v != "" {
		return v
	}
	if info.Version == [4]uint16{} {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", info.Version[0], info.Version[1], info.Version[2])
}

// WindowsVersion describes the Windows of this computer, such as
// "Windows 11 24H2 (build 26100.2605), x64".
func WindowsVersion() string {
	major, _, build := windows.RtlGetNtVersionNumbers()
	build &= 0xffff
	name := fmt.Sprintf("Windows %d", major)
	if major == 10 && build >= 22000 {
		name = "Windows 11"
	}
	var display string
	var ubr uint64
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE); err == nil {
		display, _, _ = k.GetStringValue("DisplayVersion")
		ubr, _, _ = k.GetIntegerValue("UBR")
		k.Close()
	}
	s := name
	if display != "" {
		s += " " + display
	}
	if ubr > 0 {
		s += fmt.Sprintf(" (build %d.%d)", build, ubr)
	} else {
		s += fmt.Sprintf(" (build %d)", build)
	}
	return s + ", " + nativeArch()
}

func nativeArch() string {
	var process, native uint16
	if windows.IsWow64Process2(windows.CurrentProcess(), &process, &native) == nil {
		switch native {
		case 0xAA64: // IMAGE_FILE_MACHINE_ARM64
			return "ARM64"
		case 0x8664: // IMAGE_FILE_MACHINE_AMD64
			return "x64"
		case 0x014c: // IMAGE_FILE_MACHINE_I386
			return "x86"
		}
	}
	return "x64"
}
