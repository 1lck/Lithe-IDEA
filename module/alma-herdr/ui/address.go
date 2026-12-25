package ui

import (
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// The words of a program's output that are the address of a page open it: an
// agent names the server it started as http://10.0.0.111:8788/ or my.local:8788.
// A plain domain with a port is none, as app.py:3 reads the same, nor is an
// address a server binds to, such as 0.0.0.0:8788.
var (
	webAddress  = regexp.MustCompile(`(?i)^https?://[^\s/?#]+\S*$`)
	hostAddress = regexp.MustCompile(`(?i)^(localhost|\d{1,3}(?:\.\d{1,3}){3}|\[[0-9a-f:.]+\]|(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+(?:local|lan|internal|home\.arpa|localhost)):(\d{1,5})((?:[/?#]\S*)?)$`)
)

// address is the page word opens, or "".
func address(word string) string {
	if word == "" || len(word) > 2048 {
		return ""
	}
	if webAddress.MatchString(word) {
		if u, err := url.Parse(word); err != nil || u.Host == "" {
			return ""
		}
		return word
	}
	m := hostAddress.FindStringSubmatch(word)
	if m == nil {
		return ""
	}
	switch host := m[1]; {
	case host[0] == '[':
		if net.ParseIP(host[1:len(host)-1]) == nil {
			return ""
		}
	case host[0] >= '0' && host[0] <= '9':
		if ip := net.ParseIP(host); ip == nil || ip.IsUnspecified() {
			return ""
		}
	}
	if port, _ := strconv.Atoi(m[2]); port < 1 || port > 65535 {
		return ""
	}
	return "http://" + word
}

// addressWord is where a line names a page.
type addressWord struct {
	from, to int
	url      string
}

// addressesIn are the words of line that are an address, without the brackets,
// quotes and full stops around them.
func addressesIn(line string) (found []addressWord) {
	if !strings.Contains(line, ":") {
		return nil
	}
	for i := 0; i < len(line); {
		end := strings.IndexAny(line[i:], " \t")
		if end < 0 {
			end = len(line) - i
		}
		from, to := i, i+end
		i = to + 1
		for from < to && strings.IndexByte("([{<\"'`", line[from]) >= 0 && !hostAddress.MatchString(line[from:to]) {
			from++
		}
	trim:
		for from < to {
			word := line[from:to]
			switch c := line[to-1]; {
			case strings.IndexByte(".,;:!?\"'`>", c) >= 0:
			case c == ')' && strings.Count(word, "(") < strings.Count(word, ")"):
			case c == ']' && strings.Count(word, "[") < strings.Count(word, "]"):
			case c == '}' && strings.Count(word, "{") < strings.Count(word, "}"):
			default:
				break trim
			}
			to--
		}
		if to-from < 6 || !strings.Contains(line[from:to], ":") {
			continue
		}
		if u := address(line[from:to]); u != "" {
			found = append(found, addressWord{from, to, u})
		}
	}
	return found
}
