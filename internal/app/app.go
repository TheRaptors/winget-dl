// Package app 实现 winget-dl 的命令行入口与处理流程。
package app

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fatih/color"

	"winget-dl/internal/manifest"
	"winget-dl/internal/table"
	"winget-dl/internal/term"
	"winget-dl/internal/winget"
)

var version = "dev"

const (
	statusUpToDate      = "up_to_date"
	statusDownloaded    = "downloaded"
	statusSkipped       = "skipped"
	statusWouldDownload = "would_download"
	statusWouldPrompt   = "would_prompt"
	statusFailed        = "failed"
)

type result struct {
	Dir           string   `json:"dir"`
	PackageID     string   `json:"package_id"`
	LocalVersion  string   `json:"local_version,omitempty"`
	LatestVersion string   `json:"latest_version,omitempty"`
	Status        string   `json:"status"`
	SHA256Match   *bool    `json:"sha256_match,omitempty"`
	Downloaded    []string `json:"downloaded,omitempty"`
	Detail        string   `json:"detail,omitempty"`
	Error         string   `json:"error,omitempty"`
}

type options struct {
	root    string
	ids     idList
	dryRun  bool
	yes     bool
	force   bool
	asJSON  bool
	version bool
}

type idList []string

func (l *idList) String() string { return strings.Join(*l, ",") }

func (l *idList) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			*l = append(*l, part)
		}
	}
	return nil
}

func parseArgs(args []string) (*options, error) {
	opts := &options{}
	fs := flag.NewFlagSet("winget-dl", flag.ContinueOnError)
	fs.SetOutput(os.Stdout)
	fs.Usage = func() { printUsage(fs.Output()) }
	fs.Var(&opts.ids, "id", "只处理指定 PackageIdentifier（可重复或逗号分隔）")
	fs.BoolVar(&opts.dryRun, "n", false, "仅检查状态，不下载")
	fs.BoolVar(&opts.dryRun, "dry-run", false, "同 -n")
	fs.BoolVar(&opts.yes, "y", false, "版本已存在时直接重新下载，不再询问")
	fs.BoolVar(&opts.yes, "yes", false, "同 -y")
	fs.BoolVar(&opts.force, "f", false, "忽略已有文件，一律重新下载")
	fs.BoolVar(&opts.force, "force", false, "同 -f")
	fs.BoolVar(&opts.asJSON, "j", false, "以 JSON 输出结果")
	fs.BoolVar(&opts.asJSON, "json", false, "同 -j")
	fs.BoolVar(&opts.version, "v", false, "显示版本")
	fs.BoolVar(&opts.version, "version", false, "同 -v")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	rest := fs.Args()
	if len(rest) > 1 {
		return nil, fmt.Errorf("参数过多：%s", strings.Join(rest[1:], " "))
	}
	opts.root = "."
	if len(rest) == 1 {
		opts.root = rest[0]
	}
	return opts, nil
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `winget-dl - 扫描 *.yaml 中的 PackageIdentifier 并执行 winget download

用法:
  winget-dl [选项] [目录]

默认递归扫描当前目录下的 *.yaml，提取其中的 PackageIdentifier（同一目录内去重），
然后进入清单所在目录执行:
  winget download --download-directory . --id <pkgid>

选项:
  -id <pkgid>    只处理指定 PackageIdentifier，可重复或逗号分隔
  -n, --dry-run  仅检查并展示状态，不下载
  -y, --yes      当前版本已存在但需确认时直接重新下载，不再询问
  -f, --force    忽略已有文件与哈希，一律重新下载
  -j, --json     以 JSON 输出结果
  -v, --version  显示版本
  -h, --help     显示帮助

判断规则:
  * 源上最新版本在本地已有且 SHA256 一致 → 跳过
  * 最新版本已存在但 SHA256 不一致或文件缺失 → 提示是否重新下载
  * 本地没有最新版本 → 直接执行 winget download
`)
}

func Run(args []string) int {
	opts, err := parseArgs(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(os.Stderr, "✗", err)
		return 2
	}
	if opts.version {
		fmt.Println("winget-dl", version)
		return 0
	}

	scan, err := manifest.Scan(opts.root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "✗ 扫描失败:", err)
		return 1
	}
	pkgs := filterPackages(scan.Packages, opts.ids)
	if len(pkgs) == 0 {
		if len(opts.ids) > 0 {
			fmt.Printf("未找到匹配的 PackageIdentifier: %s\n", strings.Join(opts.ids, ", "))
		} else {
			fmt.Printf("未在 %s 下找到包含 PackageIdentifier 的 *.yaml\n", opts.root)
		}
		return 0
	}
	exe, err := winget.Find()
	if err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		return 1
	}

	start := time.Now()
	h := &runner{
		exe:       exe,
		opts:      opts,
		stdin:     bufio.NewReader(os.Stdin),
		showCache: map[string]showEntry{},
		dirCache:  map[string]*dirFiles{},
	}
	if !opts.asJSON {
		fmt.Println(color.HiBlackString("扫描 %s：%d 个清单 → %d 个目录 / %d 个包", opts.root, scan.Manifests, scan.Dirs, len(pkgs)))
	}
	results := make([]result, 0, len(pkgs))
	for _, p := range pkgs {
		results = append(results, h.process(p))
	}
	elapsed := time.Since(start)

	if opts.asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(results); err != nil {
			fmt.Fprintln(os.Stderr, "✗ 输出 JSON 失败:", err)
			return 1
		}
	} else {
		printResults(results, elapsed)
	}
	for _, r := range results {
		if r.Status == statusFailed {
			return 1
		}
	}
	return 0
}

func filterPackages(pkgs []*manifest.Package, ids idList) []*manifest.Package {
	if len(ids) == 0 {
		return pkgs
	}
	set := map[string]bool{}
	for _, id := range ids {
		set[strings.ToLower(strings.TrimSpace(id))] = true
	}
	var out []*manifest.Package
	for _, p := range pkgs {
		if set[strings.ToLower(p.ID)] {
			out = append(out, p)
		}
	}
	return out
}

type showEntry struct {
	info *winget.Info
	err  error
}

type dirFiles struct {
	names   []string
	sha     map[string][]string // sha256 -> 文件名
	fileSha map[string]string   // 文件名 -> sha256
}

type runner struct {
	exe       string
	opts      *options
	stdin     *bufio.Reader
	showCache map[string]showEntry
	dirCache  map[string]*dirFiles
}

type analysis struct {
	expectedShas  []string
	canCheck      bool
	identical     bool
	versionExists bool
	filesMissing  bool
	sourceChanged bool
}

func (h *runner) show(id string) showEntry {
	key := strings.ToLower(id)
	if e, ok := h.showCache[key]; ok {
		return e
	}
	info, err := winget.Show(h.exe, id)
	e := showEntry{info: info, err: err}
	h.showCache[key] = e
	return e
}

func (h *runner) dirInfo(dir string) *dirFiles {
	if d, ok := h.dirCache[dir]; ok {
		return d
	}
	d := &dirFiles{sha: map[string][]string{}, fileSha: map[string]string{}}
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext == ".yaml" || ext == ".yml" {
				continue
			}
			d.names = append(d.names, e.Name())
			if sum, err := fileSHA256(filepath.Join(dir, e.Name())); err == nil {
				d.sha[sum] = append(d.sha[sum], e.Name())
				d.fileSha[e.Name()] = sum
			}
		}
	}
	h.dirCache[dir] = d
	return d
}

func (h *runner) analyze(p *manifest.Package, latest string, showShas []string) analysis {
	var a analysis
	localShas := p.ShasFor(latest)
	localHas := p.HasVersion(latest)

	di := h.dirInfo(p.Dir)
	expected := localShas
	if len(expected) == 0 {
		expected = showShas
	}
	a.expectedShas = expected
	a.canCheck = len(expected) > 0

	allMatched := a.canCheck
	for _, sha := range expected {
		if len(di.sha[sha]) == 0 {
			allMatched = false
			break
		}
	}
	a.filesMissing = a.canCheck && !allMatched

	if localHas && len(localShas) > 0 && len(showShas) > 0 {
		for _, sha := range localShas {
			if !slices.Contains(showShas, sha) {
				a.sourceChanged = true
				break
			}
		}
	}
	a.identical = allMatched && !a.sourceChanged

	nameHasVersion := false
	for _, name := range di.names {
		if strings.Contains(strings.ToLower(name), strings.ToLower(latest)) {
			nameHasVersion = true
			break
		}
	}
	a.versionExists = localHas || nameHasVersion || a.identical
	return a
}

func (h *runner) process(p *manifest.Package) result {
	verbose := !h.opts.asJSON
	res := result{
		Dir:          p.DirRel,
		PackageID:    p.ID,
		LocalVersion: p.LocalLatest(),
	}
	if verbose {
		fmt.Println(color.HiBlackString("· 检查 %s @ %s", p.ID, p.DirRel))
	}
	se := h.show(p.ID)
	if se.err != nil {
		res.Status = statusFailed
		res.Error = se.err.Error()
		res.Detail = res.Error
		if verbose {
			fmt.Println(color.RedString("  ✗ %s", res.Error))
		}
		return res
	}
	info := se.info
	latest := info.LatestVersion
	res.LatestVersion = latest

	if res.LocalVersion != "" && manifest.CompareVersion(res.LocalVersion, latest) > 0 {
		res.Status = statusSkipped
		res.Detail = "本地版本高于源版本"
		return res
	}

	a := h.analyze(p, latest, info.Shas)

	if h.opts.dryRun {
		switch {
		case h.opts.force:
			res.Status = statusWouldDownload
			res.Detail = "强制重新下载"
		case a.identical:
			res.Status = statusUpToDate
			res.Detail = "版本已存在，SHA256 一致"
			res.SHA256Match = boolPtr(true)
		case a.versionExists:
			res.Status = statusWouldPrompt
			res.Detail = promptReason(&a)
			if a.canCheck {
				res.SHA256Match = boolPtr(false)
			}
		default:
			res.Status = statusWouldDownload
			res.Detail = newVersionDetail(res.LocalVersion)
		}
		return res
	}

	if h.opts.force {
		res.Detail = "强制重新下载"
		h.download(p, &res, &a, info.Shas, verbose)
		return res
	}
	if a.identical {
		res.Status = statusUpToDate
		res.Detail = "版本已存在，SHA256 一致"
		res.SHA256Match = boolPtr(true)
		return res
	}
	if a.versionExists {
		reason := promptReason(&a)
		if a.canCheck {
			res.SHA256Match = boolPtr(false)
		}
		if h.opts.asJSON && !h.opts.yes {
			res.Status = statusSkipped
			res.Detail = "版本已存在，需 -y 确认"
			return res
		}
		if !h.opts.yes {
			q := fmt.Sprintf("%s %s 已存在（%s），是否重新下载？", p.ID, latest, reason)
			if !h.ask(q) {
				res.Status = statusSkipped
				res.Detail = "版本已存在，已取消"
				return res
			}
		}
		h.download(p, &res, &a, info.Shas, verbose)
		return res
	}
	h.download(p, &res, &a, info.Shas, verbose)
	return res
}

func promptReason(a *analysis) string {
	switch {
	case !a.canCheck:
		return "无法核对 SHA256"
	case a.filesMissing:
		return "文件缺失或 SHA256 不一致"
	case a.sourceChanged:
		return "源清单 SHA256 已变化"
	default:
		return "SHA256 不一致"
	}
}

func newVersionDetail(localVersion string) string {
	if localVersion != "" {
		return "原版本 " + localVersion
	}
	return "尚未下载"
}

func (h *runner) download(p *manifest.Package, res *result, a *analysis, showShas []string, verbose bool) {
	terminal := verbose && term.IsTerminal(os.Stdout)
	if verbose {
		fmt.Println(color.CyanString("⇩ 下载 %s %s → %s", p.ID, res.LatestVersion, p.DirRel))
	}
	var stream io.Writer
	if verbose && !terminal {
		stream = os.Stdout
	}
	var before map[string]string
	if terminal {
		before = h.dirInfo(p.Dir).fileSha
	}
	files, _, err := winget.Download(h.exe, p.ID, p.Dir, terminal, stream)
	if err != nil {
		res.Status = statusFailed
		res.Error = err.Error()
		res.Detail = res.Error
		res.SHA256Match = nil
		res.Downloaded = nil
		if verbose {
			fmt.Println(color.RedString("  ✗ %s", res.Error))
		}
		return
	}
	delete(h.dirCache, p.Dir)
	di := h.dirInfo(p.Dir)
	if len(files) == 0 && terminal {
		// winget 直接写控制台时不捕获输出，通过下载前后的文件变化判断下载结果。
		files = changedFiles(before, di)
	}
	expected := showShas
	if len(expected) == 0 {
		expected = a.expectedShas
	}
	if len(files) == 0 && len(expected) > 0 {
		seen := map[string]bool{}
		for _, sha := range expected {
			for _, name := range di.sha[sha] {
				if !seen[name] {
					seen[name] = true
					files = append(files, name)
				}
			}
		}
	}
	res.Status = statusDownloaded
	res.Downloaded = files

	if len(expected) > 0 {
		ok := true
		for _, sha := range expected {
			if len(di.sha[sha]) == 0 {
				ok = false
				break
			}
		}
		if ok {
			for _, f := range files {
				sum, err := fileSHA256(filepath.Join(p.Dir, filepath.FromSlash(f)))
				if err != nil || !slices.Contains(expected, sum) {
					ok = false
					break
				}
			}
		}
		res.SHA256Match = boolPtr(ok)
		if ok {
			res.Detail = "SHA256 校验通过"
		} else {
			res.Detail = "SHA256 校验失败"
		}
	} else {
		res.Detail = "已下载"
	}
	if verbose {
		if res.Detail == "SHA256 校验失败" {
			fmt.Println(color.YellowString("  ! %s", res.Detail))
		} else {
			fmt.Println(color.GreenString("  ✓ %s", res.Detail))
		}
	}
}

func changedFiles(before map[string]string, di *dirFiles) []string {
	var out []string
	for _, name := range di.names {
		if sum, ok := before[name]; !ok || sum != di.fileSha[name] {
			out = append(out, name)
		}
	}
	return out
}

func (h *runner) ask(question string) bool {
	fmt.Printf("%s %s [y/N] ", color.YellowString("?"), question)
	line, err := h.stdin.ReadString('\n')
	if err != nil && line == "" {
		fmt.Println()
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes", "是":
		return true
	}
	return false
}

func printResults(results []result, elapsed time.Duration) {
	cols := []table.Column{
		{Header: "目录", Min: 20},
		{Header: "PackageID", Min: 22},
		{Header: "最新版本", Min: 8},
		{Header: "状态", Min: 6},
		{Header: "说明", Min: 16},
	}
	rows := make([][]table.Cell, 0, len(results))
	for _, r := range results {
		label, attr := statusStyle(r.Status)
		latest := r.LatestVersion
		if latest == "" {
			latest = "-"
		}
		rows = append(rows, []table.Cell{
			{Text: r.Dir},
			{Text: r.PackageID},
			{Text: latest},
			{Text: label, Color: attr},
			{Text: r.Detail},
		})
	}
	fmt.Println(table.Render(cols, rows))

	counts := map[string]int{}
	for _, r := range results {
		counts[r.Status]++
	}
	var parts []string
	for _, s := range []string{statusUpToDate, statusDownloaded, statusSkipped, statusWouldDownload, statusWouldPrompt, statusFailed} {
		if counts[s] > 0 {
			label, _ := statusStyle(s)
			parts = append(parts, fmt.Sprintf("%s %d", label, counts[s]))
		}
	}
	fmt.Printf("共 %d 个包：%s，耗时 %.1fs\n", len(results), strings.Join(parts, "，"), elapsed.Seconds())
}

func statusStyle(status string) (string, color.Attribute) {
	switch status {
	case statusUpToDate:
		return "已最新", color.FgGreen
	case statusDownloaded:
		return "已下载", color.FgHiGreen
	case statusSkipped:
		return "已跳过", color.FgYellow
	case statusWouldDownload:
		return "待下载", color.FgCyan
	case statusWouldPrompt:
		return "待确认", color.FgYellow
	case statusFailed:
		return "失败", color.FgRed
	default:
		return status, 0
	}
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func boolPtr(v bool) *bool { return &v }
