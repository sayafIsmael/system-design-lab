// Terminal colours, switched off by NO_COLOR or when output is not a terminal.
package lib

import (
	"math"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"
)

var colour = os.Getenv("NO_COLOR") == "" && (isTerminal() || os.Getenv("FORCE_COLOR") == "1")

func isTerminal() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// Paint colours a string.
type Paint func(string) string

func paint(code string) Paint {
	return func(text string) string {
		if !colour {
			return text
		}
		return "\x1b[" + code + "m" + text + "\x1b[0m"
	}
}

var (
	Bold    = paint("1")
	Dim     = paint("2")
	Red     = paint("31")
	Green   = paint("32")
	Yellow  = paint("33")
	Blue    = paint("34")
	Magenta = paint("35")
	Cyan    = paint("36")
)

var escapes = regexp.MustCompile("\x1b\\[[0-9;]*m")

// Visible is the width of a string on screen.
func Visible(text string) int { return utf8.RuneCountInString(escapes.ReplaceAllString(text, "")) }

// Pad adds spaces up to a width.
func Pad(text string, width int) string {
	return text + strings.Repeat(" ", max(0, width-Visible(text)))
}

// Box draws a titled frame around lines.
func Box(title string, lines []string, width int) string {
	inner := max(width, Visible(title)+4)
	for _, l := range lines {
		inner = max(inner, Visible(l))
	}
	inner += 2
	out := []string{Dim("╭─") + " " + Bold(title) + " " + Dim(strings.Repeat("─", inner-Visible(title)-3)+"╮")}
	side := Dim("│")
	for _, l := range lines {
		out = append(out, side+" "+Pad(l, inner-2)+" "+side)
	}
	return strings.Join(append(out, Dim("╰"+strings.Repeat("─", inner)+"╯")), "\n")
}

// Table aligns the columns of rows.
func Table(rows [][]string) []string {
	var widths []int
	for _, row := range rows {
		for i, cell := range row {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], Visible(cell))
		}
	}
	out := make([]string, len(rows))
	for r, row := range rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			cells[i] = Pad(cell, widths[i])
		}
		out[r] = strings.TrimRight(strings.Join(cells, "  "), " ")
	}
	return out
}

// Bar is a horizontal bar; any value above zero shows at least one cell.
func Bar(value, top float64, width int, colour Paint) string {
	filled := 0
	if value > 0 {
		filled = max(1, min(width, int(math.Round(value/math.Max(top, 1e-9)*float64(width)))))
	}
	return colour(strings.Repeat("█", filled)) + Dim(strings.Repeat("░", width-filled))
}

// Sparkline draws values as small blocks.
func Sparkline(values []float64) string {
	blocks := []rune("▁▂▃▄▅▆▇█")
	top := 1.0
	for _, v := range values {
		top = math.Max(top, v)
	}
	var out strings.Builder
	for _, v := range values {
		out.WriteRune(blocks[min(7, int(v/top*7.999))])
	}
	return out.String()
}
