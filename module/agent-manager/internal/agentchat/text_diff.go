package agentchat

import "strings"

// DiffLine is one line of a comparison. LineType is context, removed or added, and for a line a
// view inserts header or agentDiffGap. The one-based numbers are absent on the side that does not
// have the line.
type DiffLine struct {
	LineType, Content string
	OldLine, NewLine  *int
}

// DiffFile is a comparison of the two texts of a file. Status is A for a file that had no text
// before and M for a changed one.
type DiffFile struct {
	Path, Status         string
	Additions, Deletions int
	Lines                []DiffLine
}

// maxDiffCells bounds the table of longestMatch. Two blocks past it without one line in common
// that is unique to both show as removed and added whole.
const maxDiffCells = 1 << 22

// compareTexts compares two texts line by line. Each changed block lists what it removes before
// what it adds, as git diff does. A line ends at \n, \r\n or \r, which is no part of its content,
// so texts that differ in nothing else compare as equal.
func compareTexts(before, after string) DiffFile {
	old, new := diffLines(before), diffLines(after)
	file := DiffFile{Lines: make([]DiffLine, 0, max(len(old), len(new)))}
	i, j := 0, 0
	changedUntil := func(oldEnd, newEnd int) {
		for ; i < oldEnd; i++ {
			number := i + 1
			file.Lines = append(file.Lines, DiffLine{LineType: "removed", Content: old[i], OldLine: &number})
			file.Deletions++
		}
		for ; j < newEnd; j++ {
			number := j + 1
			file.Lines = append(file.Lines, DiffLine{LineType: "added", Content: new[j], NewLine: &number})
			file.Additions++
		}
	}
	for _, match := range matchLines(old, new) {
		changedUntil(match[0], match[1])
		oldNumber, newNumber := i+1, j+1
		file.Lines = append(file.Lines, DiffLine{LineType: "context", Content: old[i], OldLine: &oldNumber, NewLine: &newNumber})
		i, j = i+1, j+1
	}
	changedUntil(len(old), len(new))
	return file
}

// diffLines are the lines of text without their ends; one final end makes no further line.
func diffLines(text string) []string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// matchLines pairs the lines the two sides keep, as ascending indexes. It is the patience
// comparison: the lines unique to both sides anchor it, so a moved brace or blank line does not
// tear a function apart, and longestMatch fills a stretch without such a line.
func matchLines(old, new []string) [][2]int {
	var matches [][2]int
	var compare func(oldStart, oldEnd, newStart, newEnd int)
	compare = func(oldStart, oldEnd, newStart, newEnd int) {
		for oldStart < oldEnd && newStart < newEnd && old[oldStart] == new[newStart] {
			matches = append(matches, [2]int{oldStart, newStart})
			oldStart, newStart = oldStart+1, newStart+1
		}
		tail := 0
		for oldStart < oldEnd-tail && newStart < newEnd-tail && old[oldEnd-tail-1] == new[newEnd-tail-1] {
			tail++
		}
		oldEnd, newEnd = oldEnd-tail, newEnd-tail
		if oldStart < oldEnd && newStart < newEnd {
			if anchors := uniqueMatches(old[oldStart:oldEnd], new[newStart:newEnd]); len(anchors) > 0 {
				i, j := oldStart, newStart
				for _, anchor := range anchors {
					// The lines before the anchor, then the anchor with the equal lines after it.
					compare(i, oldStart+anchor[0], j, newStart+anchor[1])
					i, j = oldStart+anchor[0], newStart+anchor[1]
					matches = append(matches, [2]int{i, j})
					i, j = i+1, j+1
				}
				compare(i, oldEnd, j, newEnd)
			} else {
				for _, match := range longestMatch(old[oldStart:oldEnd], new[newStart:newEnd]) {
					matches = append(matches, [2]int{oldStart + match[0], newStart + match[1]})
				}
			}
		}
		for at := range tail {
			matches = append(matches, [2]int{oldEnd + at, newEnd + at})
		}
	}
	compare(0, len(old), 0, len(new))
	return matches
}

// uniqueMatches are the lines that occur once on each side, the longest run of them that is in
// the same order on both.
func uniqueMatches(old, new []string) [][2]int {
	type seen struct{ oldCount, newCount, newIndex int }
	lines := make(map[string]*seen, len(old))
	for _, line := range old {
		if s := lines[line]; s != nil {
			s.oldCount++
		} else {
			lines[line] = &seen{oldCount: 1}
		}
	}
	for j, line := range new {
		if s := lines[line]; s != nil {
			s.newCount++
			s.newIndex = j
		}
	}
	// ends[n] is the candidate with the smallest index of new that ends a run of n+1.
	type candidate struct {
		match    [2]int
		previous int
	}
	var candidates []candidate
	var ends []int
	for i, line := range old {
		s := lines[line]
		if s.oldCount != 1 || s.newCount != 1 {
			continue
		}
		low, high := 0, len(ends)
		for low < high {
			if middle := (low + high) / 2; candidates[ends[middle]].match[1] < s.newIndex {
				low = middle + 1
			} else {
				high = middle
			}
		}
		one := candidate{match: [2]int{i, s.newIndex}, previous: -1}
		if low > 0 {
			one.previous = ends[low-1]
		}
		candidates = append(candidates, one)
		if low == len(ends) {
			ends = append(ends, len(candidates)-1)
		} else {
			ends[low] = len(candidates) - 1
		}
	}
	run := make([][2]int, len(ends))
	if len(ends) > 0 {
		for at, n := ends[len(ends)-1], len(ends)-1; n >= 0; n-- {
			run[n], at = candidates[at].match, candidates[at].previous
		}
	}
	return run
}

// longestMatch is a longest common subsequence of the two sides, none past maxDiffCells.
func longestMatch(old, new []string) [][2]int {
	width := len(new) + 1
	if (len(old)+1)*width > maxDiffCells {
		return nil
	}
	// lengths[i*width+j] is the length for old[i:] and new[j:].
	lengths := make([]int32, (len(old)+1)*width)
	for i := len(old) - 1; i >= 0; i-- {
		for j := len(new) - 1; j >= 0; j-- {
			if old[i] == new[j] {
				lengths[i*width+j] = lengths[(i+1)*width+j+1] + 1
			} else {
				lengths[i*width+j] = max(lengths[(i+1)*width+j], lengths[i*width+j+1])
			}
		}
	}
	var matches [][2]int
	for i, j := 0, 0; i < len(old) && j < len(new); {
		switch {
		case old[i] == new[j]:
			matches = append(matches, [2]int{i, j})
			i, j = i+1, j+1
		case lengths[(i+1)*width+j] >= lengths[i*width+j+1]:
			i++
		default:
			j++
		}
	}
	return matches
}
