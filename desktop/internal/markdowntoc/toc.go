// Package markdowntoc provides deterministic native Markdown table-of-contents
// projection, heading numbering, search filtering, active-section lookup, and
// independent TOC/body fold helpers aligned with Core's markdown.toc fixture.
package markdowntoc

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// MaxFoldStateKeys bounds persisted per-document fold maps so large windowed
// files never grow fold state unboundedly across window shifts.
const MaxFoldStateKeys = 512

// HeadingInput describes one parsed Markdown heading in document reading order.
type HeadingInput struct {
	Level      int    `json:"level"`
	Text       string `json:"text"`
	BlockIndex int    `json:"blockIndex"`
	Start      int    `json:"start"`
	Line       int    `json:"line"`
}

// Request matches Core's markdown.toc payload.
type Request struct {
	Headings     []HeadingInput `json:"headings"`
	BlockCount   int            `json:"blockCount"`
	Numbering    bool           `json:"numbering"`
	Query        string         `json:"query"`
	TocCollapsed []string       `json:"tocCollapsed"`
	BodyFolded   []string       `json:"bodyFolded"`
	JumpIndex    *int           `json:"jumpIndex,omitempty"`
}

// Node matches Core's MarkdownTocNode.
type Node struct {
	Index           int    `json:"index"`
	Key             string `json:"key"`
	Level           int    `json:"level"`
	Text            string `json:"text"`
	Number          string `json:"number"`
	Depth           int    `json:"depth"`
	Parent          *int   `json:"parent"`
	HasChildren     bool   `json:"hasChildren"`
	BlockIndex      int    `json:"blockIndex"`
	SectionEndBlock int    `json:"sectionEndBlock"`
	Foldable        bool   `json:"foldable"`
	Start           int    `json:"start"`
	Line            int    `json:"line"`
}

// Row matches Core's MarkdownTocRow.
type Row struct {
	Index        int  `json:"index"`
	DirectMatch  bool `json:"directMatch"`
	TocCollapsed bool `json:"tocCollapsed"`
	BodyFolded   bool `json:"bodyFolded"`
}

// Response matches Core's MarkdownTocResponse.
type Response struct {
	Nodes        []Node   `json:"nodes"`
	VisibleRows  []Row    `json:"visibleRows"`
	MatchCount   int      `json:"matchCount"`
	HiddenBlocks []int    `json:"hiddenBlocks"`
	UnfoldKeys   []string `json:"unfoldKeys"`
}

// Project computes the deterministic TOC tree, hierarchical numbering, visible
// rows, hidden body blocks, and jump-unfold keys identically to Core's
// markdown.toc command.
func Project(req Request) Response {
	nodes := make([]Node, 0, len(req.Headings))
	type openEntry struct {
		level int
		index int
	}
	stack := make([]openEntry, 0, 8)
	siblingCounts := make(map[int]int)
	type dupKey struct {
		parent int
		level  int
		text   string
	}
	seenKeys := make(map[dupKey]int)

	blockCount := req.BlockCount
	for _, h := range req.Headings {
		if h.BlockIndex+1 > blockCount {
			blockCount = h.BlockIndex + 1
		}
	}

	for _, h := range req.Headings {
		level := min(max(h.Level, 1), 6)
		text := collapseWhitespace(h.Text)

		for len(stack) > 0 && stack[len(stack)-1].level >= level {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			endBlock := max(h.BlockIndex, nodes[top.index].BlockIndex+1)
			nodes[top.index].SectionEndBlock = endBlock
			nodes[top.index].Foldable = endBlock > nodes[top.index].BlockIndex+1
		}

		parentIdx := -1
		var parentPtr *int
		if len(stack) > 0 {
			p := stack[len(stack)-1].index
			parentIdx = p
			parentPtr = &p
			nodes[p].HasChildren = true
		}
		depth := len(stack)

		siblingCounts[parentIdx]++
		pos := siblingCounts[parentIdx]
		number := strconv.Itoa(pos)
		if parentIdx >= 0 {
			number = nodes[parentIdx].Number + "." + number
		}

		dk := dupKey{parent: parentIdx, level: level, text: text}
		occ := seenKeys[dk]
		seenKeys[dk] = occ + 1
		key := strconv.Itoa(level) + ":" + text + "#" + strconv.Itoa(occ)
		if parentIdx >= 0 {
			key = nodes[parentIdx].Key + "\n" + key
		}

		idx := len(nodes)
		endBlock := max(blockCount, h.BlockIndex+1)
		nodes = append(nodes, Node{
			Index:           idx,
			Key:             key,
			Level:           level,
			Text:            text,
			Number:          number,
			Depth:           depth,
			Parent:          parentPtr,
			HasChildren:     false,
			BlockIndex:      h.BlockIndex,
			SectionEndBlock: endBlock,
			Foldable:        endBlock > h.BlockIndex+1,
			Start:           h.Start,
			Line:            h.Line,
		})
		stack = append(stack, openEntry{level: level, index: idx})
	}

	tocSet := make(map[string]struct{}, len(req.TocCollapsed))
	for _, k := range req.TocCollapsed {
		tocSet[k] = struct{}{}
	}
	bodySet := make(map[string]struct{}, len(req.BodyFolded))
	for _, k := range req.BodyFolded {
		bodySet[k] = struct{}{}
	}

	rows, matchCount := visibleRows(nodes, req.Query, req.Numbering, tocSet, bodySet)
	hidden := hiddenBlocks(nodes, blockCount, bodySet)
	unfold := unfoldKeys(nodes, req.JumpIndex, bodySet)

	return Response{
		Nodes:        nodes,
		VisibleRows:  rows,
		MatchCount:   matchCount,
		HiddenBlocks: hidden,
		UnfoldKeys:   unfold,
	}
}

func collapseWhitespace(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	pendingSpace := false
	for _, r := range raw {
		if unicode.IsSpace(r) {
			if b.Len() > 0 {
				pendingSpace = true
			}
			continue
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

func visibleRows(nodes []Node, query string, numbering bool, tocSet, bodySet map[string]struct{}) ([]Row, int) {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		rows := make([]Row, 0, len(nodes))
		collapsedDepth := -1
		for _, n := range nodes {
			if collapsedDepth >= 0 {
				if n.Depth > collapsedDepth {
					continue
				}
				collapsedDepth = -1
			}
			_, isTocCollapsed := tocSet[n.Key]
			isTocCollapsed = n.HasChildren && isTocCollapsed
			if isTocCollapsed {
				collapsedDepth = n.Depth
			}
			_, isBodyFolded := bodySet[n.Key]
			rows = append(rows, Row{
				Index:        n.Index,
				DirectMatch:  true,
				TocCollapsed: isTocCollapsed,
				BodyFolded:   n.Foldable && isBodyFolded,
			})
		}
		return rows, 0
	}

	direct := make([]bool, len(nodes))
	keep := make([]bool, len(nodes))
	matchCount := 0
	for i, n := range nodes {
		matched := strings.Contains(strings.ToLower(n.Text), needle) ||
			(numbering && strings.Contains(strings.ToLower(n.Number), needle))
		if matched {
			direct[i] = true
			keep[i] = true
			matchCount++
		}
	}
	for i := len(nodes) - 1; i >= 0; i-- {
		if keep[i] && nodes[i].Parent != nil {
			keep[*nodes[i].Parent] = true
		}
	}

	rows := make([]Row, 0, len(nodes))
	for i, n := range nodes {
		if !keep[i] {
			continue
		}
		_, isBodyFolded := bodySet[n.Key]
		rows = append(rows, Row{
			Index:        n.Index,
			DirectMatch:  direct[i],
			TocCollapsed: false,
			BodyFolded:   n.Foldable && isBodyFolded,
		})
	}
	return rows, matchCount
}

func hiddenBlocks(nodes []Node, blockCount int, bodySet map[string]struct{}) []int {
	if blockCount == 0 || len(bodySet) == 0 {
		return []int{}
	}
	hidden := make([]bool, blockCount)
	for _, n := range nodes {
		if !n.Foldable {
			continue
		}
		if _, ok := bodySet[n.Key]; !ok {
			continue
		}
		end := min(n.SectionEndBlock, blockCount)
		for b := n.BlockIndex + 1; b < end; b++ {
			hidden[b] = true
		}
	}
	out := make([]int, 0)
	for b, isHidden := range hidden {
		if isHidden {
			out = append(out, b)
		}
	}
	return out
}

func unfoldKeys(nodes []Node, jumpIndex *int, bodySet map[string]struct{}) []string {
	if jumpIndex == nil || *jumpIndex < 0 || *jumpIndex >= len(nodes) || len(bodySet) == 0 {
		return []string{}
	}
	chain := make([]int, 0, 8)
	cur := *jumpIndex
	for cur >= 0 && cur < len(nodes) {
		chain = append(chain, cur)
		if nodes[cur].Parent == nil {
			break
		}
		cur = *nodes[cur].Parent
	}
	out := make([]string, 0, len(chain))
	for i := len(chain) - 1; i >= 0; i-- {
		node := nodes[chain[i]]
		if _, ok := bodySet[node.Key]; ok && node.Foldable {
			out = append(out, node.Key)
		}
	}
	return out
}

// ActiveHeadingByOffset returns the index of the last heading whose Start byte
// offset is <= offset, or -1 when nodes is empty. O(log H), 0 allocations.
func ActiveHeadingByOffset(nodes []Node, offset int) int {
	if len(nodes) == 0 {
		return -1
	}
	i := sort.Search(len(nodes), func(k int) bool { return nodes[k].Start > offset })
	if i == 0 {
		return 0
	}
	return i - 1
}

// ActiveHeadingByLine returns the index of the last heading whose 1-based Line
// is <= line, or -1 when nodes is empty. O(log H), 0 allocations.
func ActiveHeadingByLine(nodes []Node, line int) int {
	if len(nodes) == 0 {
		return -1
	}
	i := sort.Search(len(nodes), func(k int) bool { return nodes[k].Line > line })
	if i == 0 {
		return 0
	}
	return i - 1
}

// VisibleActiveRow maps activeIdx to the index in rows representing either
// activeIdx itself or, when activeIdx is hidden under a collapsed TOC parent,
// its nearest visible ancestor row. Returns (rowIdx, direct).
func VisibleActiveRow(nodes []Node, rows []Row, activeIdx int) (int, bool) {
	if activeIdx < 0 || activeIdx >= len(nodes) || len(rows) == 0 {
		return -1, false
	}
	findRow := func(target int) int {
		i := sort.Search(len(rows), func(k int) bool { return rows[k].Index >= target })
		if i < len(rows) && rows[i].Index == target {
			return i
		}
		return -1
	}
	if r := findRow(activeIdx); r >= 0 {
		return r, true
	}
	cur := nodes[activeIdx].Parent
	for cur != nil {
		if r := findRow(*cur); r >= 0 {
			return r, false
		}
		cur = nodes[*cur].Parent
	}
	return -1, false
}

// PruneFoldMap removes keys no longer present in nodes and enforces MaxFoldStateKeys.
// It reports whether a live key was evicted. Removing absent keys alone
// cannot change the projection and does not require another pass.
func PruneFoldMap(m map[string]bool, nodes []Node) bool {
	if len(m) == 0 {
		return false
	}
	valid := make(map[string]struct{}, len(nodes))
	for _, n := range nodes {
		valid[n.Key] = struct{}{}
	}
	for k, on := range m {
		if !on {
			delete(m, k)
			continue
		}
		if _, ok := valid[k]; !ok {
			delete(m, k)
		}
	}
	if len(m) > MaxFoldStateKeys {
		// Deterministic eviction in node order from the end.
		kept := 0
		for _, n := range nodes {
			if m[n.Key] {
				kept++
				if kept > MaxFoldStateKeys {
					delete(m, n.Key)
				}
			}
		}
		return true
	}
	return false
}

// SortedKeys returns sorted true keys from m.
func SortedKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return []string{}
	}
	keys := make([]string, 0, len(m))
	for k, on := range m {
		if on {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}
