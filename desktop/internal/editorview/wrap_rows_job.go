package editorview

import (
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

// The rows of a wrapped document of millions of lines are too many for the frames to count in
// their share (settleRows): at wrapSettleLines a frame, twenty million lines are counted after
// half a minute, and until then the scrollbar's length keeps changing. So when many blocks are
// to be counted, a rowsJob counts them all on workers, from the text as it is then, and the
// frames only take in what it counted.
//
// The window's goroutine allocates nothing large for a job. While the collector marks, which it
// does for a while after a file of a gigabyte was read, a goroutine that allocates megabytes is
// made to help it mark in proportion, and that was frames of fifty and a hundred milliseconds.
// So the job's lists are allocated on a goroutine of its own and filled in by a later frame, the
// workers allocate the lines, and the index itself comes made with the content (rowsSeed).
//
// A job is worth what it counted while the text, the columns and the blocks are what they were
// when it began. An edit or another width drops it (dropRowsJob); the next one begins once the
// view was left alone for rowsCalmFrames frames, so that a drag of the window's edge, which
// changes the columns with every frame, does not begin a job a frame.
const (
	// rowsJobBlocks is how many stale blocks are worth a job: fewer are counted by the frames
	// in less time than a job's result takes to arrive.
	rowsJobBlocks = 1024
	// rowsAdoptBlocks is how many blocks a frame takes in from a job that is done.
	rowsAdoptBlocks = 2048
	// rowsCalmFrames is how many frames go by after an edit or a change of width before a job
	// begins.
	rowsCalmFrames = 3
	// rowsJobWorkers is the most workers of a job.
	rowsJobWorkers = 6
)

// rowsJobBlock is a block a job counts: its place in the index, its first line and how many
// lines it holds.
type rowsJobBlock struct{ block, first, n int32 }

// rowsJob counts the rows of blocks on workers. The view that began it reads out only after
// done is closed, and the workers read nothing of the view.
type rowsJob struct {
	text rope.Rope
	cols int
	// ready is closed once blocks and out are allocated, with room for room blocks; started
	// says the view listed the blocks since and the workers run.
	ready   chan struct{}
	room    int
	started bool
	blocks  []rowsJobBlock
	// hide builds a new slice on every change. Workers use this immutable
	// snapshot to skip whole blocks. The view applies current folds on adoption.
	hidden []foldSpan
	// A nil result means the entire block was hidden when counting started.
	out    [][]lineWrap
	cancel atomic.Bool
	done   chan struct{}
	// next is the first block the view has not taken in yet.
	next int
}

// allocate makes the job's lists and closes ready.
func (j *rowsJob) allocate() {
	j.blocks = make([]rowsJobBlock, 0, j.room)
	j.out = make([][]lineWrap, j.room)
	close(j.ready)
}

// run counts the blocks and closes done. It stops early once the job is canceled.
func (j *rowsJob) run() {
	defer close(j.done)
	// Fewer workers than half the processors: the frames are painted while the job runs, and
	// with a worker a processor the goroutine that paints waits its turn behind them and the
	// collector for milliseconds, which is a frame dropped for rows nobody is looking at.
	workers := min(max(runtime.GOMAXPROCS(0)/2-1, 1), rowsJobWorkers)
	share := (len(j.blocks) + workers - 1) / workers
	var wait sync.WaitGroup
	for from := 0; from < len(j.blocks); from += share {
		to := min(from+share, len(j.blocks))
		wait.Go(func() {
			c := rowCounter{text: j.text, cols: j.cols}
			fold := foldState{hidden: j.hidden}
			for k := from; k < to; k++ {
				if j.cancel.Load() {
					return
				}
				b := j.blocks[k]
				if fold.nextVisible(int(b.first)) >= int(b.first)+int(b.n) {
					continue
				}
				lines := make([]lineWrap, b.n)
				c.fresh(int(b.first), lines)
				j.out[k] = lines
			}
		})
	}
	wait.Wait()
}

// staleBlocks adds the stale blocks of the index to stale, for a job to count.
func (x *wrapIndex) staleBlocks(stale []rowsJobBlock) []rowsJobBlock {
	first := 0
	for i := range x.blocks {
		if b := &x.blocks[i]; b.stale {
			stale = append(stale, rowsJobBlock{block: int32(i), first: int32(first), n: int32(b.n)})
		}
		first += x.blocks[i].n
	}
	return stale
}

// adopt rechecks the current fold even for skipped blocks. An intervening
// unfold leaves those blocks stale for the next count.
func (x *wrapIndex) adopt(job rowsJobBlock, lines []lineWrap, fold *foldState) {
	block, first := int(job.block), int(job.first)
	if block >= len(x.blocks) {
		return
	}
	b := &x.blocks[block]
	if !b.stale || b.n != int(job.n) || x.skipFolded(block, first, fold) || lines == nil {
		return
	}
	fold.hideIn(first, lines)
	rows := 0
	for _, w := range lines {
		rows += int(w.rows)
	}
	x.looked += len(lines) - len(b.lines)
	b.lines = lines
	x.setRows(block, rows)
}

// hideIn takes the rows away of those of lines, the first of which is line first, that a fold
// hides.
func (f *foldState) hideIn(first int, lines []lineWrap) {
	last := first + len(lines) - 1
	for _, run := range f.hiddenFrom(first) {
		if run.first > last {
			break
		}
		for line := max(run.first, first); line <= min(run.last, last); line++ {
			lines[line-first].rows = 0
		}
	}
}

// dropRowsJob gives up the job under way, whose text, columns or blocks are no longer the
// view's, and has the next one wait until the view is left alone.
func (v *View) dropRowsJob() {
	if j := v.rowsJob; j != nil {
		j.cancel.Store(true)
		v.rowsJob = nil
	}
	v.rowsCalm = 0
}

// settleWithJob has the stale blocks counted on workers when they are many. It reports whether
// the blocks out of view are a job's to count, so that the frame leaves them alone: a frame
// takes in rowsAdoptBlocks of the blocks of a job that is done.
func (v *View) settleWithJob() bool {
	x := &v.wraps
	if j := v.rowsJob; j != nil {
		if !j.text.Same(v.text) || j.cols != v.wrapCols {
			v.dropRowsJob()
			return false
		}
		if !j.started {
			select {
			case <-j.ready:
			default:
				return true
			}
			if x.pending() > j.room {
				// A fold made more blocks stale than the lists have room for.
				v.dropRowsJob()
				return false
			}
			j.hidden = v.fold.hidden
			j.blocks = x.staleBlocks(j.blocks)
			j.out = j.out[:len(j.blocks)]
			j.started = true
			go j.run()
			return true
		}
		select {
		case <-j.done:
		default:
			return true
		}
		for end := min(j.next+rowsAdoptBlocks, len(j.blocks)); j.next < end; j.next++ {
			b, lines := j.blocks[j.next], j.out[j.next]
			j.out[j.next] = nil
			x.adopt(b, lines, &v.fold)
		}
		if j.next == len(j.blocks) {
			v.rowsJob = nil
		}
		return true
	}
	if x.pending() < rowsJobBlocks {
		return false
	}
	// So many blocks are a job's to count, also in the frames before it begins: what a frame
	// would count of them is little, and the lines it would allocate for them are what makes
	// the collector hold the frame up.
	if v.rowsCalm++; v.rowsCalm >= rowsCalmFrames {
		v.rowsJob = &rowsJob{text: v.text, cols: v.wrapCols, room: x.pending(), ready: make(chan struct{}), done: make(chan struct{})}
		go v.rowsJob.allocate()
	}
	return true
}

// rowsSeed is an index made with a content, on the worker that prepared it, for the view that
// opens the content to take: making it in a frame allocates megabytes for a document of
// millions of lines. Its lines are a row each and none of them is stale, as in a view that
// neither wraps nor folds. A content may be opened by more than one view; the first takes the
// index and the others make their own.
type rowsSeed struct{ index atomic.Pointer[wrapIndex] }

// rowsSeedLines is how many lines a text has at least for its content to come with an index.
const rowsSeedLines = 64 * wrapBlockSize

// seedRows is the seed of a text, or nil when the text is short enough for a frame to make its
// index.
func seedRows(text rope.Rope) *rowsSeed {
	if text.LineCount() < rowsSeedLines {
		return nil
	}
	x := new(wrapIndex)
	x.init(text.LineCount(), false)
	seed := new(rowsSeed)
	seed.index.Store(x)
	return seed
}

// take gives the seed's index to v, whose text is the one it was made for.
func (s *rowsSeed) take(v *View) {
	if s == nil {
		return
	}
	if x := s.index.Swap(nil); x != nil && x.len() == v.text.LineCount() {
		v.wraps = *x
	}
}
