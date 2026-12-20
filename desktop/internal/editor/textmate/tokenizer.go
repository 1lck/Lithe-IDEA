package textmate

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/textmate/internal/regexp2"
)

// ScopeStack is the scopes a token is in, outermost first, as a persistent list: each stack
// is its parent with one more scope. A grammar interns the stacks it makes, so most equal
// stacks are the same pointer and have the same ID.
type ScopeStack struct {
	parent *ScopeStack
	scope  string
	// id numbers the interned stacks of one grammar from 1; 0 is a stack not interned.
	id    uint32
	depth int
}

// Parent is the stack without its innermost scope, nil for the grammar's root scope.
func (s *ScopeStack) Parent() *ScopeStack { return s.parent }

// Scope is the innermost scope.
func (s *ScopeStack) Scope() string { return s.scope }

// Depth is the number of scopes.
func (s *ScopeStack) Depth() int { return s.depth }

// ID is a number for the stack, unique within its grammar, or 0 when the grammar did not
// intern it. Callers key per-stack caches by it.
func (s *ScopeStack) ID() uint32 { return s.id }

// Scopes are the scopes, outermost first.
func (s *ScopeStack) Scopes() []string {
	scopes := make([]string, s.depth)
	for at := s; at != nil; at = at.parent {
		scopes[at.depth-1] = at.scope
	}
	return scopes
}

// String is the scopes separated by spaces.
func (s *ScopeStack) String() string { return strings.Join(s.Scopes(), " ") }

// Equal says the two stacks have the same scopes.
func (s *ScopeStack) Equal(other *ScopeStack) bool {
	for a, b := s, other; ; a, b = a.parent, b.parent {
		if a == b {
			return true
		}
		if a == nil || b == nil || a.depth != b.depth || a.scope != b.scope {
			return false
		}
	}
}

type scopeKey struct {
	parent *ScopeStack
	scope  string
}

// maxInternedScopes bounds a grammar's interned stacks; stacks made past it are not interned.
const maxInternedScopes = 1 << 17

// ScopeCount is one more than the largest ID of a stack the grammar has interned so far.
func (g *Grammar) ScopeCount() uint32 {
	g.scopesMu.Lock()
	defer g.scopesMu.Unlock()
	return uint32(len(g.scopes)) + 2
}

// pushScopes returns base with the space-separated scopes of path added.
func (g *Grammar) pushScopes(base *ScopeStack, path string) *ScopeStack {
	if path == "" {
		return base
	}
	if !strings.Contains(path, " ") {
		return g.pushScope(base, path)
	}
	for _, scope := range strings.Fields(path) {
		base = g.pushScope(base, scope)
	}
	return base
}

func (g *Grammar) pushScope(base *ScopeStack, scope string) *ScopeStack {
	key := scopeKey{parent: base, scope: scope}
	g.scopesMu.Lock()
	defer g.scopesMu.Unlock()
	if s, ok := g.scopes[key]; ok {
		return s
	}
	s := &ScopeStack{parent: base, scope: scope, depth: base.depth + 1}
	if len(g.scopes) < maxInternedScopes {
		// The root stack has ID 1.
		s.id = uint32(len(g.scopes)) + 2
		g.scopes[key] = s
	}
	return s
}

// StateStack is the tokenizer's state at the end of a line: the rules open there, innermost
// first. It is persistent; tokenizing a line never changes the state it starts from.
type StateStack struct {
	parent *StateStack
	rule   int
	// endRule is the end or while pattern with the begin match's back-references resolved,
	// when hasEndRule is set.
	endRule    string
	hasEndRule bool
	// names are the scopes of the rule's begin match; content adds its contentName.
	names, content *ScopeStack
	// beginCapturedEOL says the rule's begin match ran to the end of its line.
	beginCapturedEOL bool
	// enter and anchor are where on the line the rule was entered and where its begin match
	// ended, valid only while stamp is the stamp of the line being tokenized.
	enter, anchor int
	stamp         uint64
	depth         int
}

// Depth is the number of open rules, the grammar's root included.
func (s *StateStack) Depth() int { return s.depth }

// Scopes are the scopes a line that starts in this state starts in.
func (s *StateStack) Scopes() *ScopeStack { return s.content }

// Equal says a line starting in either state is tokenized the same, which lets incremental
// tokenizing stop once a line ends in the state it ended in before.
func (s *StateStack) Equal(other *StateStack) bool {
	if s == other {
		return true
	}
	if s == nil || other == nil || s.beginCapturedEOL != other.beginCapturedEOL || !s.content.Equal(other.content) {
		return false
	}
	for a, b := s, other; ; a, b = a.parent, b.parent {
		if a == b {
			return true
		}
		if a == nil || b == nil || a.depth != b.depth || a.rule != b.rule ||
			a.hasEndRule != b.hasEndRule || a.endRule != b.endRule {
			return false
		}
	}
}

func (s *StateStack) enterAt(stamp uint64) int {
	if s.stamp == stamp {
		return s.enter
	}
	return -1
}

func (s *StateStack) anchorAt(stamp uint64) int {
	if s.stamp == stamp {
		return s.anchor
	}
	return -1
}

// Only open frames at the line boundary need persistent storage. Never reuse
// frames during a line: nested captures can still reference a popped parent.
func (t *Tokenizer) push(s *StateStack, rule, enter, anchor int, capturedEOL bool, names, content *ScopeStack) *StateStack {
	var frame *StateStack
	if t.used < len(t.frames) {
		frame = &t.frames[t.used]
		t.used++
	} else {
		frame = new(StateStack)
	}
	*frame = StateStack{
		parent: s, rule: rule, names: names, content: content, beginCapturedEOL: capturedEOL,
		enter: enter, anchor: anchor, stamp: t.stamp, depth: s.depth + 1,
	}
	return frame
}

// Freeze just the new prefix. Previous checkpoints already own immutable tails.
func (t *Tokenizer) freeze(end *StateStack) *StateStack {
	var head *StateStack
	tail := &head
	for end != nil && end.stamp == t.stamp {
		// Shallow, repeated continuation states (comments, fenced blocks) often
		// share the exact same immutable parent. Never retain a scratch link,
		// a deep chain, or an arbitrarily large resolved end expression here.
		if end.depth <= 4 && len(end.endRule) <= 128 && end.parent != nil && end.parent.stamp != t.stamp {
			slot := &t.shallow[uint(end.rule)%uint(len(t.shallow))]
			if old := *slot; old != nil && old.parent == end.parent && old.rule == end.rule &&
				old.names == end.names && old.content == end.content && old.beginCapturedEOL == end.beginCapturedEOL &&
				old.hasEndRule == end.hasEndRule && old.endRule == end.endRule {
				end = old
			} else {
				frame := *end
				*slot = &frame
				end = &frame
			}
			break
		}
		frame := *end
		*tail = &frame
		tail = &frame.parent
		end = end.parent
	}
	*tail = end
	clear(t.frames[:t.used])
	t.used = 0
	return head
}

func (s *StateStack) withContent(content *ScopeStack) *StateStack {
	if s.content == content {
		return s
	}
	copied := *s
	copied.content = content
	return &copied
}

// safePop is the parent, or s itself at the root.
func (s *StateStack) safePop() *StateStack {
	if s.parent != nil {
		return s.parent
	}
	return s
}

// hasSameRuleAs says a rule entered where other was is already open as other's rule.
func (s *StateStack) hasSameRuleAs(other *StateStack, stamp uint64) bool {
	for at := s; at != nil && at.enterAt(stamp) == other.enterAt(stamp); at = at.parent {
		if at.rule == other.rule {
			return true
		}
	}
	return false
}

// Initial is the state the first line of a document starts in.
func (g *Grammar) Initial() *StateStack { return g.initial }

// Token is one token of a line: where it starts, in bytes, and the scopes it is in. A token
// runs to the next token's start or the end of the line.
type Token struct {
	Start  int
	Scopes *ScopeStack
}

// stamps number lines and texts as they are tokenized, across tokenizers.
var stamps atomic.Uint64

// span is where a match or a capture group is, in runes.
type span struct{ start, end int }

// text is a line as it is searched: its runes with "\n" appended, or a prefix of them when
// a capture is tokenized again.
type text struct {
	runes []rune
	stamp uint64
}

// cached is the last search of one compiled pattern: the groups it found, as
// regexp2.FindRunesSpans reports them, or none when spans is empty. The slice keeps its
// capacity from search to search.
type cached struct {
	owner uint64
	stamp uint64
	from  int
	// before bounds the proven no-match range; a wider search must run again.
	before int
	spans  []int
}

// Tokenizer tokenizes lines with one grammar. It keeps the search results of the line it is
// on, so it is not safe for concurrent use; each goroutine needs its own.
type Tokenizer struct {
	g           *Grammar
	ctx         context.Context
	deadline    time.Time
	interrupted bool
	// stamp is the stamp of the line being tokenized.
	stamp   uint64
	runes   []rune
	offsets []int
	cache   []cached
	frames  [32]StateStack
	shallow [16]*StateStack
	used    int
	tokens  []rawToken
	lastEnd int
	// groups holds the group spans of every match of the line; search returns slices of it,
	// which stay valid until the next line.
	groups []span
	// line is the text of the line, kept here so that it is not allocated per line.
	line text
	mask regexp2.LiteralMask

	// injectedAt is the scope stack injected was computed for: whether each of the grammar's
	// injections applies there.
	injectedAt *ScopeStack
	injected   []bool
	// ruleMatch and injectionMatch hold the groups of the current rule's best match and the
	// injections' while both are searched, since a later search may reuse the cache slot a
	// match is in.
	ruleMatch, injectionMatch []int
}

// rawToken is a token with its start in runes.
type rawToken struct {
	start  int
	scopes *ScopeStack
}

// NewTokenizer returns a tokenizer for g.
func (g *Grammar) NewTokenizer() *Tokenizer { return &Tokenizer{g: g} }

// Grammar is the tokenizer's grammar.
func (t *Tokenizer) Grammar() *Grammar { return t.g }

// TokenizeLine tokenizes one line, given without its line break, that starts in state prev,
// and appends its tokens to dst. A nil prev is the start of the document. It returns the
// tokens and the state the line ends in. With a positive limit, tokenizing stops once it has
// taken that long; stopped is then set, the tokens cover the line only up to where it
// stopped, and the state is not one a following line may start in.
func (t *Tokenizer) TokenizeLine(dst []Token, line []byte, prev *StateStack, limit time.Duration) (tokens []Token, end *StateStack, stopped bool) {
	return t.TokenizeLineContext(context.Background(), dst, line, prev, limit)
}

// TokenizeLineContext cancels obsolete snapshots inside individual matcher searches and
// shares the line deadline with capture retokenization.
func (t *Tokenizer) TokenizeLineContext(ctx context.Context, dst []Token, line []byte, prev *StateStack, limit time.Duration) (tokens []Token, end *StateStack, stopped bool) {
	t.ctx, t.deadline, t.interrupted = ctx, time.Time{}, false
	if limit > 0 {
		t.deadline = time.Now().Add(limit)
	}
	defer func() { t.ctx = nil }()
	first := prev == nil
	if first {
		prev = t.g.initial
	}
	t.stamp = stamps.Add(1)
	t.runes, t.offsets = t.runes[:0], t.offsets[:0]
	var mask regexp2.LiteralMask
	var prevRune rune
	for offset := 0; offset < len(line); {
		r, size := rune(line[offset]), 1
		if r >= utf8.RuneSelf {
			r, size = utf8.DecodeRune(line[offset:])
		}
		mask.Add(prevRune, r, offset != 0)
		prevRune = r
		t.runes = append(t.runes, r)
		t.offsets = append(t.offsets, offset)
		offset += size
	}
	t.runes = append(t.runes, '\n')
	t.offsets = append(t.offsets, len(line))
	t.tokens, t.lastEnd = t.tokens[:0], 0
	t.groups = t.groups[:0]

	mask.Add(prevRune, '\n', len(line) != 0)
	t.mask = mask
	t.line = text{runes: t.runes, stamp: t.stamp}
	end, stopped = t.tokenizeText(&t.line, first, 0, prev, true, t.deadline)
	stopped = stopped || t.interrupted

	length := len(t.runes)
	if n := len(t.tokens); n > 0 && t.tokens[n-1].start == length-1 {
		// The token of the "\n" alone.
		t.tokens = t.tokens[:n-1]
	}
	if len(t.tokens) == 0 {
		t.lastEnd = -1
		t.produce(end.content, length)
		t.tokens[len(t.tokens)-1].start = 0
	}
	for _, token := range t.tokens {
		dst = append(dst, Token{Start: t.offsets[token.start], Scopes: token.scopes})
	}
	return dst, t.freeze(end), stopped
}

// produce ends the current token at end, in scopes.
func (t *Tokenizer) produce(scopes *ScopeStack, end int) {
	if t.lastEnd >= end {
		return
	}
	start := max(t.lastEnd, 0)
	t.tokens = append(t.tokens, rawToken{start: start, scopes: scopes})
	t.lastEnd = end
}

// tokenizeText is vscode-textmate's _tokenizeString: it tokenizes s from pos in state stack.
func (t *Tokenizer) tokenizeText(s *text, first bool, pos int, stack *StateStack, checkWhile bool, deadline time.Time) (*StateStack, bool) {
	length := len(s.runes)
	anchor := -1
	if checkWhile {
		stack, pos, first, anchor = t.checkWhileConditions(s, first, pos, stack)
	}
	for {
		if t.interrupted || t.ctx != nil && t.ctx.Err() != nil || !deadline.IsZero() && time.Now().After(deadline) {
			return stack, true
		}
		id, caps := t.matchRuleOrInjections(s, first, pos, stack, anchor)
		if t.interrupted {
			return stack, true
		}
		if caps == nil {
			t.produce(stack.content, length)
			return stack, false
		}
		advanced := caps[0].end > pos
		if id == endRuleID {
			// The end of the innermost rule: pop it.
			popped := t.g.rule(stack.rule)
			t.produce(stack.content, caps[0].start)
			stack = stack.withContent(stack.names)
			t.captures(s, first, stack, popped.endCaptures, caps)
			t.produce(stack.content, caps[0].end)
			poppedStack := stack
			stack = stack.parent
			anchor = poppedStack.anchorAt(t.stamp)
			if !advanced && poppedStack.enterAt(t.stamp) == pos {
				// The grammar pushed and popped a rule without advancing; vscode-textmate
				// assumes it meant to stay in it and gives up on the line.
				stack = poppedStack
				t.produce(stack.content, length)
				return stack, false
			}
		} else {
			r := t.g.rule(id)
			t.produce(stack.content, caps[0].start)
			before := stack
			names := t.g.pushScopes(stack.content, r.name.resolve(s.runes, caps))
			stack = t.push(stack, id, pos, anchor, caps[0].end == length, names, names)
			switch r.kind {
			case beginEndRule, beginWhileRule:
				captures, follow := r.beginCaptures, r.end
				if r.kind == beginWhileRule {
					follow = r.while
				}
				t.captures(s, first, stack, captures, caps)
				t.produce(stack.content, caps[0].end)
				anchor = caps[0].end
				// This freshly pushed frame is still private to this line.
				stack.content = t.g.pushScopes(names, r.contentName.resolve(s.runes, caps))
				if follow.hasBackReferences {
					stack.endRule = resolveBackReferences(follow, s.runes, caps)
					stack.hasEndRule = true
				}
				if !advanced && before.hasSameRuleAs(stack, t.stamp) {
					// The grammar pushed the same rule again without advancing.
					stack = stack.parent
					t.produce(stack.content, length)
					return stack, false
				}
			default:
				t.captures(s, first, stack, r.captures, caps)
				t.produce(stack.content, caps[0].end)
				stack = stack.parent
				if !advanced {
					// The grammar neither advances nor pushes or pops.
					stack = stack.safePop()
					t.produce(stack.content, length)
					return stack, false
				}
			}
		}
		if caps[0].end > pos {
			pos = caps[0].end
			first = false
		}
	}
}

// checkWhileConditions matches, outermost first, the while patterns of the begin/while rules
// open at the start of a line, and pops the first whose pattern does not match with
// everything inside it.
func (t *Tokenizer) checkWhileConditions(s *text, first bool, pos int, stack *StateStack) (*StateStack, int, bool, int) {
	anchor := -1
	if stack.beginCapturedEOL {
		anchor = 0
	}
	var whiles []*StateStack
	for node := stack; node != nil; node = node.parent {
		if t.g.rule(node.rule).kind == beginWhileRule {
			whiles = append(whiles, node)
		}
	}
	for i := len(whiles) - 1; i >= 0; i-- {
		node := whiles[i]
		r := t.g.rule(node.rule)
		p := r.while
		if node.hasEndRule {
			p = r.resolvedPattern(r.while, node.endRule)
		}
		_, m := t.search(s, pos, first, pos == anchor, nil, entry{rule: whileRuleID, pat: p}, false)
		if m == nil {
			stack = node.parent
			break
		}
		caps := t.keep(m)
		t.produce(node.content, caps[0].start)
		t.captures(s, first, node, r.whileCaptures, caps)
		t.produce(node.content, caps[0].end)
		anchor = caps[0].end
		if caps[0].end > pos {
			pos = caps[0].end
			first = false
		}
	}
	return stack, pos, first, anchor
}

// matchRuleOrInjections is vscode-textmate's matchRuleOrInjections: it finds the match the
// innermost rule of stack makes in s from pos, and the match the injections whose selectors
// match the scopes there make, and returns the rule the winner starts and its groups. The
// injections' match wins when it starts earlier, or at the same start when its selector part
// is written "L:".
func (t *Tokenizer) matchRuleOrInjections(s *text, first bool, pos int, stack *StateStack, anchor int) (int, []span) {
	id, m := t.matchRule(s, first, pos, stack, anchor)
	if len(t.g.injections) == 0 {
		if m == nil {
			return 0, nil
		}
		return id, t.keep(m)
	}
	if m != nil {
		t.ruleMatch = append(t.ruleMatch[:0], m...)
		m = t.ruleMatch
	}
	injected, im, left := t.matchInjections(s, first, pos, stack, anchor)
	if im != nil && (m == nil || im[0] < m[0] || left && im[0] == m[0]) {
		return injected, t.keep(im)
	}
	if m == nil {
		return 0, nil
	}
	return id, t.keep(m)
}

// matchInjections is vscode-textmate's matchInjections: of the injections whose selectors
// match the scopes stack has, in priority order, the first to find the leftmost match in s
// from pos. It returns the rule the match starts, the match as search reports it, and whether
// the injection's priority is "L:".
//
// An injection written as a begin/end rule is searched with its patterns but not its end.
// vscode-textmate searches that end too and takes a match of it for the end of whatever rule
// is open, which at the grammar's root fails; no grammar is known to rely on it.
func (t *Tokenizer) matchInjections(s *text, first bool, pos int, stack *StateStack, anchor int) (int, []int, bool) {
	applies := t.injectionsAt(stack.content)
	var best []int
	bestRule, bestPriority := 0, 0
	for i, inj := range t.g.injections {
		if !applies[i] {
			continue
		}
		id, m := t.search(s, pos, first, pos == anchor, t.g.rule(inj.rule).scanner(t.g), entry{}, false)
		if m == nil || best != nil && m[0] >= best[0] {
			// Injections are in priority order, so the earlier one wins at the same start.
			continue
		}
		t.injectionMatch = append(t.injectionMatch[:0], m...)
		best, bestRule, bestPriority = t.injectionMatch, id, inj.priority
		if best[0] == pos {
			break
		}
	}
	return bestRule, best, bestPriority == -1
}

// injectionsAt says, for each of the grammar's injections, whether its selector matches
// scopes. The answer is kept for the last stack asked about, which the positions of a line
// mostly share.
func (t *Tokenizer) injectionsAt(scopes *ScopeStack) []bool {
	if t.injected != nil && t.injectedAt == scopes {
		return t.injected
	}
	t.injected = t.injected[:0]
	for _, inj := range t.g.injections {
		t.injected = append(t.injected, inj.selector.matches(scopes))
	}
	t.injectedAt = scopes
	return t.injected
}

// matchRule finds the leftmost match in s from pos among the patterns of the innermost rule
// of stack, its end pattern included, and returns the rule it starts and the match as search
// reports it.
func (t *Tokenizer) matchRule(s *text, first bool, pos int, stack *StateStack, anchor int) (int, []int) {
	r := t.g.rule(stack.rule)
	entries := r.scanner(t.g)
	if r.kind != beginEndRule {
		return t.search(s, pos, first, pos == anchor, entries, entry{}, false)
	}
	end := r.end
	if stack.hasEndRule {
		end = r.resolvedPattern(r.end, stack.endRule)
	}
	return t.search(s, pos, first, pos == anchor, entries, entry{rule: endRuleID, pat: end}, r.applyEndPatternLast)
}

// search finds the leftmost match in s from pos among entries and end, if end has a pattern,
// which comes first unless endLast is set. Of matches that start at the same place the first
// in that order wins. It returns the winning entry's rule and the match as find reports it,
// or nil when nothing matches; the match belongs to the cache, so keep copies its groups out
// before the next search.
func (t *Tokenizer) search(s *text, pos int, allowA, allowG bool, entries []entry, end entry, endLast bool) (int, []int) {
	var best []int
	bestRule := 0
	try := func(e entry) bool {
		if t.interrupted {
			return true
		}
		before := len(s.runes) + 1
		// Earlier entries win ties, so a later entry only needs an earlier start. The
		// matcher still reads the complete line for captures and lookarounds.
		if best != nil {
			before = best[0]
		}
		m := t.find(s, pos, e.pat, allowA, allowG, before)
		if m == nil {
			return false
		}
		if best == nil || m[0] < best[0] {
			best, bestRule = m, e.rule
		}
		return m[0] == pos
	}
	done := false
	if end.pat != nil && !endLast {
		done = try(end)
	}
	for i := 0; !done && i < len(entries); i++ {
		done = try(entries[i])
	}
	if !done && end.pat != nil && endLast {
		try(end)
	}
	if best == nil {
		return 0, nil
	}
	return bestRule, best
}

// find searches s from pos with one pattern, answering from the cache where an earlier
// search of the same text already did.
//
// It returns the match as regexp2.FindRunesSpans reports it, nil when there is none. The
// slice belongs to the cache and changes with the next search of the same pattern.
func (t *Tokenizer) find(s *text, pos int, p *pattern, allowA, allowG bool, before int) []int {
	re, id := p.compiled(allowA, allowG)
	slot := int(id % maxSearchSlots)
	if re == nil || s == &t.line && !re.Possible(&t.mask) {
		return nil
	}
	if slot >= len(t.cache) {
		size := min(maxSearchSlots, max(slot+1, 64, 2*len(t.cache)))
		next := make([]cached, size)
		copy(next, t.cache)
		t.cache = next
	}
	c := &t.cache[slot]
	if c.owner != id {
		// search may still hold the previous winner's spans. Do not recycle
		// their backing array for a different pattern within the same search.
		*c = cached{owner: id}
	}
	// A search from an earlier position answers this one when its no-match range covers
	// this bound, or its first match is still at or after pos. \G depends on where the
	// search starts, so patterns that may match it are searched again.
	if c.stamp == s.stamp && c.from <= pos && !(p.hasG && allowG) {
		if len(c.spans) == 0 && c.before >= before {
			return nil
		}
		if len(c.spans) != 0 && c.spans[0] >= pos {
			if c.spans[0] < before {
				return c.spans
			}
			return nil
		}
	}
	spans, matched, searchedBefore, err := re.FindRunesSpansBeforeContext(t.ctx, t.deadline, c.spans, s.runes, pos, before)
	if err != nil {
		// A capped pattern is incomplete, never a proven no-match cached for later
		// searches. Other rules still run; only cancellation/deadline stops the line.
		if !errors.Is(err, regexp2.ErrBacktrackLimit) {
			t.interrupted = true
		}
		return nil
	}
	c.stamp, c.from, c.before, c.spans = s.stamp, pos, searchedBefore, spans
	if !matched {
		return nil
	}
	return spans
}

// keep copies a match's groups out of the cache into t.groups, where they stay until the next
// line; a group that did not take part is empty.
func (t *Tokenizer) keep(spans []int) []span {
	start := len(t.groups)
	for i := 0; i+1 < len(spans); i += 2 {
		if spans[i] < 0 {
			t.groups = append(t.groups, span{})
			continue
		}
		t.groups = append(t.groups, span{start: spans[i], end: spans[i+1]})
	}
	return t.groups[start:len(t.groups):len(t.groups)]
}

// localScope is a capture's scopes, open until end.
type localScope struct {
	scopes *ScopeStack
	end    int
}

// captures produces the tokens of a match's capture groups, as vscode-textmate's
// handleCaptures: nested groups nest their scopes, and a group with patterns is tokenized
// again with them.
func (t *Tokenizer) captures(s *text, first bool, stack *StateStack, rules []*captureRule, caps []span) {
	if len(rules) == 0 {
		return
	}
	n := min(len(rules), len(caps))
	maxEnd := caps[0].end
	var inline [4]localScope
	local := inline[:0]
	for i := 0; i < n; i++ {
		capture := rules[i]
		if capture == nil {
			continue
		}
		c := caps[i]
		if c.end == c.start {
			continue
		}
		if c.start > maxEnd {
			// A group past what the match consumed, as a lookahead captures.
			break
		}
		for len(local) > 0 && local[len(local)-1].end <= c.start {
			top := local[len(local)-1]
			t.produce(top.scopes, top.end)
			local = local[:len(local)-1]
		}
		if len(local) > 0 {
			t.produce(local[len(local)-1].scopes, c.start)
		} else {
			t.produce(stack.content, c.start)
		}
		if capture.retokenize != 0 {
			names := t.g.pushScopes(stack.content, capture.name.resolve(s.runes, caps))
			content := t.g.pushScopes(names, capture.contentName.resolve(s.runes, caps))
			nested := t.push(stack, capture.retokenize, c.start, -1, false, names, content)
			// Captures only shorten the current text. Its whole-line mask remains
			// conservative; restore the outer cache identity after recursion.
			outer := *s
			*s = text{runes: outer.runes[:c.end:c.end], stamp: stamps.Add(1)}
			t.tokenizeText(s, first && c.start == 0, c.start, nested, false, t.deadline)
			*s = outer
			continue
		}
		if scope := capture.name.resolve(s.runes, caps); scope != "" {
			base := stack.content
			if len(local) > 0 {
				base = local[len(local)-1].scopes
			}
			local = append(local, localScope{scopes: t.g.pushScopes(base, scope), end: c.end})
		}
	}
	for len(local) > 0 {
		top := local[len(local)-1]
		t.produce(top.scopes, top.end)
		local = local[:len(local)-1]
	}
}
