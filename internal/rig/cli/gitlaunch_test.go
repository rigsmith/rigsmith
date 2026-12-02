package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// On Windows, PATH reaches Git for Windows through <prefix>\cmd\git.exe (or
// bin\git.exe), which is not git but a launcher: it sets a few variables,
// extends PATH and starts <prefix>\mingw64\bin\git.exe as a child. Every git
// call these tests make, and every one the rig code under test makes, then
// costs two process creations, and process creation is what Windows is slow
// at. skipGitLauncher puts the real git first on PATH for the whole package
// run, with what the launcher would set (git-wrapper.c's setup_environment):
// MSYSTEM and PLINK_PROTOCOL when unset, and PATH led by the MSYSTEM bin,
// usr\bin (the sh that runs hooks) and %HOME%\bin.
//
// rig's own git calls already skip the launcher through core/gitexec; this
// step is kept for the git the tests' helpers start with exec.Command, which
// is most of what they start.

// gitMsystemFolders are Git for Windows' MSYSTEM folders, the one its launcher
// starts git.exe from.
var gitMsystemFolders = []string{"mingw64", "clangarm64", "ucrt64", "clang64", "mingw32"}

// gitLauncherEnv returns the variables to set so `git` on PATH is the real
// git.exe behind the launcher at gitPath, or nil when gitPath is not one.
func gitLauncherEnv(gitPath string, getenv func(string) string, fileExists, dirExists func(string) bool) map[string]string {
	launcherDir := filepath.Dir(gitPath)
	if base := strings.ToLower(filepath.Base(launcherDir)); base != "cmd" && base != "bin" {
		return nil
	}
	prefix := filepath.Dir(launcherDir)
	usrBin := filepath.Join(prefix, "usr", "bin")
	if !dirExists(usrBin) {
		return nil
	}
	folder := ""
	msystem := getenv("MSYSTEM")
	for _, f := range gitMsystemFolders {
		if strings.EqualFold(f, msystem) && fileExists(filepath.Join(prefix, f, "bin", "git.exe")) {
			folder = f
			break
		}
	}
	if folder == "" {
		for _, f := range gitMsystemFolders {
			if fileExists(filepath.Join(prefix, f, "bin", "git.exe")) {
				folder = f
				break
			}
		}
	}
	if folder == "" {
		return nil
	}

	env := map[string]string{}
	if msystem == "" {
		env["MSYSTEM"] = strings.ToUpper(folder)
	}
	if getenv("PLINK_PROTOCOL") == "" {
		env["PLINK_PROTOCOL"] = "ssh"
	}
	home := getenv("HOME")
	if home == "" && getenv("HOMEDRIVE") != "" && getenv("HOMEPATH") != "" {
		home = getenv("HOMEDRIVE") + getenv("HOMEPATH")
	}
	if home == "" {
		home = getenv("USERPROFILE")
	}
	lead := []string{filepath.Join(prefix, folder, "bin"), usrBin}
	if home != "" {
		lead = append(lead, filepath.Join(home, "bin"))
	}
	env["PATH"] = strings.Join(append(lead, getenv("PATH")), string(os.PathListSeparator))
	return env
}

// skipGitLauncher applies gitLauncherEnv to this process, on Windows only.
func skipGitLauncher() {
	if runtime.GOOS != "windows" {
		return
	}
	gitPath, err := exec.LookPath("git")
	if err != nil {
		return
	}
	isFile := func(p string) bool { info, err := os.Stat(p); return err == nil && !info.IsDir() }
	isDir := func(p string) bool { info, err := os.Stat(p); return err == nil && info.IsDir() }
	for k, v := range gitLauncherEnv(gitPath, os.Getenv, isFile, isDir) {
		os.Setenv(k, v)
	}
}

// TestGitLauncherSkipped checks, on Windows, that TestMain left `git` on PATH
// pointing at the real git.exe rather than Git for Windows' launcher.
func TestGitLauncherSkipped(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Git for Windows' launcher exists only on Windows")
	}
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not on PATH")
	}
	isFile := func(p string) bool { info, err := os.Stat(p); return err == nil && !info.IsDir() }
	isDir := func(p string) bool { info, err := os.Stat(p); return err == nil && info.IsDir() }
	if env := gitLauncherEnv(gitPath, os.Getenv, isFile, isDir); env != nil {
		t.Fatalf("git on PATH is still the launcher %s", gitPath)
	}
	t.Logf("git on PATH: %s, MSYSTEM=%s", gitPath, os.Getenv("MSYSTEM"))
}

func TestGitLauncherEnv(t *testing.T) {
	prefix := filepath.Join("C:", "Program Files", "Git")
	files := map[string]bool{
		filepath.Join(prefix, "cmd", "git.exe"):            true,
		filepath.Join(prefix, "bin", "git.exe"):            true,
		filepath.Join(prefix, "mingw64", "bin", "git.exe"): true,
	}
	dirs := map[string]bool{filepath.Join(prefix, "usr", "bin"): true}
	resolve := func(gitPath string, env map[string]string) map[string]string {
		return gitLauncherEnv(gitPath, func(k string) string { return env[k] },
			func(p string) bool { return files[p] }, func(p string) bool { return dirs[p] })
	}
	sep := string(os.PathListSeparator)

	t.Run("the cmd launcher is skipped for the real git with the launcher's environment", func(t *testing.T) {
		env := map[string]string{"PATH": "sys" + sep + filepath.Join(prefix, "cmd"), "USERPROFILE": "me"}
		got := resolve(filepath.Join(prefix, "cmd", "git.exe"), env)
		want := strings.Join([]string{filepath.Join(prefix, "mingw64", "bin"), filepath.Join(prefix, "usr", "bin"), filepath.Join("me", "bin"), env["PATH"]}, sep)
		if got["PATH"] != want || got["MSYSTEM"] != "MINGW64" || got["PLINK_PROTOCOL"] != "ssh" {
			t.Fatalf("got %v, want PATH %q, MSYSTEM MINGW64, PLINK_PROTOCOL ssh", got, want)
		}
	})
	t.Run("the bin launcher is skipped too and variables already set are left alone", func(t *testing.T) {
		env := map[string]string{"PATH": "p", "MSYSTEM": "MINGW64", "PLINK_PROTOCOL": "plink", "HOME": "h"}
		got := resolve(filepath.Join(prefix, "bin", "git.exe"), env)
		if _, ok := got["MSYSTEM"]; ok {
			t.Fatalf("MSYSTEM overridden: %v", got)
		}
		if _, ok := got["PLINK_PROTOCOL"]; ok {
			t.Fatalf("PLINK_PROTOCOL overridden: %v", got)
		}
		if !strings.HasPrefix(got["PATH"], filepath.Join(prefix, "mingw64", "bin")+sep) || !strings.HasSuffix(got["PATH"], sep+filepath.Join("h", "bin")+sep+"p") {
			t.Fatalf("PATH = %q", got["PATH"])
		}
	})
	t.Run("a git.exe that is not a launcher is left as it is", func(t *testing.T) {
		if got := resolve(filepath.Join(prefix, "mingw64", "bin", "git.exe"), map[string]string{}); got != nil {
			t.Fatalf("mingw64\\bin has no usr\\bin beside it, got %v", got)
		}
		if got := resolve(filepath.Join("C:", "tools", "cmd", "git.exe"), map[string]string{}); got != nil {
			t.Fatalf("no real git beside it, got %v", got)
		}
		if got := resolve(filepath.Join(prefix, "libexec", "git.exe"), map[string]string{}); got != nil {
			t.Fatalf("not in cmd or bin, got %v", got)
		}
		other := filepath.Join("D:", "Other")
		files[filepath.Join(other, "cmd", "git.exe")] = true
		files[filepath.Join(other, "mingw64", "bin", "git.exe")] = true
		if got := resolve(filepath.Join(other, "cmd", "git.exe"), map[string]string{}); got != nil {
			t.Fatalf("no usr\\bin beside it, got %v", got)
		}
	})
}
