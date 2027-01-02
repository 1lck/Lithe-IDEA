// Package markdowntoc provides deterministic native Markdown table-of-contents
// projection, heading numbering, search filtering, active-section lookup, and
// independent TOC/body fold helpers aligned with Core's markdown.toc fixture.
package markdowntoc

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// MaxFoldStateKeys bounds off-window retained fold keys so large windowed files
// preserve fold state across window shifts without growing unboundedly. Live
// keys present in the active document are never evicted by this cache cap.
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
	Windowed     bool           `json:"windowed,omitempty"`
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
	type docDupKey struct {
		parent int
		level  int
		digest [sha256.Size]byte
	}
	type winDupKey struct {
		line   int
		level  int
		digest [sha256.Size]byte
	}
	var seenDoc map[docDupKey]int
	var seenWin map[winDupKey]int
	if req.Windowed {
		seenWin = make(map[winDupKey]int, len(req.Headings))
	} else {
		seenDoc = make(map[docDupKey]int, len(req.Headings))
	}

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

		textDigest := sha256.Sum256([]byte(text))
		var key string
		if req.Windowed {
			wk := winDupKey{line: h.Line, level: level, digest: textDigest}
			occ := seenWin[wk]
			seenWin[wk] = occ + 1
			key = boundedWindowedKey(h.Line, level, occ, textDigest)
		} else {
			dk := docDupKey{parent: parentIdx, level: level, digest: textDigest}
			occ := seenDoc[dk]
			seenDoc[dk] = occ + 1
			parentKey := ""
			if parentIdx >= 0 {
				parentKey = nodes[parentIdx].Key
			}
			key = boundedDocKey(parentKey, level, occ, textDigest)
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

func boundedDocKey(parentKey string, level, occurrence int, textDigest [sha256.Size]byte) string {
	h := sha256.New()
	var numBuf [32]byte
	h.Write([]byte("doc\x00"))
	h.Write([]byte(parentKey))
	h.Write([]byte{0})
	h.Write(strconv.AppendInt(numBuf[:0], int64(level), 10))
	h.Write([]byte{0})
	h.Write(strconv.AppendInt(numBuf[:0], int64(occurrence), 10))
	h.Write([]byte{0})
	h.Write(textDigest[:])
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return formatBoundedKey("k1:", sum[:16])
}

func boundedWindowedKey(line, level, occurrence int, textDigest [sha256.Size]byte) string {
	h := sha256.New()
	var numBuf [32]byte
	h.Write([]byte("win\x00"))
	h.Write(strconv.AppendInt(numBuf[:0], int64(line), 10))
	h.Write([]byte{0})
	h.Write(strconv.AppendInt(numBuf[:0], int64(level), 10))
	h.Write([]byte{0})
	h.Write(strconv.AppendInt(numBuf[:0], int64(occurrence), 10))
	h.Write([]byte{0})
	h.Write(textDigest[:])
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return formatBoundedKey("w1:", sum[:16])
}

func formatBoundedKey(prefix string, digest []byte) string {
	var buf [3 + 32]byte
	copy(buf[:3], prefix)
	hex.Encode(buf[3:], digest)
	return string(buf[:])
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

// UnfoldKeys returns the root-to-target keys currently in bodyFolded that must
// unfold to reveal jumpIndex. O(depth) with depth <= 6.
func UnfoldKeys(nodes []Node, jumpIndex int, bodyFolded map[string]bool) []string {
	if jumpIndex < 0 || jumpIndex >= len(nodes) || len(bodyFolded) == 0 {
		return nil
	}
	chain := make([]int, 0, 8)
	cur := jumpIndex
	for cur >= 0 && cur < len(nodes) {
		chain = append(chain, cur)
		if nodes[cur].Parent == nil {
			break
		}
		cur = *nodes[cur].Parent
	}
	var out []string
	for i := len(chain) - 1; i >= 0; i-- {
		node := nodes[chain[i]]
		if node.Foldable && bodyFolded[node.Key] {
			out = append(out, node.Key)
		}
	}
	return out
}

// HeadingFoldable reports in O(1) whether headings[index] owns at least one
// body block before its section ends.
func HeadingFoldable(headings []HeadingInput, blockCount, index int) bool {
	if index < 0 || index >= len(headings) {
		return false
	}
	cur := headings[index]
	curLevel := min(max(cur.Level, 1), 6)
	if index+1 < len(headings) {
		next := headings[index+1]
		nextLevel := min(max(next.Level, 1), 6)
		if nextLevel > curLevel {
			return true
		}
		return next.BlockIndex > cur.BlockIndex+1
	}
	return blockCount > cur.BlockIndex+1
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

// ActiveHeadingByLayoutTop returns the index of the last laid-out heading whose
// block top Y is <= y, using blockTop (e.g. MarkdownView.BlockAnchorTop).
// Unlike ActiveHeadingByOffset, it stays accurate when multiple headings come
// from a single HTML fragment and share the same Start byte offset.
// Hidden headings (blockTop returns false) are skipped cleanly.
func ActiveHeadingByLayoutTop(nodes []Node, y float32, blockTop func(blockIndex int) (float32, bool)) (int, bool) {
	if len(nodes) == 0 || blockTop == nil {
		return -1, false
	}
	// Binary search over visible headings by probing the nearest visible heading
	// at or before mid; fall back to scanning only across contiguous hidden runs.
	lo, hi := 0, len(nodes)-1
	best := -1
	firstVisible := -1
	for lo <= hi {
		mid := lo + (hi-lo)/2
		vis := mid
		top, ok := blockTop(nodes[vis].BlockIndex)
		if !ok {
			// Probe leftward then rightward within [lo, hi] for a visible heading.
			found := false
			for l := mid - 1; l >= lo; l-- {
				if t, vok := blockTop(nodes[l].BlockIndex); vok {
					vis, top, found = l, t, true
					break
				}
			}
			if !found {
				for r := mid + 1; r <= hi; r++ {
					if t, vok := blockTop(nodes[r].BlockIndex); vok {
						vis, top, found = r, t, true
						break
					}
				}
			}
			if !found {
				break
			}
		}
		if firstVisible < 0 || vis < firstVisible {
			firstVisible = vis
		}
		if top <= y {
			best = vis
			lo = vis + 1
		} else {
			hi = vis - 1
		}
	}
	if best >= 0 {
		return best, true
	}
	if firstVisible >= 0 {
		return firstVisible, true
	}
	return -1, false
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

// PruneFoldMap removes keys no longer present in nodes for a non-windowed
// document. Live keys in nodes are never evicted, so documents with more than
// MaxFoldStateKeys branches retain every active fold state.
// Returns true only when an active key was evicted (always false here).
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
	return false
}

// RetainWindowedFoldMap preserves all live keys in nodes and retains off-window
// keys up to maxOffWindow in LRU order (tracked in *recency, oldest first) so
// scrolling across windows of a large file keeps folded sections intact without
// growing memory unboundedly.
func RetainWindowedFoldMap(m map[string]bool, recency *[]string, nodes []Node, maxOffWindow int) {
	if len(m) == 0 {
		if recency != nil {
			*recency = (*recency)[:0]
		}
		return
	}
	if maxOffWindow < 0 {
		maxOffWindow = 0
	}
	live := make(map[string]struct{}, len(nodes))
	for _, n := range nodes {
		live[n.Key] = struct{}{}
	}
	for k, on := range m {
		if !on {
			delete(m, k)
		}
	}

	// Maintain a deduplicated recency list of off-window keys (oldest first).
	var existing []string
	if recency != nil {
		existing = *recency
	}
	seenOff := make(map[string]struct{}, len(m))
	off := make([]string, 0, len(m))
	for _, k := range existing {
		if !m[k] {
			continue
		}
		if _, isLive := live[k]; isLive {
			continue
		}
		if _, dup := seenOff[k]; dup {
			continue
		}
		seenOff[k] = struct{}{}
		off = append(off, k)
	}
	// Newly off-window keys (just scrolled out) are the most recent.
	var newlyOff []string
	for k := range m {
		if _, isLive := live[k]; isLive {
			continue
		}
		if _, already := seenOff[k]; already {
			continue
		}
		newlyOff = append(newlyOff, k)
	}
	sort.Strings(newlyOff)
	off = append(off, newlyOff...)

	if len(off) > maxOffWindow {
		evict := len(off) - maxOffWindow
		for _, k := range off[:evict] {
			delete(m, k)
		}
		off = off[evict:]
	}
	if recency != nil {
		*recency = off
	}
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
