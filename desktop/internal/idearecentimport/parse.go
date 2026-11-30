package idearecentimport

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrDocument says a file is not the recentProjects.xml IDEA writes.
var ErrDocument = errors.New("the recent projects file is not a readable IDEA document")

// maxDepth bounds the element nesting, like the keymap import's XML reader.
const maxDepth = 16

// parseRecentProjects extracts the entries of one recentProjects.xml: the map under
// RecentProjectsManager's additionalInfo option, keyed by project path. home expands the
// $USER_HOME$ path macro. Entries with an unknown macro or no usable timestamp are
// counted in skipped. The returned entries keep the file's order; the caller sorts them.
// Unknown elements (other components, frame geometry, color info) are skipped whole, so
// newer IDEA versions that add fields stay readable.
func parseRecentProjects(data []byte, home string) (entries []Recent, skipped int, err error) {
	reader := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	var stack []string
	skipping := 0
	seenRoot := false
	inEntry := false
	var key string
	var activation, opened int64
	var haveActivation, haveOpened bool
	for {
		token, err := reader.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, 0, ErrDocument
		}
		switch tag := token.(type) {
		case xml.StartElement:
			if tag.Name.Space != "" || len(stack) >= maxDepth {
				return nil, 0, ErrDocument
			}
			attrs, err := xmlAttributes(tag)
			if err != nil {
				return nil, 0, err
			}
			name := tag.Name.Local
			if skipping > 0 {
				skipping++
				stack = append(stack, name)
				continue
			}
			switch len(stack) {
			case 0:
				if name != "application" || seenRoot {
					return nil, 0, ErrDocument
				}
				seenRoot = true
			case 1:
				if name != "component" || attrs["name"] != "RecentProjectsManager" {
					skipping = 1
				}
			case 2:
				if name != "option" || attrs["name"] != "additionalInfo" {
					skipping = 1
				}
			case 3:
				if name != "map" {
					skipping = 1
				}
			case 4:
				if name != "entry" {
					skipping = 1
					break
				}
				key = attrs["key"]
				activation, opened = 0, 0
				haveActivation, haveOpened = false, false
				inEntry = true
			case 5:
				if name != "value" {
					skipping = 1
				}
			case 6:
				if name != "RecentProjectMetaInfo" {
					skipping = 1
				}
			case 7:
				if name != "option" {
					skipping = 1
					break
				}
				switch attrs["name"] {
				case "activationTimestamp":
					activation, haveActivation = timestamp(attrs["value"])
				case "projectOpenTimestamp":
					opened, haveOpened = timestamp(attrs["value"])
				default:
					skipping = 1
				}
			default:
				skipping = 1
			}
			stack = append(stack, name)
		case xml.EndElement:
			if len(stack) == 0 || stack[len(stack)-1] != tag.Name.Local {
				return nil, 0, ErrDocument
			}
			stack = stack[:len(stack)-1]
			if skipping > 0 {
				skipping--
				continue
			}
			if inEntry && len(stack) == 4 {
				inEntry = false
				entry, ok := recentEntry(key, home, activation, opened, haveActivation, haveOpened)
				if ok {
					entries = append(entries, entry)
				} else {
					skipped++
				}
			}
		case xml.Directive:
			return nil, 0, ErrDocument // No DTD or external/internal entity declarations.
		case xml.ProcInst:
			if tag.Target != "xml" || seenRoot || len(stack) != 0 {
				return nil, 0, ErrDocument
			}
		case xml.CharData:
			if skipping == 0 && strings.TrimSpace(string(tag)) != "" {
				return nil, 0, ErrDocument
			}
		}
	}
	if !seenRoot || len(stack) != 0 {
		return nil, 0, ErrDocument
	}
	return entries, skipped, nil
}

// xmlAttributes reads one element's attributes, rejecting namespaces and duplicates the
// way the keymap import does.
func xmlAttributes(tag xml.StartElement) (map[string]string, error) {
	values := make(map[string]string, len(tag.Attr))
	for _, attr := range tag.Attr {
		if attr.Name.Space != "" {
			return nil, ErrDocument
		}
		if _, duplicate := values[attr.Name.Local]; duplicate {
			return nil, ErrDocument
		}
		values[attr.Name.Local] = attr.Value
	}
	return values, nil
}

// timestamp reads one Unix-millisecond option value; a missing or negative value is not
// a usable time.
func timestamp(value string) (int64, bool) {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// recentEntry builds one importable entry. The activation time is when IDEA last focused
// the project; the open time is the fallback for versions that only stored that.
func recentEntry(key, home string, activation, opened int64, haveActivation, haveOpened bool) (Recent, bool) {
	path, ok := expandPath(key, home)
	if !ok {
		return Recent{}, false
	}
	if haveActivation {
		return Recent{Path: path, OpenedAt: activation}, true
	}
	if haveOpened {
		return Recent{Path: path, OpenedAt: opened}, true
	}
	return Recent{}, false
}

// expandPath resolves the $USER_HOME$ macro IDEA stores for paths under the user's home.
// Other macros (custom path.macros.xml definitions, $APPLICATION_HOME_DIR$) are not
// resolved: guessing them could import a wrong directory, so those entries are skipped.
func expandPath(key, home string) (string, bool) {
	if rest, ok := strings.CutPrefix(key, "$USER_HOME$"); ok {
		if home == "" {
			return "", false
		}
		return filepath.Join(home, rest), true
	}
	if strings.Contains(key, "$") || !filepath.IsAbs(key) {
		return "", false
	}
	return filepath.Clean(key), true
}
