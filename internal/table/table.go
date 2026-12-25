// Package table 渲染带边框、按终端显示宽度对齐并自动折行的表格。
package table

import (
	"os"
	"strings"

	"github.com/fatih/color"

	"winget-dl/internal/term"
)

type Cell struct {
	Text  string
	Color color.Attribute
}

type Column struct {
	Header string
	// Min 为该列可被压缩到的最小显示宽度，0 表示以表头宽度为准。
	Min int
}

// Render 根据终端宽度（无法探测时按 120 列）渲染表格，返回不带结尾换行的字符串。
func Render(cols []Column, rows [][]Cell) string {
	if len(cols) == 0 {
		return ""
	}
	n := len(cols)
	widthLimit := term.Width(os.Stdout)
	if widthLimit <= 0 {
		widthLimit = 120
	}
	if widthLimit < 40 {
		widthLimit = 40
	}

	widths := make([]int, n)
	for i, c := range cols {
		widths[i] = maxInt(widths[i], maxLineWidth(c.Header))
	}
	for _, row := range rows {
		for i := 0; i < n && i < len(row); i++ {
			widths[i] = maxInt(widths[i], maxLineWidth(row[i].Text))
		}
	}

	frame := 3*n + 1
	total := frame
	for _, w := range widths {
		total += w
	}
	for total > widthLimit {
		idx, best := -1, 0
		for i := 0; i < n; i++ {
			min := cols[i].Min
			if min <= 0 {
				min = maxLineWidth(cols[i].Header)
			}
			if excess := widths[i] - min; excess > best {
				best, idx = excess, i
			}
		}
		if idx < 0 {
			break
		}
		widths[idx]--
		total--
	}

	headerLines := make([][]string, n)
	headerHeight := 1
	for i, c := range cols {
		headerLines[i] = wrapText(c.Header, widths[i])
		if len(headerLines[i]) > headerHeight {
			headerHeight = len(headerLines[i])
		}
	}
	wrapped := make([][][]string, len(rows))
	for r, row := range rows {
		wrapped[r] = make([][]string, n)
		for i := 0; i < n; i++ {
			var text string
			if i < len(row) {
				text = row[i].Text
			}
			wrapped[r][i] = wrapText(text, widths[i])
		}
	}

	border := color.New(color.FgHiBlack)
	var sb strings.Builder

	writeBorder := func(left, mid, right string) {
		sb.WriteString(border.Sprint(left))
		for i, w := range widths {
			if i > 0 {
				sb.WriteString(border.Sprint(mid))
			}
			sb.WriteString(border.Sprint(strings.Repeat("─", w+2)))
		}
		sb.WriteString(border.Sprint(right))
		sb.WriteString("\n")
	}
	writeLine := func(cells []string, attrs []color.Attribute) {
		sb.WriteString(border.Sprint("│"))
		for i := 0; i < n; i++ {
			sb.WriteString(" ")
			text := padRight(cells[i], widths[i])
			if attrs[i] != 0 {
				sb.WriteString(color.New(attrs[i]).Sprint(text))
			} else {
				sb.WriteString(text)
			}
			sb.WriteString(" ")
			sb.WriteString(border.Sprint("│"))
		}
		sb.WriteString("\n")
	}

	writeBorder("┌", "┬", "┐")
	headerAttrs := make([]color.Attribute, n)
	for i := range headerAttrs {
		headerAttrs[i] = color.Bold | color.FgHiCyan
	}
	for ln := 0; ln < headerHeight; ln++ {
		cells := make([]string, n)
		for i := 0; i < n; i++ {
			if ln < len(headerLines[i]) {
				cells[i] = headerLines[i][ln]
			}
		}
		writeLine(cells, headerAttrs)
	}
	writeBorder("├", "┼", "┤")
	for r := range wrapped {
		height := 1
		for i := 0; i < n; i++ {
			if len(wrapped[r][i]) > height {
				height = len(wrapped[r][i])
			}
		}
		attrs := make([]color.Attribute, n)
		for i := 0; i < n && i < len(rows[r]); i++ {
			attrs[i] = rows[r][i].Color
		}
		for ln := 0; ln < height; ln++ {
			cells := make([]string, n)
			for i := 0; i < n; i++ {
				if ln < len(wrapped[r][i]) {
					cells[i] = wrapped[r][i][ln]
				}
			}
			writeLine(cells, attrs)
		}
		if r < len(wrapped)-1 {
			writeBorder("├", "┼", "┤")
		}
	}
	writeBorder("└", "┴", "┘")
	return strings.TrimSuffix(sb.String(), "\n")
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func maxLineWidth(s string) int {
	best := 0
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if w := DisplayWidth(line); w > best {
			best = w
		}
	}
	return best
}

func padRight(s string, width int) string {
	if d := DisplayWidth(s); d < width {
		return s + strings.Repeat(" ", width-d)
	}
	return s
}

// wrapText 按终端显示宽度折行，保留原有换行。
func wrapText(s string, width int) []string {
	if width <= 0 {
		width = 1
	}
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		var cur []rune
		curW := 0
		for _, r := range para {
			rw := RuneWidth(r)
			if curW+rw > width && len(cur) > 0 {
				out = append(out, string(cur))
				cur = cur[:0]
				curW = 0
			}
			cur = append(cur, r)
			curW += rw
		}
		if len(cur) > 0 {
			out = append(out, string(cur))
		}
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}
