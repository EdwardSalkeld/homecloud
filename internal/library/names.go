package library

import (
	"fmt"
	"mime"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	maxNameBytes   = 255
	maxFolderBytes = 1024
	maxNoteBytes   = 4000
	maxTitleLength = 100
)

// cleanName checks a file name and puts it in the form most systems type, since
// macOS sends accents as separate characters.
func cleanName(name string) (string, error) {
	name = strings.TrimSpace(norm.NFC.String(name))
	switch {
	case name == "" || name == "." || name == "..":
		return "", invalid("The name can't be empty.")
	case !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl):
		return "", invalid("The name contains characters that aren't allowed.")
	case strings.Contains(name, "/"):
		return "", invalid("The name can't contain a slash.")
	case len(name) > maxNameBytes:
		return "", invalid("The name is too long.")
	}
	return name, nil
}

// cleanFolder accepts "a/b" with stray slashes. The empty string is the top.
func cleanFolder(folder string) (string, error) {
	var parts []string
	for part := range strings.SplitSeq(folder, "/") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		part, err := cleanName(part)
		if err != nil {
			return "", invalid("The folder name isn't valid.")
		}
		parts = append(parts, part)
	}
	cleaned := strings.Join(parts, "/")
	if len(cleaned) > maxFolderBytes {
		return "", invalid("The folder path is too long.")
	}
	return cleaned, nil
}

func cleanNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if !utf8.ValidString(note) || strings.ContainsRune(note, 0) {
		return "", invalid("The note contains characters that aren't allowed.")
	}
	if len(note) > maxNoteBytes {
		return "", invalid("The note is too long.")
	}
	return note, nil
}

// cleanTitle puts the title on one line.
func cleanTitle(title string) (string, error) {
	title = strings.Join(strings.Fields(title), " ")
	if !utf8.ValidString(title) || strings.ContainsFunc(title, unicode.IsControl) {
		return "", invalid("The title contains characters that aren't allowed.")
	}
	if utf8.RuneCountInString(title) > maxTitleLength {
		return "", invalid("The title is too long. It can have up to 100 characters.")
	}
	return title, nil
}

// cleanContentType falls back for a type the browser did not know or that
// could not be sent back as a header.
func cleanContentType(value string) string {
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil || !strings.Contains(mediaType, "/") || len(mediaType) > 200 {
		return "application/octet-stream"
	}
	return mediaType
}

// cleanModified keeps the milliseconds browsers give, so that times compare
// equal. Zero and nonsense dates count as not known.
func cleanModified(modified *time.Time) *time.Time {
	if modified == nil || modified.Unix() <= 0 || modified.Year() > 9999 {
		return nil
	}
	rounded := modified.UTC().Truncate(time.Millisecond)
	return &rounded
}

// numbered gives "report (2).pdf" for "report.pdf" and 2.
func numbered(name string, number int) string {
	extension := path.Ext(name)
	stem := strings.TrimSuffix(name, extension)
	if stem == "" {
		stem, extension = name, ""
	}
	suffix := fmt.Sprintf(" (%d)", number)
	for len(stem)+len(suffix)+len(extension) > maxNameBytes {
		if stem == "" {
			extension = ""
			stem = name
		}
		_, size := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-size]
	}
	return stem + suffix + extension
}
