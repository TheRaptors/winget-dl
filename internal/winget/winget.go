// Package winget 封装 winget show / winget download 的调用与输出解析。
package winget

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strings"
)

type Info struct {
	LatestVersion string
	Shas          []string
}

type CmdError struct {
	Msg    string
	Output string
}

func (e *CmdError) Error() string { return e.Msg }

var (
	versionRe    = regexp.MustCompile(`(?m)^Version:\s*(\S+)\s*$`)
	shaRe        = regexp.MustCompile(`(?m)^\s*Installer SHA256:\s*([0-9a-fA-F]{64})\s*$`)
	downloadedRe = regexp.MustCompile(`(?mi)^\s*Installer downloaded:\s*(.+?)\s*$`)
)

func Find() (string, error) {
	path, err := exec.LookPath("winget")
	if err != nil {
		return "", errors.New("未找到 winget，请确认已安装 Windows 包管理器 (App Installer)")
	}
	return path, nil
}

func baseArgs(args ...string) []string {
	return append(args, "--disable-interactivity", "--accept-source-agreements", "--output-locale", "en-US")
}

// Show 查询包的最新版本与安装器 SHA256。
func Show(exe, id string) (*Info, error) {
	out, err := run(exe, baseArgs("show", "--id", id, "--exact")...)
	if err != nil {
		return nil, err
	}
	info := ParseShow(out)
	if info.LatestVersion == "" {
		if vout, verr := run(exe, baseArgs("show", "--id", id, "--exact", "--versions")...); verr == nil {
			info.LatestVersion = ParseLatestVersion(vout)
		}
	}
	if info.LatestVersion == "" {
		return nil, &CmdError{Msg: "无法解析 winget show 输出", Output: out}
	}
	return info, nil
}

// Download 在 dir 目录内执行 `winget download --download-directory . --id <id>`。
// terminal 为 true 时，winget 直接继承当前控制台输出（winget 仅在输出为控制台时渲染
// 原生下载进度条），此模式不捕获输出；否则捕获全部输出，stream 非空时同时实时转发。
// 返回从输出中解析出的下载文件名（terminal 模式下为空，由调用方根据目录变化判断）。
func Download(exe, id, dir string, terminal bool, stream io.Writer) (files []string, output string, err error) {
	args := []string{
		"download",
		"--download-directory", ".",
		"--id", id,
		"--exact",
		"--accept-package-agreements",
		"--accept-source-agreements",
		"--disable-interactivity",
		"--output-locale", "en-US",
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	if terminal {
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if runErr := cmd.Run(); runErr != nil {
			return nil, "", &CmdError{Msg: exitMessage(runErr)}
		}
		return nil, "", nil
	}
	var buf bytes.Buffer
	if stream != nil {
		cmd.Stdout = io.MultiWriter(&buf, stream)
		cmd.Stderr = io.MultiWriter(&buf, stream)
	} else {
		cmd.Stdout = &buf
		cmd.Stderr = &buf
	}
	if runErr := cmd.Run(); runErr != nil {
		out := buf.String()
		return nil, out, &CmdError{Msg: shortError(out, runErr), Output: out}
	}
	return ParseDownloaded(buf.String()), buf.String(), nil
}

func run(exe string, args ...string) (string, error) {
	cmd := exec.Command(exe, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), &CmdError{Msg: shortError(string(out), err), Output: string(out)}
	}
	return string(out), nil
}

// ParseShow 解析 `winget show --output-locale en-US` 的输出。
func ParseShow(out string) *Info {
	out = normalize(out)
	info := &Info{}
	if m := versionRe.FindStringSubmatch(out); m != nil {
		info.LatestVersion = m[1]
	}
	seen := map[string]bool{}
	for _, m := range shaRe.FindAllStringSubmatch(out, -1) {
		s := strings.ToLower(m[1])
		if !seen[s] {
			seen[s] = true
			info.Shas = append(info.Shas, s)
		}
	}
	return info
}

// ParseLatestVersion 从 `winget show --versions` 输出中取第一条版本（最新）。
func ParseLatestVersion(out string) string {
	afterSep := false
	for _, line := range strings.Split(normalize(out), "\n") {
		t := strings.TrimSpace(line)
		if !afterSep {
			if len(t) >= 3 && strings.Trim(t, "-") == "" {
				afterSep = true
			}
			continue
		}
		if fields := strings.Fields(t); len(fields) > 0 {
			return fields[0]
		}
	}
	return ""
}

// ParseDownloaded 从 `winget download` 输出中提取 `Installer downloaded: <path>` 的文件名。
// 同时兼容 `\` 与 `/` 分隔符，并拒绝绝对路径及包含 `..` 的路径穿越。
func ParseDownloaded(out string) []string {
	var files []string
	for _, m := range downloadedRe.FindAllStringSubmatch(normalize(out), -1) {
		f := strings.ReplaceAll(strings.TrimSpace(m[1]), `\`, `/`)
		if f == "" || strings.HasPrefix(f, "/") || (len(f) >= 2 && f[1] == ':') {
			continue
		}
		bad := false
		for _, seg := range strings.Split(f, "/") {
			if seg == ".." {
				bad = true
				break
			}
		}
		if bad {
			continue
		}
		f = path.Clean(f)
		if f == "." || f == ".." {
			continue
		}
		files = append(files, f)
	}
	return files
}

func normalize(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// shortError 取 winget 输出的最后一行非空内容，压缩成简短错误。
func shortError(out string, err error) string {
	lines := strings.Split(normalize(out), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		return truncate(line, 90)
	}
	return exitMessage(err)
}

func exitMessage(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return fmt.Sprintf("winget 退出码 %d", ee.ExitCode())
	}
	return "执行 winget 失败"
}

func truncate(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}
