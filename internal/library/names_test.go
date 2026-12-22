package library

import (
	"strings"
	"testing"
)

func TestCleanName(t *testing.T) {
	for input, want := range map[string]string{
		" report.pdf ": "report.pdf",
		"café":        "café",
		"..hidden":     "..hidden",
	} {
		if got, err := cleanName(input); err != nil || got != want {
			t.Errorf("cleanName(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"", "  ", ".", "..", "a/b", "a\nb", "a\x00b", "\xff", strings.Repeat("a", 256)} {
		if got, err := cleanName(input); err == nil {
			t.Errorf("cleanName(%q) = %q, want an error", input, got)
		}
	}
}

func TestCleanFolder(t *testing.T) {
	for input, want := range map[string]string{"": "", "/": "", "/a//b/": "a/b", " a / b ": "a/b"} {
		if got, err := cleanFolder(input); err != nil || got != want {
			t.Errorf("cleanFolder(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"a/../b", "a/b\nc", strings.Repeat("aaaaaaaaa/", 200)} {
		if got, err := cleanFolder(input); err == nil {
			t.Errorf("cleanFolder(%q) = %q, want an error", input, got)
		}
	}
}

func TestNumbered(t *testing.T) {
	for input, want := range map[string]string{
		"report.pdf": "report (2).pdf",
		"README":     "README (2)",
		".env":       ".env (2)",
	} {
		if got := numbered(input, 2); got != want {
			t.Errorf("numbered(%q) = %q, want %q", input, got, want)
		}
	}
	for _, long := range []string{strings.Repeat("é", 125) + ".jpeg", "a." + strings.Repeat("b", 253)} {
		if got := numbered(long, 12); len(got) > maxNameBytes || !strings.Contains(got, " (12)") {
			t.Errorf("numbered(%q) = %q", long, got)
		}
	}
}

func TestCleanContentType(t *testing.T) {
	for input, want := range map[string]string{
		"image/png":                "image/png",
		"text/plain;charset=utf-8": "text/plain",
		"":                         "application/octet-stream",
		"nonsense":                 "application/octet-stream",
		"text/plain\r\nX-Evil: 1":  "application/octet-stream",
	} {
		if got := cleanContentType(input); got != want {
			t.Errorf("cleanContentType(%q) = %q, want %q", input, got, want)
		}
	}
}
