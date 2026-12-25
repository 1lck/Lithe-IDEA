package transcript

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// AskOption is one selectable option in an ask_user_question tool call.
type AskOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// AskQuestion is one normalized question in an ask_user_question tool call.
type AskQuestion struct {
	Question    string      `json:"question"`
	Header      string      `json:"header,omitempty"`
	Options     []AskOption `json:"options,omitempty"`
	MultiSelect bool        `json:"multiSelect,omitempty"`
}

var (
	reAgyAnswer       = regexp.MustCompile(`^A(\d+):\s?([^\r\n]*)$`)
	reHTMLComment     = regexp.MustCompile(`(?s)<!--.*?-->`)
	reHTMLScriptStyle = regexp.MustCompile(`(?is)<(script|style)\b[^>]*>.*?</(?:script|style)>`)
	reHTMLForm        = regexp.MustCompile(`(?is)<form\b[^>]*>(.*?)(?:</form>|$)`)
	reHTMLFieldset    = regexp.MustCompile(`(?is)<fieldset\b[^>]*>(.*?)</fieldset>`)
	reHTMLLegend      = regexp.MustCompile(`(?is)<legend\b[^>]*>(.*?)</legend>`)
	reHTMLInput       = regexp.MustCompile(`(?is)<input\b([^>]*)>`)
	reHTMLLabel       = regexp.MustCompile(`(?is)<label\b([^>]*)>(.*?)</label>`)
	reHTMLSelect      = regexp.MustCompile(`(?is)<select\b([^>]*)>(.*?)</select>`)
	reHTMLOption      = regexp.MustCompile(`(?is)<option\b([^>]*)>(.*?)</option>`)
	reHTMLAnyTag      = regexp.MustCompile(`(?s)<[^>]+>`)
	reHTMLAttr        = regexp.MustCompile(`([a-zA-Z_:][a-zA-Z0-9_.:-]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+)))?`)
	rePiAskJSONHead   = regexp.MustCompile(`^(?:User answers:|No answer before the timeout; submitted the form's current values:|Ask interrupted by message\. Answers the user gave before it:)\s*`)
)

func decodeBasicHTML(s string) string {
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", `"`)
	s = strings.ReplaceAll(s, "&apos;", "'")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	return s
}

func stripHTMLTags(raw string) string {
	return collapseWhitespace(decodeBasicHTML(reHTMLAnyTag.ReplaceAllString(raw, " ")))
}

func parseHTMLAttrs(raw string) map[string]string {
	out := map[string]string{}
	for _, m := range reHTMLAttr.FindAllStringSubmatch(raw, -1) {
		k := strings.ToLower(m[1])
		v := firstNonEmpty(m[2], m[3], m[4])
		out[k] = decodeBasicHTML(v)
	}
	return out
}

// ParseAskQuestions extracts normalized questions from a tool input map
// (Claude AskUserQuestion, agy ask_question, pi/omp ask).
func ParseAskQuestions(input map[string]any) []AskQuestion {
	if input == nil {
		return nil
	}
	if html, ok := input["html"].(string); ok && strings.TrimSpace(html) != "" {
		return ParsePiAskHTML(html)
	}
	rawList := asSlice(input["questions"])
	if len(rawList) == 0 {
		if q := strField(input, "question"); strings.TrimSpace(q) != "" {
			rawList = []any{input}
		}
	}
	var out []AskQuestion
	for _, raw := range rawList {
		m := asMap(raw)
		if m == nil {
			continue
		}
		q := strings.TrimSpace(strField(m, "question"))
		if q == "" {
			continue
		}
		var opts []AskOption
		for _, o := range asSlice(m["options"]) {
			switch x := o.(type) {
			case string:
				if strings.TrimSpace(x) != "" {
					opts = append(opts, AskOption{Label: strings.TrimSpace(x)})
				}
			case map[string]any:
				lbl := strings.TrimSpace(firstNonEmpty(strField(x, "label"), strField(x, "value")))
				if lbl != "" {
					opts = append(opts, AskOption{
						Label:       lbl,
						Description: strings.TrimSpace(strField(x, "description")),
					})
				}
			}
		}
		multi := boolField(m, "multiSelect") || boolField(m, "multi") || boolField(m, "is_multi_select")
		out = append(out, AskQuestion{
			Question:    q,
			Header:      strings.TrimSpace(strField(m, "header")),
			Options:     opts,
			MultiSelect: multi,
		})
	}
	return out
}

// ParsePiAskHTML extracts normalized AskQuestions from omp's HTML form ask payload.
func ParsePiAskHTML(raw string) []AskQuestion {
	src := reHTMLComment.ReplaceAllString(raw, "")
	src = reHTMLScriptStyle.ReplaceAllString(src, "")
	if m := reHTMLForm.FindStringSubmatch(src); m != nil {
		src = m[1]
	}

	var out []AskQuestion
	fieldsets := reHTMLFieldset.FindAllStringSubmatch(src, -1)
	if len(fieldsets) == 0 {
		fieldsets = [][]string{{src, src}}
	}
	for _, fs := range fieldsets {
		body := fs[1]
		legend := ""
		if lm := reHTMLLegend.FindStringSubmatch(body); lm != nil {
			legend = stripHTMLTags(lm[1])
		}
		var radioOpts, checkOpts []AskOption
		for _, lm := range reHTMLLabel.FindAllStringSubmatch(body, -1) {
			if im := reHTMLInput.FindStringSubmatch(lm[2]); im != nil {
				attrs := parseHTMLAttrs(im[1])
				typ := strings.ToLower(attrs["type"])
				lbl := stripHTMLTags(lm[2])
				if lbl == "" {
					lbl = attrs["value"]
				}
				if lbl == "" {
					continue
				}
				switch typ {
				case "radio":
					radioOpts = append(radioOpts, AskOption{Label: lbl})
				case "checkbox":
					checkOpts = append(checkOpts, AskOption{Label: lbl})
				}
			}
		}
		if len(radioOpts) > 0 {
			q := firstNonEmpty(legend, radioOpts[0].Label)
			out = append(out, AskQuestion{Question: q, Options: radioOpts})
			continue
		}
		if len(checkOpts) > 0 {
			q := firstNonEmpty(legend, checkOpts[0].Label)
			out = append(out, AskQuestion{Question: q, Options: checkOpts, MultiSelect: true})
			continue
		}
		for _, sm := range reHTMLSelect.FindAllStringSubmatch(body, -1) {
			attrs := parseHTMLAttrs(sm[1])
			_, multi := attrs["multiple"]
			var opts []AskOption
			for _, om := range reHTMLOption.FindAllStringSubmatch(sm[2], -1) {
				lbl := stripHTMLTags(om[2])
				if lbl == "" {
					lbl = parseHTMLAttrs(om[1])["value"]
				}
				if lbl != "" {
					opts = append(opts, AskOption{Label: lbl})
				}
			}
			q := firstNonEmpty(legend, attrs["name"])
			if q != "" {
				out = append(out, AskQuestion{Question: q, Options: opts, MultiSelect: multi})
			}
		}
	}
	return out
}

func askQuestionsToInput(qs []AskQuestion) []any {
	out := make([]any, 0, len(qs))
	for _, q := range qs {
		opts := make([]any, 0, len(q.Options))
		for _, o := range q.Options {
			m := map[string]any{"label": o.Label}
			if o.Description != "" {
				m["description"] = o.Description
			}
			opts = append(opts, m)
		}
		m := map[string]any{
			"question":    q.Question,
			"options":     opts,
			"multiSelect": q.MultiSelect,
		}
		if q.Header != "" {
			m["header"] = q.Header
		}
		out = append(out, m)
	}
	return out
}

// FormatAgyAnswers converts agy's "A1: ..." lines into Claude-compatible
// answered question text.
func FormatAgyAnswers(result string, input map[string]any) string {
	qs := ParseAskQuestions(input)
	var pairs []string
	seen := false
	for _, line := range strings.Split(result, "\n") {
		line = strings.TrimSuffix(line, "\r")
		m := reAgyAnswer.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		seen = true
		idx, err := strconv.Atoi(m[1])
		if err != nil || idx < 1 || idx > len(qs) {
			continue
		}
		ans := strings.TrimSpace(m[2])
		if ans == "" || ans == "User Skipped" {
			continue
		}
		pairs = append(pairs, `"`+qs[idx-1].Question+`"="`+ans+`"`)
	}
	if !seen {
		return result
	}
	if len(pairs) == 0 {
		return "The user did not answer the questions."
	}
	return "Your questions have been answered: " + strings.Join(pairs, ", ") + ". You can now continue with these answers in mind."
}

// FormatPiAskAnswers normalizes pi/omp ask tool results into Claude-compatible
// answered question text.
func FormatPiAskAnswers(text string, details map[string]any, input map[string]any) string {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "Your questions have been answered:") ||
		strings.HasPrefix(trimmed, "The user answered:") ||
		strings.HasPrefix(trimmed, "The user did not answer") {
		return text
	}
	qs := ParseAskQuestions(input)
	matchQ := func(cand string, idx int) string {
		for _, q := range qs {
			if q.Question == cand && cand != "" {
				return q.Question
			}
		}
		if cand != "" {
			return cand
		}
		if idx >= 0 && idx < len(qs) {
			return qs[idx].Question
		}
		return ""
	}
	formatPairs := func(pairs []string) string {
		if len(pairs) == 0 {
			return "The user did not answer the questions."
		}
		return "Your questions have been answered: " + strings.Join(pairs, ", ") + ". You can now continue with these answers in mind."
	}

	if details != nil {
		if arr := asSlice(details["answers"]); len(arr) > 0 {
			var pairs []string
			for i, raw := range arr {
				m := asMap(raw)
				ans := strings.TrimSpace(strField(m, "answer"))
				if ans == "" {
					continue
				}
				if q := matchQ(strField(m, "question"), i); q != "" {
					pairs = append(pairs, `"`+q+`"="`+ans+`"`)
				}
			}
			if len(pairs) > 0 {
				return formatPairs(pairs)
			}
			return "The user did not answer the questions."
		}
		if ansMap := asMap(details["answers"]); ansMap != nil {
			var pairs []string
			for k, v := range ansMap {
				val := strings.TrimSpace(anyToString(v))
				if val == "" {
					continue
				}
				q := matchQ(k, -1)
				if q == k && len(qs) == 1 && len(ansMap) == 1 {
					q = qs[0].Question
				}
				pairs = append(pairs, `"`+q+`"="`+val+`"`)
			}
			if len(pairs) > 0 {
				return formatPairs(pairs)
			}
			if boolField(details, "timedOut") {
				return "The user did not answer the questions."
			}
		}
	}

	if strings.HasPrefix(trimmed, "The ask timed out before the user answered") {
		return "The user did not answer the questions."
	}
	if loc := rePiAskJSONHead.FindStringIndex(trimmed); loc != nil {
		body := strings.TrimSpace(trimmed[loc[1]:])
		if noteAt := strings.Index(body, "\nOption notes:"); noteAt >= 0 {
			body = strings.TrimSpace(body[:noteAt])
		}
		var data map[string]any
		if json.Unmarshal([]byte(body), &data) == nil && len(data) > 0 {
			var pairs []string
			for k, v := range data {
				val := strings.TrimSpace(anyToString(v))
				if val == "" {
					continue
				}
				q := matchQ(k, -1)
				if q == k && len(qs) == 1 && len(data) == 1 {
					q = qs[0].Question
				}
				pairs = append(pairs, `"`+q+`"="`+val+`"`)
			}
			return formatPairs(pairs)
		}
	}
	return text
}
