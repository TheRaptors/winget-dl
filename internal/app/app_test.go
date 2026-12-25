package app

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"winget-dl/internal/manifest"
)

func shaHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func setupPkg(t *testing.T, version, content string) (*manifest.Package, string) {
	t.Helper()
	dir := t.TempDir()
	sha := shaHex(content)
	yaml := "PackageIdentifier: Test.Pkg\nPackageVersion: " + version + "\nInstallers:\n- InstallerSha256: " + sha + "\n"
	if err := os.WriteFile(filepath.Join(dir, "m.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "Test Pkg_"+version+"_X64_inno_en-US.exe")
	if err := os.WriteFile(exe, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := manifest.Scan(dir)
	if err != nil || len(res.Packages) != 1 {
		t.Fatalf("Scan: %v, pkgs=%d", err, len(res.Packages))
	}
	return res.Packages[0], exe
}

func newTestRunner() *runner {
	return &runner{dirCache: map[string]*dirFiles{}, showCache: map[string]showEntry{}}
}

func TestAnalyzeIdentical(t *testing.T) {
	p, _ := setupPkg(t, "2.0.0", "hello")
	r := newTestRunner()
	a := r.analyze(p, "2.0.0", []string{shaHex("hello")})
	if !a.identical || !a.versionExists || a.filesMissing || a.sourceChanged {
		t.Fatalf("unexpected analysis: %+v", a)
	}
}

func TestAnalyzeCorrupted(t *testing.T) {
	p, exe := setupPkg(t, "2.0.0", "hello")
	if err := os.WriteFile(exe, []byte("corrupted"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := newTestRunner()
	a := r.analyze(p, "2.0.0", []string{shaHex("hello")})
	if a.identical || !a.versionExists || !a.filesMissing {
		t.Fatalf("unexpected analysis: %+v", a)
	}
	if got := promptReason(&a); got != "文件缺失或 SHA256 不一致" {
		t.Fatalf("promptReason = %q", got)
	}
}

func TestAnalyzeMissingFile(t *testing.T) {
	p, exe := setupPkg(t, "2.0.0", "hello")
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	r := newTestRunner()
	a := r.analyze(p, "2.0.0", []string{shaHex("hello")})
	if a.identical || !a.versionExists || !a.filesMissing {
		t.Fatalf("unexpected analysis: %+v", a)
	}
}

func TestAnalyzeNewVersion(t *testing.T) {
	p, _ := setupPkg(t, "1.0.0", "old")
	r := newTestRunner()
	newSha := shaHex("new")
	a := r.analyze(p, "2.0.0", []string{newSha})
	if a.identical || a.versionExists || !a.canCheck {
		t.Fatalf("unexpected analysis: %+v", a)
	}
	if got := newVersionDetail(p.LocalLatest()); got != "原版本 1.0.0" {
		t.Fatalf("newVersionDetail = %q", got)
	}
}

func TestAnalyzeSourceChanged(t *testing.T) {
	p, _ := setupPkg(t, "2.0.0", "hello")
	r := newTestRunner()
	a := r.analyze(p, "2.0.0", []string{shaHex("different")})
	if a.identical || !a.versionExists || !a.sourceChanged {
		t.Fatalf("unexpected analysis: %+v", a)
	}
	if got := promptReason(&a); got != "源清单 SHA256 已变化" {
		t.Fatalf("promptReason = %q", got)
	}
}

func TestAnalyzeNoHashInfo(t *testing.T) {
	dir := t.TempDir()
	yaml := "PackageIdentifier: Test.Pkg\nPackageVersion: 2.0.0\n"
	if err := os.WriteFile(filepath.Join(dir, "m.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Test.Pkg_2.0.0.exe"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, _ := manifest.Scan(dir)
	r := newTestRunner()
	a := r.analyze(res.Packages[0], "2.0.0", nil)
	if a.identical || a.canCheck || !a.versionExists {
		t.Fatalf("unexpected analysis: %+v", a)
	}
	if got := promptReason(&a); got != "无法核对 SHA256" {
		t.Fatalf("promptReason = %q", got)
	}
}

func TestFilterPackages(t *testing.T) {
	pkgs := []*manifest.Package{{ID: "A.B"}, {ID: "C.D"}}
	if got := filterPackages(pkgs, idList{"a.b"}); len(got) != 1 || got[0].ID != "A.B" {
		t.Fatalf("filter = %v", got)
	}
	if got := filterPackages(pkgs, nil); len(got) != 2 {
		t.Fatalf("filter nil = %d", len(got))
	}
}

func TestAskParsesAnswers(t *testing.T) {
	for _, c := range []struct {
		in   string
		want bool
	}{
		{"y\n", true},
		{"Y\n", true},
		{"yes\n", true},
		{"是\n", true},
		{"n\n", false},
		{"\n", false},
		{"", false},
	} {
		r := &runner{stdin: bufio.NewReader(strings.NewReader(c.in))}
		if got := r.ask("测试？"); got != c.want {
			t.Errorf("ask(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}
