package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanGroupsAndDedupes(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "dir1", "a.yaml"), `PackageIdentifier: Pkg.A
PackageVersion: 1.0.0
PackageName: Pkg A
Installers:
- Architecture: x64
  InstallerSha256: AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA
`)
	writeFile(t, filepath.Join(root, "dir1", "b.yaml"), `PackageIdentifier: Pkg.A
PackageVersion: 1.0.1
PackageName: Pkg A
Installers:
- InstallerSha256: BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB
- InstallerSha256: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
`)
	writeFile(t, filepath.Join(root, "dir1", "c.yaml"), `PackageIdentifier: Pkg.B
PackageVersion: 2.0.0
`)
	writeFile(t, filepath.Join(root, "dir2", "d.yaml"), `PackageIdentifier: pkg.a
PackageVersion: 1.0.1
`)
	writeFile(t, filepath.Join(root, "dir2", "other.yaml"), "foo: bar\n")
	writeFile(t, filepath.Join(root, "dir2", "broken.yaml"), "PackageIdentifier: [unclosed\n")
	writeFile(t, filepath.Join(root, "vendor", "v.yaml"), `PackageIdentifier: Pkg.Vendor
PackageVersion: 9.9.9
`)

	res, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if res.Manifests != 4 {
		t.Fatalf("Manifests = %d, want 4", res.Manifests)
	}
	if res.Dirs != 2 {
		t.Fatalf("Dirs = %d, want 2", res.Dirs)
	}
	if len(res.Packages) != 3 {
		t.Fatalf("Packages = %d, want 3", len(res.Packages))
	}

	// 排序：dir1/Pkg.A, dir1/Pkg.B, dir2/Pkg.A
	p := res.Packages[0]
	if p.ID != "Pkg.A" || p.DirRel != "dir1" {
		t.Fatalf("first package = %s @ %s", p.ID, p.DirRel)
	}
	if got := p.Versions(); len(got) != 2 || got[0] != "1.0.0" || got[1] != "1.0.1" {
		t.Fatalf("Versions = %v", got)
	}
	if p.LocalLatest() != "1.0.1" {
		t.Fatalf("LocalLatest = %s", p.LocalLatest())
	}
	if shas := p.ShasFor("1.0.1"); len(shas) != 1 || shas[0] != strings.Repeat("b", 64) {
		t.Fatalf("ShasFor(1.0.1) = %v", shas)
	}
	if !p.HasVersion("1.0.0") || p.HasVersion("9.9.9") {
		t.Fatalf("HasVersion mismatch")
	}
	if res.Packages[2].ID != "pkg.a" || res.Packages[2].DirRel != "dir2" {
		t.Fatalf("third package = %s @ %s", res.Packages[2].ID, res.Packages[2].DirRel)
	}
}

func TestScanRootErrors(t *testing.T) {
	if _, err := Scan(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected error for missing root")
	}
	file := filepath.Join(t.TempDir(), "f.yaml")
	writeFile(t, file, "PackageIdentifier: X\n")
	if _, err := Scan(file); err == nil {
		t.Fatal("expected error for file root")
	}
}

func TestCompareVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"4.4.7.28397", "4.4.6.27483", 1},
		{"16.0.0", "9.9.9", 1},
		{"1.0", "1.0.0", 0},
		{"1.0.0-beta", "1.0.0", -1},
		{"5.2.8.33052", "5.2.8.33052", 0},
		{"1.10.0", "1.9.9", 1},
	}
	for _, c := range cases {
		if got := CompareVersion(c.a, c.b); got != c.want {
			t.Errorf("CompareVersion(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := CompareVersion(c.b, c.a); got != -c.want {
			t.Errorf("CompareVersion(%q, %q) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}
