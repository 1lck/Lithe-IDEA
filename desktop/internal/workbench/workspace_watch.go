package workbench

import (
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/app"
)

// This file reads the watch every part of a local workspace shares (search.go). The system's
// queue holds about a thousand names between two reads, and a build writes more than that while
// the window draws one slow frame. The names are then lost, and the window rebuilds the search
// index, the tree and the Git status. A goroutine therefore reads the watch as soon as it has
// news. It keeps the paths of sources one by one, and lets a burst inside a folder the plugins
// hide, such as target or node_modules, count as one change of that folder.

const (
	// workspaceWatchGenerated is how many paths inside hidden folders are kept one by one between
	// two reads. Past it, a path counts as a change of its outermost hidden folder.
	workspaceWatchGenerated = 256
	// workspaceWatchQuiet is how long changes inside hidden folders alone wait for more of them
	// before they wake the window. A change anywhere else wakes it at once.
	workspaceWatchQuiet = 200 * time.Millisecond
)

// hiddenDirectoryNames are the folder names the enabled plugins hide, in ASCII lower case, as
// Core last answered them (hidden_directories.go). Core's own folders are not among them: .git
// and the worktree folders hold what the window does show.
var hiddenDirectoryNames atomic.Pointer[map[string]struct{}]

func setHiddenDirectoryNames(names []string) {
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[asciiLower(name)] = struct{}{}
	}
	hiddenDirectoryNames.Store(&set)
}

// asciiLower lower-cases the ASCII letters alone, which is how Core compares folder names.
func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if 'A' <= s[i] && s[i] <= 'Z' {
			lower := []byte(s)
			for ; i < len(lower); i++ {
				if 'A' <= lower[i] && lower[i] <= 'Z' {
					lower[i] += 'a' - 'A'
				}
			}
			return string(lower)
		}
	}
	return s
}

// generatedFolder returns the outermost folder on the slash-separated path name that the plugins
// hide, which may be name itself, or "" when there is none. A path of a Git repository inside
// such a folder has none either, so the repository's changes stay exact.
func generatedFolder(name string) string {
	names := hiddenDirectoryNames.Load()
	if names == nil || len(*names) == 0 {
		return ""
	}
	for start := 0; start < len(name); {
		end := len(name)
		if i := strings.IndexByte(name[start:], '/'); i >= 0 {
			end = start + i
		}
		if _, hidden := (*names)[asciiLower(name[start:end])]; hidden {
			if strings.Contains(name[end:]+"/", "/.git/") {
				return ""
			}
			return name[:end]
		}
		start = end + 1
	}
	return ""
}

// splitGenerated separates the changed paths inside the folders the plugins hide from the
// others. It returns names itself when none is inside one.
func splitGenerated(names []string) (visible, generated []string) {
	for i, name := range names {
		switch {
		case generatedFolder(name) != "":
			if generated == nil {
				visible = append(visible, names[:i]...)
			}
			generated = append(generated, name)
		case generated != nil:
			visible = append(visible, name)
		}
	}
	if generated == nil {
		return names, nil
	}
	return visible, generated
}

// foldedGenerated reports whether one of the paths splitGenerated separated is a hidden folder
// itself, which can stand for any number of changes inside it.
func foldedGenerated(generated []string) bool {
	return slices.ContainsFunc(generated, func(name string) bool { return generatedFolder(name) == name })
}

// workspaceWatch reads a native watch of a whole workspace away from the window thread, and
// hands the window what it gathered.
type workspaceWatch struct {
	native documentDirectoryWatch
	wake   func()
	// news holds one value while the native watch has changes to read.
	news    chan struct{}
	stop    chan struct{}
	once    sync.Once
	running sync.WaitGroup

	mu        sync.Mutex
	names     []string
	seen      map[string]struct{}
	generated int
	resync    bool
	// woken is set from the wake until the window reads the changes.
	woken bool
}

// watchWorkspace watches the whole folder root. wake is called from a background goroutine once
// for the changes up to the next read, like that of app.WatchTree.
func watchWorkspace(root string, wake func()) (documentDirectoryWatch, error) {
	w := newWorkspaceWatch(wake)
	native, err := app.WatchTree(root, nil, w.nudge)
	if native == nil {
		return nil, err
	}
	w.start(native)
	return w, err
}

func newWorkspaceWatch(wake func()) *workspaceWatch {
	return &workspaceWatch{wake: wake, news: make(chan struct{}, 1), stop: make(chan struct{})}
}

func (w *workspaceWatch) start(native documentDirectoryWatch) {
	w.native = native
	w.running.Add(1)
	go w.run()
}

// nudge is the wake function of the native watch.
func (w *workspaceWatch) nudge() {
	select {
	case w.news <- struct{}{}:
	default:
	}
}

func (w *workspaceWatch) run() {
	defer w.running.Done()
	quiet := time.NewTimer(workspaceWatchQuiet)
	quiet.Stop()
	defer quiet.Stop()
	waiting := false
	var buffer []string
	for {
		select {
		case <-w.stop:
			return
		case <-w.news:
			changes := w.native.Changes(buffer)
			buffer = changes.Names
			switch w.add(changes) {
			case workspaceWakeNow:
				quiet.Stop()
				waiting = false
				w.wake()
			case workspaceWakeSoon:
				if !waiting {
					waiting = true
					quiet.Reset(workspaceWatchQuiet)
				}
			}
		case <-quiet.C:
			waiting = false
			if w.takeWake() {
				w.wake()
			}
		}
	}
}

// workspaceWake is when changes the watch took in have to reach the window.
type workspaceWake int

const (
	// workspaceWakeNone: the window is already woken, or there is nothing to read.
	workspaceWakeNone workspaceWake = iota
	workspaceWakeSoon
	workspaceWakeNow
)

// add takes in changes and says when the window has to read them.
func (w *workspaceWatch) add(changes app.DirectoryChanges) workspaceWake {
	w.mu.Lock()
	defer w.mu.Unlock()
	urgent := changes.Resync
	if changes.Resync {
		w.lose()
	}
	for _, name := range changes.Names {
		if w.resync {
			break
		}
		folder := generatedFolder(name)
		if folder == "" {
			urgent = true
		} else if w.generated >= workspaceWatchGenerated {
			name = folder
		}
		if _, repeated := w.seen[name]; repeated {
			continue
		}
		if len(w.names) >= searchEventLimit {
			w.lose()
			urgent = true
			break
		}
		if folder != "" {
			w.generated++
		}
		if w.seen == nil {
			w.seen = make(map[string]struct{})
		}
		w.seen[name] = struct{}{}
		w.names = append(w.names, name)
	}
	switch {
	case w.woken || len(w.names) == 0 && !w.resync:
		return workspaceWakeNone
	case urgent:
		w.woken = true
		return workspaceWakeNow
	default:
		return workspaceWakeSoon
	}
}

// lose drops the names, which no longer tell everything that changed.
func (w *workspaceWatch) lose() {
	w.names, w.seen, w.generated, w.resync = nil, nil, 0, true
}

// takeWake reports whether the window has changes to read and was not woken for them yet.
func (w *workspaceWatch) takeWake() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.woken || len(w.names) == 0 && !w.resync {
		return false
	}
	w.woken = true
	return true
}

// Changes returns what changed since the previous call and forgets it. A name that is a folder
// the plugins hide can stand for any change inside it.
func (w *workspaceWatch) Changes([]string) app.DirectoryChanges {
	w.mu.Lock()
	defer w.mu.Unlock()
	changes := app.DirectoryChanges{Names: w.names, Resync: w.resync}
	w.names, w.generated, w.resync, w.woken = nil, 0, false, false
	clear(w.seen)
	return changes
}

// Close ends the native watch. The wake function is not called afterwards.
func (w *workspaceWatch) Close() {
	w.once.Do(func() {
		w.native.Close()
		close(w.stop)
	})
	w.running.Wait()
}

// generatedBuildPaths selects the changed paths inside hidden folders that can concern the
// builds of p. Core looks for builds outside those folders only, so a path matters when a build
// names a file or a folder inside the same hidden folder: an included build, a linked module, or
// a file it syncs with. lost reports that one of them may be among the changes that only the
// folder stands for.
func (p *project) generatedBuildPaths(names []string) (relevant []string, lost bool) {
	if len(names) == 0 {
		return nil, false
	}
	known := make(map[string]struct{})
	note := func(rel string) {
		if folder := generatedFolder(normalizeWatchRelPath(rel)); folder != "" {
			known[folder] = struct{}{}
		}
	}
	for _, instance := range p.build.instances {
		note(instance.Root)
		for _, module := range instance.presentModuleRoots {
			note(module)
		}
	}
	for _, roots := range p.build.linkedRoots {
		for _, root := range roots {
			note(root)
		}
	}
	for file := range p.build.syncWatchPaths {
		note(file)
	}
	if len(known) == 0 {
		return nil, false
	}
	for _, name := range names {
		folder := generatedFolder(path.Clean(name))
		if _, ok := known[folder]; !ok {
			continue
		}
		relevant = append(relevant, name)
		lost = lost || name == folder
	}
	return relevant, lost
}
