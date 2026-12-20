package syntax

import (
	"context"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/textmate"
	"github.com/ekesti/limn"
)

// The highlighter, its checkpoints and the candidate scans are written against an engine-neutral
// line model: a lexState is the state a line starts in, and a lineSource turns one line and its
// start state into named tokens, the classes rainbow brackets and variables read, and the state
// the next line starts in. Bundled languages use Limn (limn.go); a plugin grammar for a language
// Limn does not know uses the TextMate engine (textmateSource).

// lexState is the state a line starts in, for either engine. Its zero value is the state of the
// first line of a document.
type lexState struct {
	// tm is the TextMate rule stack; nil is the initial state.
	tm *textmate.StateStack
	// cp is the Limn checkpoint at the anchor line, back lines before this one; Limn emits
	// checkpoints only at line starts it can resume from, so a line inside a block comment is
	// reached by scanning from the last one before it.
	cp   limn.Checkpoint
	back int32
	// mode is what the Limn token namer tracks at the anchor line, such as being inside an
	// HTML tag or a Markdown code fence.
	mode uint8
}

// equal says a line that starts in s is lexed as one that starts in other, so a later line's
// tokens computed from other stay right. A Limn state that is not at a checkpoint depends on the
// lines since its anchor, which an edit may have changed, so it never confirms convergence.
func (s lexState) equal(other lexState) bool {
	if s.tm != nil || other.tm != nil {
		return s.tm.Equal(other.tm)
	}
	return s.back == 0 && other.back == 0 && s.cp == other.cp && s.mode == other.mode
}

// Candidate classes of a lexToken: how rainbow brackets and variables read the token.
const (
	// lexCode is source code: its brackets count, it is no variable.
	lexCode uint8 = iota
	// lexLiteral is a comment, string, escape or template delimiter: it is skipped.
	lexLiteral
	// lexVariable is code that names a variable.
	lexVariable
	// lexAccessor is code that ends in a member accessor, so the next name is a member.
	lexAccessor
)

// lexToken is a token of a line for candidate scans: it starts at byte Start and runs to the
// next one's start or the end of the line.
type lexToken struct {
	Start int32
	Class uint8
}

// lineSource tokenizes lines for a lineTokenizer. Each goroutine needs its own.
type lineSource interface {
	// tokenizeLine appends the (start, Name) pairs of the line t.line holds, which starts in
	// state, to t.out through t.emit, sets t.lex to its candidate tokens when t.collect, and
	// returns the state the next line starts in and whether the line reached t.limit. long
	// says t.line holds only the start of a line longer than maxLineBytes.
	tokenizeLine(t *lineTokenizer, text rope.Rope, line int, state lexState, long bool) (lexState, bool)
}

// lineTokenizer tokenizes lines into token pairs. Each goroutine needs its own.
type lineTokenizer struct {
	src     lineSource
	limit   time.Duration
	collect bool
	line    []byte
	lex     []lexToken
	out     []uint32
	first   int
	reason  string
	ctx     context.Context
}

// emit appends a token of the current line to t.out, merged into the one before it when it has
// the same name.
func (t *lineTokenizer) emit(start int, name Name) {
	if len(t.out) > t.first && t.out[len(t.out)-1] == uint32(name) {
		return
	}
	t.out = append(t.out, uint32(start), uint32(name))
}

// tokenize appends the tokens of line, starting in state, to t.out as start and Name pairs,
// merging neighbors of the same name, and returns the state the line ends in.
//
// Of a line longer than maxLineBytes only that much is read, so neither its copy nor a buffer
// the size of it outlives the call.
func (t *lineTokenizer) tokenize(text rope.Rope, line int, state lexState) lexState {
	t.reason = ""
	long := false
	// Fast path: when Limn already cached this line in its chunk and candidates are not
	// requested, skip copying the line out of the rope.
	if ls, ok := t.src.(*limnSource); ok && !t.collect && ls.hit(text, line, state) {
		t.first = len(t.out)
		t.lex = t.lex[:0]
		end, _ := ls.tokenizeLine(t, text, line, state, false)
		if len(t.out) == t.first {
			t.out = append(t.out, 0, 0)
		}
		return end
	}
	if start := text.LineStart(line); text.LineEnd(line)-start > maxLineBytes {
		long = true
		end := start + maxLineBytes
		// Not through a character.
		for end > start && text.ByteAt(end)&0xC0 == 0x80 {
			end--
		}
		t.line = text.AppendRange(t.line[:0], start, end)
	} else {
		t.line = text.AppendLine(t.line[:0], line)
	}
	t.first = len(t.out)
	t.lex = t.lex[:0]
	end, stopped := t.src.tokenizeLine(t, text, line, state, long)
	if stopped {
		t.reason = "tokenization_timeout"
		end = state
	}
	if len(t.out) == t.first {
		t.out = append(t.out, 0, 0)
	}
	if long {
		// The rest of the line is plain.
		if t.out[len(t.out)-1] != 0 {
			t.out = append(t.out, uint32(len(t.line)), 0)
		}
		if t.reason == "" {
			t.reason = "line_too_long"
		}
	}
	return end
}

// replay is the state line ends in when it starts in state, for a caller that wants no tokens.
func (t *lineTokenizer) replay(text rope.Rope, line int, state lexState) lexState {
	t.out = t.out[:0]
	return t.tokenize(text, line, state)
}

// skip returns the state of the line lines after one that starts in state when the engine can
// tell without tokenizing, as Limn can: its states name the line to scan from.
func (t *lineTokenizer) skip(state lexState, lines int) (lexState, bool) {
	if _, ok := t.src.(*limnSource); !ok || state.tm != nil {
		return lexState{}, false
	}
	state.back += int32(lines)
	return state, true
}

// lineTokenSource is a TextMate tokenizer: it provides lexical tokens and reports whether a
// line reached its time limit.
type lineTokenSource interface {
	TokenizeLine([]textmate.Token, []byte, *textmate.StateStack, time.Duration) ([]textmate.Token, *textmate.StateStack, bool)
}

// textmateSource is the TextMate engine, for plugin grammars of languages Limn does not know.
type textmateSource struct {
	tz     lineTokenSource
	names  *classifier
	tokens []textmate.Token
}

func (s *textmateSource) tokenizeLine(t *lineTokenizer, _ rope.Rope, _ int, state lexState, long bool) (lexState, bool) {
	var tokens []textmate.Token
	var end *textmate.StateStack
	var stopped bool
	if tz, ok := s.tz.(interface {
		TokenizeLineContext(context.Context, []textmate.Token, []byte, *textmate.StateStack, time.Duration) ([]textmate.Token, *textmate.StateStack, bool)
	}); ok && t.ctx != nil {
		tokens, end, stopped = tz.TokenizeLineContext(t.ctx, s.tokens[:0], t.line, state.tm, t.limit)
	} else {
		tokens, end, stopped = s.tz.TokenizeLine(s.tokens[:0], t.line, state.tm, t.limit)
	}
	s.tokens = tokens
	for _, token := range tokens {
		t.emit(token.Start, s.names.name(token.Scopes))
		if t.collect {
			t.lex = append(t.lex, lexToken{Start: int32(token.Start), Class: textmateClass(token.Scopes)})
		}
	}
	if stopped || long {
		// A line that stopped early ends nowhere: the lines after it start as it did.
		return state, stopped
	}
	return lexState{tm: end}, false
}

// textmateClass is the candidate class of a TextMate token by its scopes.
func textmateClass(scopes *textmate.ScopeStack) uint8 {
	if !codeTokenScope(scopes) {
		return lexLiteral
	}
	scope := scopes.Scope()
	switch {
	case scopeMatches(scope, "punctuation.accessor"), scopeMatches(scope, "punctuation.other.period"),
		scopeMatches(scope, "punctuation.separator.period"), scopeMatches(scope, "keyword.operator.access.dot"):
		return lexAccessor
	case rainbowVariableScope(scope):
		return lexVariable
	}
	return lexCode
}
