package table

import (
	"strings"
	"testing"

	"github.com/fatih/color"
)

func TestDisplayWidth(t *testing.T) {
	cases := []struct {
		s    string
		want int
	}{
		{"abc", 3},
		{"中文", 4},
		{"a中b", 4},
		{"新建文件夹", 10},
		{"4.4.7.28397", 11},
		{"", 0},
	}
	for _, c := range cases {
		if got := DisplayWidth(c.s); got != c.want {
			t.Errorf("DisplayWidth(%q) = %d, want %d", c.s, got, c.want)
		}
	}
}

func TestRenderAlignedAndBordered(t *testing.T) {
	color.NoColor = true
	cols := []Column{
		{Header: "目录", Min: 10},
		{Header: "PackageID", Min: 10},
		{Header: "状态", Min: 6},
		{Header: "说明", Min: 10},
	}
	rows := [][]Cell{
		{{Text: "Beyond Compare/Beyond Compare 4"}, {Text: "ScooterSoftware.BeyondCompare.4"}, {Text: "已最新", Color: color.FgGreen}, {Text: "版本已存在，SHA256 一致"}},
		{{Text: "短"}, {Text: "A.B"}, {Text: "待下载"}, {Text: "英文 long english description that should wrap"}},
	}
	out := Render(cols, rows)
	lines := strings.Split(out, "\n")
	if len(lines) < 5 {
		t.Fatalf("unexpected output:\n%s", out)
	}
	if !strings.HasPrefix(lines[0], "┌") || !strings.HasPrefix(lines[len(lines)-1], "└") {
		t.Fatalf("missing borders:\n%s", out)
	}
	w := DisplayWidth(lines[0])
	for i, ln := range lines {
		if DisplayWidth(ln) != w {
			t.Errorf("line %d width = %d, want %d:\n%s", i, DisplayWidth(ln), w, out)
		}
	}
	if !strings.Contains(out, "已最新") || !strings.Contains(out, "ScooterSoftware.BeyondCompare.4") {
		t.Fatalf("missing cell content:\n%s", out)
	}
	// 自动折行：内容超过终端默认宽度 120 时仍应保持等宽（每行显示宽度一致）
	if w > 120 {
		t.Fatalf("table width %d exceeds 120", w)
	}
}

func TestWrapTextCJK(t *testing.T) {
	got := wrapText("中文测试", 4)
	if len(got) != 2 || got[0] != "中文" || got[1] != "测试" {
		t.Fatalf("wrapText = %q", got)
	}
	got = wrapText("a\nb", 10)
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("wrapText newline = %q", got)
	}
}
