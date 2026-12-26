// Package markdowncode colors the code blocks of a Markdown document with the editor's grammars.
//
// Highlight reads the blocks away from the window thread; Palette then gives the colored
// stretches of a line the classes components.MarkdownView draws code by.
package markdowncode

import (
	"context"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
)

// maxLine is the longest colored line, as MarkdownView asks no colors for a longer one.
const maxLine = 4000

// Key names one highlighted code line.
type Key struct {
	Language, Line string
}

// Tokens are the highlighted lines of a document's code blocks, by language and line text.
type Tokens map[Key][]syntax.Token

// Block is one code block of a document in a language.
type Block struct {
	Language, Text string
}

// Language is the language a fenced block is highlighted as: the first word of its info string,
// or the fallback when it has none.
func Language(info, fallback string) string {
	if fields := strings.Fields(info); len(fields) > 0 {
		return strings.ToLower(fields[0])
	}
	return fallback
}

// Blocks is the code blocks of doc in a language: the one their info string names, or fallback
// for a block without one.
func Blocks(doc *markdown.Document, fallback string) []Block {
	var blocks []Block
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		if block.Kind != markdown.Code {
			continue
		}
		if language := Language(block.Info, fallback); language != "" {
			blocks = append(blocks, Block{Language: language, Text: block.Text})
		}
	}
	return blocks
}

// Highlight colors every line of blocks whose language the registry knows. A whole block is read
// through one highlighter, so a comment or string that spans lines is colored as the editor
// colors it. A canceled ctx answers the lines colored so far.
func Highlight(ctx context.Context, registry *syntax.Registry, blocks []Block) Tokens {
	tokens := Tokens{}
	for _, block := range blocks {
		if block.Language == "" {
			continue
		}
		grammar := registry.Syntax(block.Language)
		if grammar == nil {
			continue
		}
		text := rope.FromString(block.Text)
		highlighter := syntax.NewHighlighter(grammar, text, syntax.HighlighterOptions{})
		for i := 0; i < text.LineCount(); i++ {
			if i%256 == 0 {
				highlighter.Prepare(i, min(i+255, text.LineCount()-1))
				if err := highlighter.Wait(ctx); err != nil {
					// log-exempt: 用户取消：所属悬浮页、文档或会话已结束，不发布过期颜色。
					highlighter.Close()
					return tokens
				}
			}
			line := text.Line(i)
			key := Key{Language: block.Language, Line: line}
			if len(line) > maxLine {
				continue
			}
			if _, ok := tokens[key]; ok {
				continue
			}
			tokens[key] = highlighter.Line(nil, i)
		}
		highlighter.Close()
	}
	return tokens
}

// Palette turns syntax colors into the classes MarkdownView colors code by. A class is given to
// each distinct color the first time a token shows it. Use makes it follow the window's look.
type Palette struct {
	// Theme is what the tokens are colored by, nil until Use.
	Theme *syntax.Theme
	// Colors are the colors of the classes given so far, for components.MarkdownLook.Code.
	Colors [components.MarkdownCodeClasses]gfx.Color
	// Version changes when the palette starts over, after which a laid-out document is laid
	// out again.
	Version uint64

	dark    bool
	plain   syntax.Color
	classes map[syntax.Color]components.MarkdownCodeClass
}

// Use starts the palette over when the window's look changed: theme is the editor's, nil for the
// Lithe scheme of the dark or the light look. A token in the scheme's text color is plain code,
// drawn in the document's text color.
func (p *Palette) Use(dark bool, theme *syntax.Theme) {
	if p.Theme != nil && p.dark == dark && (theme == nil || theme == p.Theme) {
		return
	}
	if theme == nil {
		theme = syntax.BuildTheme(syntax.ThemeOptions{Dark: dark, Scheme: syntax.SchemeLithe}, syntax.DefaultPalette())
	}
	*p = Palette{
		Theme: theme, Version: p.Version + 1, dark: dark, plain: theme.Default().Foreground,
		classes: map[syntax.Color]components.MarkdownCodeClass{},
	}
}

// Runs is a components.MarkdownStyle.Highlight over tokens found by Highlight: the colored
// stretches of one code line. A token in the plain text color is left plain, and so is a line no
// token was found for.
func (p *Palette) Runs(found Tokens, fallback, info, line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun {
	tokens := found[Key{Language: Language(info, fallback), Line: line}]
	for i, token := range tokens {
		start, end := int(token.Start), len(line)
		if i+1 < len(tokens) {
			end = int(tokens[i+1].Start)
		}
		if start < 0 || start >= end || end > len(line) {
			continue
		}
		color := p.Theme.Style(token.Name).Foreground
		if color == p.plain {
			continue
		}
		class := p.class(color)
		if class == 0 {
			continue
		}
		if n := len(dst); n > 0 && dst[n-1].Class == class && dst[n-1].End == start {
			dst[n-1].End = end
			continue
		}
		dst = append(dst, components.MarkdownCodeRun{Start: start, End: end, Class: class})
	}
	return dst
}

// class is the code class of color, given the next free class the first time; 0 (plain) once
// every class is taken.
func (p *Palette) class(color syntax.Color) components.MarkdownCodeClass {
	if class, ok := p.classes[color]; ok {
		return class
	}
	if len(p.classes)+1 >= int(components.MarkdownCodeClasses) {
		return 0
	}
	class := components.MarkdownCodeClass(len(p.classes) + 1)
	p.classes[color] = class
	p.Colors[class] = gfx.Color{
		Red: float32(color>>16&0xff) / 255, Green: float32(color>>8&0xff) / 255,
		Blue: float32(color&0xff) / 255, Alpha: 1,
	}
	return class
}
