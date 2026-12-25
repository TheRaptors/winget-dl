// Package manifest 递归扫描目录下的 winget 清单 (*.yaml)，提取 PackageIdentifier 并按目录去重。
package manifest

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type Installer struct {
	Architecture    string `yaml:"Architecture"`
	InstallerType   string `yaml:"InstallerType"`
	InstallerLocale string `yaml:"InstallerLocale"`
	Scope           string `yaml:"Scope"`
	InstallerSha256 string `yaml:"InstallerSha256"`
	InstallerUrl    string `yaml:"InstallerUrl"`
}

type Manifest struct {
	PackageIdentifier string      `yaml:"PackageIdentifier"`
	PackageVersion    string      `yaml:"PackageVersion"`
	PackageName       string      `yaml:"PackageName"`
	Installers        []Installer `yaml:"Installers"`
	Path              string      `yaml:"-"`
}

// Package 是同一目录下按 PackageIdentifier 去重后的包。
type Package struct {
	ID        string
	Dir       string
	DirRel    string
	Name      string
	Manifests []string

	versions map[string][]Installer
}

type Result struct {
	Packages  []*Package
	Manifests int
	Dirs      int
}

func Scan(root string) (*Result, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("目录不存在: %s", root)
		}
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("不是目录: %s", root)
	}

	res := &Result{}
	groups := map[string]*Package{}
	dirs := map[string]bool{}

	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if path != absRoot {
				name := d.Name()
				if name == "vendor" || name == "node_modules" || strings.HasPrefix(name, ".") {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".yaml") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		var m Manifest
		if err := yaml.Unmarshal(data, &m); err != nil {
			return nil
		}
		id := strings.TrimSpace(m.PackageIdentifier)
		if id == "" {
			return nil
		}
		m.Path = path
		res.Manifests++

		dir := filepath.Dir(path)
		dirs[dir] = true
		key := dir + "\x00" + strings.ToLower(id)
		p := groups[key]
		if p == nil {
			rel, relErr := filepath.Rel(absRoot, dir)
			if relErr != nil {
				rel = dir
			}
			p = &Package{
				ID:       id,
				Dir:      dir,
				DirRel:   filepath.ToSlash(rel),
				versions: map[string][]Installer{},
			}
			groups[key] = p
			res.Packages = append(res.Packages, p)
		}
		if p.Name == "" {
			p.Name = strings.TrimSpace(m.PackageName)
		}
		p.Manifests = append(p.Manifests, path)
		if v := strings.TrimSpace(m.PackageVersion); v != "" {
			p.versions[v] = append(p.versions[v], m.Installers...)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	res.Dirs = len(dirs)
	sort.Slice(res.Packages, func(i, j int) bool {
		if res.Packages[i].DirRel != res.Packages[j].DirRel {
			return res.Packages[i].DirRel < res.Packages[j].DirRel
		}
		return strings.ToLower(res.Packages[i].ID) < strings.ToLower(res.Packages[j].ID)
	})
	return res, nil
}

// Versions 返回本地清单中出现过的版本号（升序）。
func (p *Package) Versions() []string {
	out := make([]string, 0, len(p.versions))
	for v := range p.versions {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return CompareVersion(out[i], out[j]) < 0 })
	return out
}

func (p *Package) LocalLatest() string {
	vs := p.Versions()
	if len(vs) == 0 {
		return ""
	}
	return vs[len(vs)-1]
}

func (p *Package) HasVersion(v string) bool {
	_, ok := p.versions[v]
	return ok
}

// ShasFor 返回指定版本清单中的 InstallerSha256（小写去重）。
func (p *Package) ShasFor(v string) []string {
	var out []string
	seen := map[string]bool{}
	for _, ins := range p.versions[v] {
		sha := strings.ToLower(strings.TrimSpace(ins.InstallerSha256))
		if sha == "" || seen[sha] {
			continue
		}
		seen[sha] = true
		out = append(out, sha)
	}
	return out
}

// CompareVersion 粗略比较点分版本号，数字段按数值比较，返回 -1/0/1。
func CompareVersion(a, b string) int {
	ta, tb := tokenize(a), tokenize(b)
	n := len(ta)
	if len(tb) > n {
		n = len(tb)
	}
	for i := 0; i < n; i++ {
		x, y := "0", "0"
		if i < len(ta) {
			x = ta[i]
		}
		if i < len(tb) {
			y = tb[i]
		}
		if c := compareChunk(x, y); c != 0 {
			return c
		}
	}
	return 0
}

func tokenize(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		if !isAlnum(s[i]) {
			i++
			continue
		}
		digit := isDigit(s[i])
		j := i
		for j < len(s) && isAlnum(s[j]) && isDigit(s[j]) == digit {
			j++
		}
		out = append(out, s[i:j])
		i = j
	}
	return out
}

func compareChunk(a, b string) int {
	an, bn := isNumber(a), isNumber(b)
	switch {
	case an && bn:
		a = strings.TrimLeft(a, "0")
		b = strings.TrimLeft(b, "0")
		if a == "" {
			a = "0"
		}
		if b == "" {
			b = "0"
		}
		if len(a) != len(b) {
			if len(a) < len(b) {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	case an:
		return 1
	case bn:
		return -1
	default:
		return strings.Compare(a, b)
	}
}

func isNumber(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) {
			return false
		}
	}
	return true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isAlnum(c byte) bool {
	return isDigit(c) || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
