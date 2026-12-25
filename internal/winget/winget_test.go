package winget

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

const sampleShow = `Found Beyond Compare 4 [ScooterSoftware.BeyondCompare.4]
Version: 4.4.7.28397
Publisher: Scooter Software
Installer:
  Installer Type: inno
  Installer Locale: zh-CN
  Installer Url: https://www.scootersoftware.com/files/BCompare-zh-4.4.7.28397.exe
  Installer SHA256: 9DA5BAB97EB3D97EEABB1EED85EC1A03EA5D28021F558D5AAEFC8AE48AA2BF00
  Release Date: 2023-10-19
`

func TestParseShow(t *testing.T) {
	info := ParseShow(sampleShow)
	if info.LatestVersion != "4.4.7.28397" {
		t.Fatalf("LatestVersion = %q", info.LatestVersion)
	}
	want := []string{"9da5bab97eb3d97eeabb1eed85ec1a03ea5d28021f558d5aaefc8ae48aa2bf00"}
	if !reflect.DeepEqual(info.Shas, want) {
		t.Fatalf("Shas = %v", info.Shas)
	}
}

func TestParseShowCRLFAndDedup(t *testing.T) {
	out := "Found X [A.B]\r\nVersion: 1.2.3\r\n  Installer SHA256: " + strings.Repeat("a", 64) + "\r\n  Installer SHA256: " + strings.Repeat("A", 64) + "\r\n"
	info := ParseShow(out)
	if info.LatestVersion != "1.2.3" {
		t.Fatalf("LatestVersion = %q", info.LatestVersion)
	}
	if len(info.Shas) != 1 || info.Shas[0] != strings.Repeat("a", 64) {
		t.Fatalf("Shas = %v", info.Shas)
	}
}

func TestParseLatestVersion(t *testing.T) {
	out := `Found Beyond Compare 4 [ScooterSoftware.BeyondCompare.4]
Version
-----------
4.4.7.28397
4.4.6.27483
`
	if got := ParseLatestVersion(out); got != "4.4.7.28397" {
		t.Fatalf("ParseLatestVersion = %q", got)
	}
	if got := ParseLatestVersion("No package found matching input criteria."); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
}

func TestParseDownloaded(t *testing.T) {
	out := `Installer downloaded: .\Beyond Compare 4_4.4.7.28397_X64_inno_zh-CN.exe
Installer downloaded: ./sub/a.zip
Installer downloaded: ..\evil.exe
Installer downloaded: C:\abs\evil.exe
`
	got := ParseDownloaded(out)
	want := []string{"Beyond Compare 4_4.4.7.28397_X64_inno_zh-CN.exe", "sub/a.zip"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseDownloaded = %v", got)
	}
}

func TestShortError(t *testing.T) {
	msg := shortError("line1\n\nNo package found matching input criteria.\n", errors.New("exit status 20"))
	if msg != "No package found matching input criteria." {
		t.Fatalf("shortError = %q", msg)
	}
	if got := shortError("", errors.New("boom")); got != "执行 winget 失败" {
		t.Fatalf("fallback = %q", got)
	}
	long := shortError(strings.Repeat("长", 200), errors.New("x"))
	if n := len([]rune(long)); n != 91 {
		t.Fatalf("truncated runes = %d", n)
	}
}
