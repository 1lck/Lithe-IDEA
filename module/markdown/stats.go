package main

import (
	"context"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

const (
	statsDebounceNormal      = 300 * time.Millisecond
	statsDebounceLarge       = 800 * time.Millisecond
	statsLargeDocBytes       = 2 << 20
	statsMaxFrontMatterLines = 256
	statsMaxFrontMatterBytes = 32 * 1024
	statsMaxLineBytes        = 64 * 1024
	statsCancelChunkBytes    = 64 * 1024
)

// docStats holds deterministic prose and structure counts matching Core's markdown.stats contract.
type docStats struct {
	ready           bool
	computing       bool
	seq             uint64
	rev             int
	hasRev          bool
	cjkChars        int
	englishWords    int
	chars           int
	charsWithSpaces int
	paragraphs      int
	lines           int
	codeLines       int
	readMins        int
}

type statsWorker struct {
	mu        sync.Mutex
	closed    bool
	timer     *time.Timer
	cancel    context.CancelFunc
	scheduled bool
	schedSeq  uint64
	schedRev  int
	schedHas  bool
	hasResult bool
	result    docStats
	onDone    func()
}

func (w *previewWindow) stopStats() {
	s := &w.statsJob
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.scheduled = false
	s.hasResult = false
	s.result = docStats{}
	s.mu.Unlock()
	w.stats.computing = false
}

func (w *previewWindow) closeStats() {
	s := &w.statsJob
	s.mu.Lock()
	s.closed = true
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.scheduled = false
	s.hasResult = false
	s.result = docStats{}
	s.mu.Unlock()
	w.stats.computing = false
}

func (w *previewWindow) pollStats() docStats {
	s := &w.statsJob
	s.mu.Lock()
	hasResult := s.hasResult
	res := s.result
	if hasResult {
		s.hasResult = false
	}
	s.mu.Unlock()

	if hasResult && !w.closed && w.loaded && res.seq == w.docSeq {
		curHas := w.sourceView != nil
		curRev := 0
		if curHas {
			curRev = w.sourceView.Revision()
		}
		if res.hasRev == curHas && (!curHas || res.rev == curRev) {
			w.stats = res
		}
	}
	return w.stats
}

func (w *previewWindow) scheduleStats(immediate bool) {
	if w.closed || !w.loaded {
		return
	}
	hasRev := w.sourceView != nil
	rev := 0
	var snap rope.Rope
	if hasRev {
		rev = w.sourceView.Revision()
		snap = w.sourceView.TextSnapshot()
	} else {
		snap = rope.FromString(w.rawSource)
	}
	seq := w.docSeq
	if w.stats.ready && w.stats.seq == seq && w.stats.hasRev == hasRev && (!hasRev || w.stats.rev == rev) {
		return
	}

	s := &w.statsJob
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if s.scheduled && s.schedSeq == seq && s.schedHas == hasRev && (!hasRev || s.schedRev == rev) {
		s.mu.Unlock()
		return
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.scheduled = true
	s.schedSeq = seq
	s.schedRev = rev
	s.schedHas = hasRev
	w.stats.computing = true

	delay := statsDebounceNormal
	if snap.Len() > statsLargeDocBytes {
		delay = statsDebounceLarge
	}
	if immediate {
		delay = 0
	} else if w.statsDebounce != nil {
		delay = w.statsDebounce(snap.Len())
	}

	runScan := func(ctx context.Context) {
		computed, ok := computeMarkdownStatsRope(ctx, snap)
		if !ok {
			return
		}
		computed.ready = true
		computed.computing = false
		computed.seq = seq
		computed.rev = rev
		computed.hasRev = hasRev

		s.mu.Lock()
		accepted := !s.closed && s.schedSeq == seq && s.schedHas == hasRev && (!hasRev || s.schedRev == rev)
		var notify func()
		if accepted {
			s.result = computed
			s.hasResult = true
			s.scheduled = false
			s.cancel = nil
			notify = s.onDone
		}
		s.mu.Unlock()
		if accepted {
			if w.wakes != nil {
				w.wakes.Invalidate()
			}
			if notify != nil {
				notify()
			}
		}
	}

	if delay <= 0 {
		ctx, cancel := context.WithCancel(context.Background())
		s.cancel = cancel
		s.mu.Unlock()
		go runScan(ctx)
		return
	}

	s.timer = time.AfterFunc(delay, func() {
		s.mu.Lock()
		if s.closed || !s.scheduled || s.schedSeq != seq || s.schedHas != hasRev || (hasRev && s.schedRev != rev) {
			s.mu.Unlock()
			return
		}
		s.timer = nil
		ctx, cancel := context.WithCancel(context.Background())
		s.cancel = cancel
		s.mu.Unlock()
		runScan(ctx)
	})
	s.mu.Unlock()
}

func computeMarkdownStatsString(source string) docStats {
	var sc mdStatsScanner
	sc.feedBytes([]byte(source))
	return sc.finish()
}

func computeMarkdownStatsRope(ctx context.Context, src rope.Rope) (docStats, bool) {
	var sc mdStatsScanner
	cancelled := false
	processed := 0
	src.Chunks(0, src.Len(), func(chunk string) bool {
		if ctx != nil && ctx.Err() != nil {
			cancelled = true
			return false
		}
		sc.feedString(chunk)
		processed += len(chunk)
		if processed >= statsCancelChunkBytes {
			processed = 0
			if ctx != nil && ctx.Err() != nil {
				cancelled = true
				return false
			}
		}
		return true
	})
	if cancelled || (ctx != nil && ctx.Err() != nil) {
		return docStats{}, false
	}
	return sc.finish(), true
}

// mdStatsScanner mirrors Rust Core's project::markdown_stats::MarkdownStatsScanner.
type mdStatsScanner struct {
	stats      docStats
	pending    []byte
	sawAnyByte bool
	started    bool

	fmState int // 0=none, 1=collecting, 2=done
	fmLines []string
	fmBytes int

	inFence      bool
	fenceMarker  byte
	fenceLen     int
	fenceQuotes  int
	inIndentCode bool
	inComment    bool

	paraActive     bool
	paraLines      int
	paraSetextable bool
}

func (s *mdStatsScanner) feedString(chunk string) {
	if len(chunk) == 0 {
		return
	}
	s.sawAnyByte = true
	start := 0
	for i := 0; i < len(chunk); i++ {
		if chunk[i] == '\n' {
			s.pending = append(s.pending, chunk[start:i]...)
			s.flushLine()
			start = i + 1
		}
	}
	if start < len(chunk) {
		s.pending = append(s.pending, chunk[start:]...)
		if len(s.pending) >= statsMaxLineBytes {
			s.flushOversized()
		}
	}
}

func (s *mdStatsScanner) feedBytes(b []byte) {
	if len(b) == 0 {
		return
	}
	s.sawAnyByte = true
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] == '\n' {
			s.pending = append(s.pending, b[start:i]...)
			s.flushLine()
			start = i + 1
		}
	}
	if start < len(b) {
		s.pending = append(s.pending, b[start:]...)
		if len(s.pending) >= statsMaxLineBytes {
			s.flushOversized()
		}
	}
}

func (s *mdStatsScanner) finish() docStats {
	if !s.sawAnyByte {
		return docStats{}
	}
	if len(s.pending) > 0 {
		s.flushLine()
	} else if s.stats.lines == 0 {
		s.stats.lines = 1
	}
	if s.fmState == 1 {
		s.fmState = 2
		for _, line := range s.fmLines {
			s.processBodyLine(line)
		}
		s.fmLines = nil
	}
	total := s.stats.cjkChars + s.stats.englishWords
	if total == 0 {
		s.stats.readMins = 0
	} else {
		s.stats.readMins = (total + 279) / 280
	}
	return s.stats
}

func (s *mdStatsScanner) flushLine() {
	if n := len(s.pending); n > 0 && s.pending[n-1] == '\r' {
		s.pending = s.pending[:n-1]
	}
	line := string(s.pending)
	s.pending = s.pending[:0]
	s.stats.lines++
	s.processRawLine(line)
}

func (s *mdStatsScanner) flushOversized() {
	limit := len(s.pending) - 4
	if limit <= 0 {
		return
	}
	for limit > 0 && (s.pending[limit]&0b1100_0000) == 0b1000_0000 {
		limit--
	}
	if limit == 0 {
		return
	}
	seg := string(s.pending[:limit])
	s.pending = append(s.pending[:0], s.pending[limit:]...)
	if s.fmState == 1 {
		s.fmState = 2
		for _, line := range s.fmLines {
			s.processBodyLine(line)
		}
		s.fmLines = nil
	}
	s.processBodyLine(seg)
}

func (s *mdStatsScanner) processRawLine(line string) {
	if !s.started {
		s.started = true
		line = strings.TrimPrefix(line, "\uFEFF")
		if strings.TrimRight(line, " \t") == "---" {
			s.fmState = 1
			s.fmLines = append(s.fmLines[:0], line)
			s.fmBytes = len(line)
			return
		}
		s.fmState = 2
	}
	if s.fmState == 1 {
		trimmed := strings.TrimRight(line, " \t")
		if trimmed == "---" || trimmed == "..." {
			s.fmState = 2
			s.fmLines = nil
			return
		}
		s.fmBytes += len(line) + 1
		s.fmLines = append(s.fmLines, line)
		if len(s.fmLines) <= statsMaxFrontMatterLines && s.fmBytes <= statsMaxFrontMatterBytes {
			return
		}
		s.fmState = 2
		for _, buffered := range s.fmLines {
			s.processBodyLine(buffered)
		}
		s.fmLines = nil
		return
	}
	s.processBodyLine(line)
}

func (s *mdStatsScanner) processBodyLine(raw string) {
	if s.inFence {
		s.stats.codeLines++
		if s.isClosingFence(raw) {
			s.inFence = false
		}
		return
	}
	if s.inComment {
		if pos := strings.Index(raw, "-->"); pos >= 0 {
			s.inComment = false
			rest := raw[pos+3:]
			if strings.TrimSpace(rest) != "" {
				s.processBodyLine(rest)
			}
		}
		return
	}
	if strings.TrimSpace(raw) == "" {
		s.paraActive, s.paraLines, s.paraSetextable = false, 0, false
		s.inIndentCode = false
		return
	}
	if !s.paraActive && (s.inIndentCode || hasCodeIndent(raw)) {
		if hasCodeIndent(raw) {
			s.inIndentCode = true
			s.stats.codeLines++
			return
		}
		s.inIndentCode = false
	}
	if marker, length, quotes, ok := parseStatsOpeningFence(raw); ok {
		s.inFence, s.fenceMarker, s.fenceLen, s.fenceQuotes = true, marker, length, quotes
		s.paraActive, s.paraLines, s.paraSetextable = false, 0, false
		s.inIndentCode = false
		s.stats.codeLines++
		return
	}
	if s.paraActive && s.paraSetextable && isSetextUnderline(raw) {
		if s.paraLines == 1 && s.stats.paragraphs > 0 {
			s.stats.paragraphs--
		}
		s.paraActive, s.paraLines, s.paraSetextable = false, 0, false
		return
	}
	afterQuotes, quoteDepth := stripBlockquotePrefixes(raw)
	if strings.TrimSpace(afterQuotes) == "" {
		s.paraActive, s.paraLines, s.paraSetextable = false, 0, false
		return
	}
	if !s.paraActive && quoteDepth == 0 && isLinkRefDef(afterQuotes) {
		return
	}
	if isThematicBreak(afterQuotes) {
		s.paraActive, s.paraLines, s.paraSetextable = false, 0, false
		return
	}
	if heading, ok := stripATXHeading(afterQuotes); ok {
		s.paraActive, s.paraLines, s.paraSetextable = false, 0, false
		plain := s.stripInlineMarkup(heading)
		s.accumulateProse(plain)
		return
	}
	content, isList := stripStatsListMarker(afterQuotes)
	if isList {
		s.paraActive, s.paraLines, s.paraSetextable = false, 0, false
	}
	plain := s.stripInlineMarkup(content)
	hasProse := false
	for _, r := range plain {
		if !unicode.IsSpace(r) {
			hasProse = true
			break
		}
	}
	if hasProse {
		if !s.paraActive {
			s.stats.paragraphs++
			s.paraActive = true
			s.paraLines = 1
			s.paraSetextable = quoteDepth == 0 && !isList
		} else {
			s.paraLines++
		}
		s.accumulateProse(plain)
	}
}

func (s *mdStatsScanner) isClosingFence(raw string) bool {
	after, depth := stripBlockquotePrefixes(raw)
	if depth < s.fenceQuotes {
		return false
	}
	rest := trimUpToThreeSpaces(after)
	if len(rest) == 0 || rest[0] != s.fenceMarker {
		return false
	}
	run := countRun(rest, 0, s.fenceMarker)
	return run >= s.fenceLen && strings.TrimSpace(rest[run:]) == ""
}

func (s *mdStatsScanner) stripInlineMarkup(input string) string {
	var out strings.Builder
	out.Grow(len(input))
	i := 0
	for i < len(input) {
		if strings.HasPrefix(input[i:], "<!--") {
			if rel := strings.Index(input[i+4:], "-->"); rel >= 0 {
				i += 4 + rel + 3
				continue
			}
			s.inComment = true
			break
		}
		if input[i] == '\\' && i+1 < len(input) && isASCIIPunct(input[i+1]) {
			out.WriteByte(input[i+1])
			i += 2
			continue
		}
		if input[i] == '`' {
			run := countRun(input, i, '`')
			if closeIdx := findMatchingBackticks(input, i+run, run); closeIdx >= 0 {
				after := closeIdx + run
				outStr := out.String()
				endsSpace := len(outStr) > 0 && outStr[len(outStr)-1] == ' '
				nextSpace := after < len(input) && input[after] == ' '
				if endsSpace && nextSpace {
					i = after + 1
				} else {
					if !endsSpace && len(outStr) > 0 && !nextSpace {
						out.WriteByte(' ')
					}
					i = after
				}
				continue
			}
			for k := 0; k < run; k++ {
				out.WriteByte('`')
			}
			i += run
			continue
		}
		if input[i] == '!' && i+1 < len(input) && input[i+1] == '[' {
			if label, next, ok := parseBracketedLink(input, i+1); ok {
				out.WriteString(s.stripInlineMarkup(label))
				i = next
				continue
			}
		}
		if input[i] == '[' {
			if label, next, ok := parseBracketedLink(input, i); ok {
				out.WriteString(s.stripInlineMarkup(label))
				i = next
				continue
			}
		}
		if input[i] == '<' {
			if next, ok := skipAngleConstruct(input, i); ok {
				i = next
				continue
			}
		}
		if (input[i] == '=' || input[i] == '~') && i+1 < len(input) && input[i+1] == input[i] {
			i += countRun(input, i, input[i])
			continue
		}
		if input[i] == '*' {
			i++
			continue
		}
		if input[i] == '_' {
			outStr := out.String()
			prevRune, _ := utf8.DecodeLastRuneInString(outStr)
			nextRune, _ := utf8.DecodeRuneInString(input[i+1:])
			if len(outStr) > 0 && isAlphaNum(prevRune) && i+1 < len(input) && isAlphaNum(nextRune) {
				out.WriteByte('_')
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(input[i:])
		out.WriteRune(r)
		i += size
	}
	return out.String()
}

func (s *mdStatsScanner) accumulateProse(plain string) {
	trimmed := strings.TrimSpace(plain)
	if trimmed == "" {
		return
	}
	runes := []rune(trimmed)
	inWord := false
	for idx, r := range runes {
		if unicode.IsSpace(r) {
			s.stats.charsWithSpaces++
			inWord = false
			continue
		}
		s.stats.chars++
		s.stats.charsWithSpaces++
		if isCJKIdeograph(r) {
			s.stats.cjkChars++
			inWord = false
			continue
		}
		if isKanaOrHangul(r) {
			inWord = false
			continue
		}
		if isAlphaNum(r) {
			if !inWord {
				s.stats.englishWords++
				inWord = true
			}
			continue
		}
		if inWord && (r == '\'' || r == '\u2019' || r == '-' || r == '_' || r == '.') {
			if idx+1 < len(runes) {
				next := runes[idx+1]
				if isAlphaNum(next) && !isCJKIdeograph(next) && !isKanaOrHangul(next) {
					continue
				}
			}
		}
		inWord = false
	}
}

func hasCodeIndent(line string) bool {
	cols := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ':
			cols++
		case '\t':
			cols += 4
		default:
			return false
		}
		if cols >= 4 {
			return true
		}
	}
	return false
}

func trimUpToThreeSpaces(s string) string {
	n := 0
	for n < len(s) && n < 3 && s[n] == ' ' {
		n++
	}
	return s[n:]
}

func stripBlockquotePrefixes(s string) (string, int) {
	depth := 0
	for {
		rest := trimUpToThreeSpaces(s)
		if strings.HasPrefix(rest, ">") {
			depth++
			s = strings.TrimPrefix(rest[1:], " ")
			continue
		}
		return s, depth
	}
}

func parseStatsOpeningFence(raw string) (byte, int, int, bool) {
	after, depth := stripBlockquotePrefixes(raw)
	rest := trimUpToThreeSpaces(after)
	if len(rest) < 3 || (rest[0] != '`' && rest[0] != '~') {
		return 0, 0, 0, false
	}
	marker := rest[0]
	run := countRun(rest, 0, marker)
	if run < 3 {
		return 0, 0, 0, false
	}
	if marker == '`' && strings.IndexByte(rest[run:], '`') >= 0 {
		return 0, 0, 0, false
	}
	return marker, run, depth, true
}

func isSetextUnderline(raw string) bool {
	rest := strings.TrimRight(trimUpToThreeSpaces(raw), " \t")
	if len(rest) == 0 || (rest[0] != '=' && rest[0] != '-') {
		return false
	}
	for i := 1; i < len(rest); i++ {
		if rest[i] != rest[0] {
			return false
		}
	}
	return true
}

func isThematicBreak(line string) bool {
	rest := trimUpToThreeSpaces(line)
	var marker byte
	count := 0
	for i := 0; i < len(rest); i++ {
		b := rest[i]
		if b == ' ' || b == '\t' {
			continue
		}
		if b == '-' || b == '*' || b == '_' {
			if marker == 0 {
				marker = b
			} else if marker != b {
				return false
			}
			count++
			continue
		}
		return false
	}
	return count >= 3
}

func isLinkRefDef(line string) bool {
	rest := trimUpToThreeSpaces(line)
	if !strings.HasPrefix(rest, "[") {
		return false
	}
	closeIdx := strings.Index(rest[1:], "]:")
	if closeIdx < 0 {
		return false
	}
	label := strings.TrimSpace(rest[1 : 1+closeIdx])
	if label == "" || strings.ContainsAny(label, "[]") {
		return false
	}
	return strings.TrimSpace(rest[1+closeIdx+2:]) != ""
}

func stripATXHeading(line string) (string, bool) {
	rest := trimUpToThreeSpaces(line)
	if len(rest) == 0 || rest[0] != '#' {
		return "", false
	}
	hashes := countRun(rest, 0, '#')
	if hashes == 0 || hashes > 6 {
		return "", false
	}
	after := rest[hashes:]
	if len(after) > 0 && after[0] != ' ' && after[0] != '\t' {
		return "", false
	}
	title := strings.TrimSpace(after)
	without := strings.TrimRight(title, "#")
	if len(without) < len(title) && (len(without) == 0 || without[len(without)-1] == ' ' || without[len(without)-1] == '\t') {
		title = strings.TrimRight(without, " \t")
	}
	return title, true
}

func stripStatsListMarker(line string) (string, bool) {
	rest := strings.TrimLeft(line, " \t")
	var after string
	if len(rest) >= 2 && (rest[0] == '-' || rest[0] == '*' || rest[0] == '+') && (rest[1] == ' ' || rest[1] == '\t') {
		after = rest[2:]
	} else {
		digits := 0
		for digits < len(rest) && digits < 9 && rest[digits] >= '0' && rest[digits] <= '9' {
			digits++
		}
		if digits > 0 && digits+1 < len(rest) && (rest[digits] == '.' || rest[digits] == ')') && (rest[digits+1] == ' ' || rest[digits+1] == '\t') {
			after = rest[digits+2:]
		} else {
			return line, false
		}
	}
	trimmed := strings.TrimLeft(after, " \t")
	for _, prefix := range []string{"[ ] ", "[x] ", "[X] "} {
		if strings.HasPrefix(trimmed, prefix) {
			return trimmed[len(prefix):], true
		}
	}
	return trimmed, true
}

func countRun(s string, start int, target byte) int {
	n := 0
	for start+n < len(s) && s[start+n] == target {
		n++
	}
	return n
}

func findMatchingBackticks(s string, i, expected int) int {
	for i < len(s) {
		if s[i] == '`' {
			run := countRun(s, i, '`')
			if run == expected {
				return i
			}
			i += run
			continue
		}
		i++
	}
	return -1
}

func parseBracketedLink(input string, open int) (string, int, bool) {
	depth := 0
	closeIdx := -1
	for i := open + 1; i < len(input); {
		switch input[i] {
		case '\\':
			i += 2
		case '[':
			depth++
			i++
		case ']':
			if depth == 0 {
				closeIdx = i
				i = len(input)
			} else {
				depth--
				i++
			}
		default:
			i++
		}
	}
	if closeIdx < 0 || closeIdx+1 >= len(input) {
		return "", 0, false
	}
	label := input[open+1 : closeIdx]
	after := closeIdx + 1
	switch input[after] {
	case '(':
		paren := 0
		for j := after + 1; j < len(input); {
			switch input[j] {
			case '\\':
				j += 2
			case '(':
				paren++
				j++
			case ')':
				if paren == 0 {
					return label, j + 1, true
				}
				paren--
				j++
			default:
				j++
			}
		}
	case '[':
		for j := after + 1; j < len(input); {
			switch input[j] {
			case '\\':
				j += 2
			case ']':
				return label, j + 1, true
			default:
				j++
			}
		}
	}
	return "", 0, false
}

func skipAngleConstruct(input string, start int) (int, bool) {
	closeRel := strings.IndexByte(input[start+1:], '>')
	if closeRel <= 0 {
		return 0, false
	}
	inner := input[start+1 : start+1+closeRel]
	hasSpace := strings.IndexFunc(inner, unicode.IsSpace) >= 0
	isAutolink := !hasSpace && (strings.Contains(inner, "://") || strings.HasPrefix(inner, "mailto:") || (strings.Contains(inner, "@") && strings.Contains(inner, ".")))
	isHTML := false
	if inner[0] == '/' {
		isHTML = len(inner) > 1 && isASCIIAlpha(inner[1])
	} else if isASCIIAlpha(inner[0]) {
		fields := strings.Fields(inner)
		if len(fields) > 0 {
			name := strings.TrimRight(fields[0], "/")
			ok := len(name) > 0
			for i := 0; i < len(name) && ok; i++ {
				c := name[i]
				ok = isASCIIAlpha(c) || (c >= '0' && c <= '9') || c == '-'
			}
			isHTML = ok
		}
	}
	if isAutolink || isHTML {
		return start + 1 + closeRel + 1, true
	}
	return 0, false
}

func isASCIIPunct(b byte) bool {
	return (b >= '!' && b <= '/') || (b >= ':' && b <= '@') || (b >= '[' && b <= '`') || (b >= '{' && b <= '~')
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isAlphaNum(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isCJKIdeograph(r rune) bool {
	return (r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0x20000 && r <= 0x2CEAF) ||
		(r >= 0x2CEB0 && r <= 0x2EBEF) ||
		(r >= 0x2F800 && r <= 0x2FA1F) ||
		(r >= 0x30000 && r <= 0x323AF)
}

func isKanaOrHangul(r rune) bool {
	return (r >= 0x3040 && r <= 0x30FF) ||
		(r >= 0x31F0 && r <= 0x31FF) ||
		(r >= 0xAC00 && r <= 0xD7AF) ||
		(r >= 0x1100 && r <= 0x11FF)
}
