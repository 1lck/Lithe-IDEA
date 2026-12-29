package library

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// Every file of an agent is kept in backups/<owner> before it is changed: once as it was before the
// first change (baseline), and before each change (history). An owner is an agent or a skill.
//
//	record.json                what is kept of each file, by its backup ID
//	baseline/<file>            what a restore puts back
//	history/<time>-…-<file>    the last changes
//	created-directories.json   the directories that were made for the files
//	replaced/                  the version of a skill the last reinstall replaced
//
// The names are digests, so that no name of a plugin becomes a path.

const (
	backupsDirectory = "backups"
	recordFile       = "record.json"
	createdFile      = "created-directories.json"
	replacedSkill    = "replaced"
	// absentSuffix marks the history of a file that was not there, removedMark a file that was removed.
	absentSuffix = ".absent"
	removedMark  = "removed"
	maxHistory   = 20
)

type fileRecord struct {
	// Existed says whether there was a file before the first change.
	Existed   bool  `json:"existed"`
	SavedAtMs int64 `json:"savedAtMs"`
	// Written is the digest of what was last written, or removedMark.
	Written string `json:"written"`
}

type backupRecord struct {
	Version int                   `json:"version"`
	Files   map[string]fileRecord `json:"files"`
}

// contentMark is what tells contents apart, nil being no file.
func contentMark(data []byte) string {
	if data == nil {
		return removedMark
	}
	return digest(data)
}

func backupName(id string) string { return digest([]byte(id))[:32] }

func (at *place) backupsOf(owner string) string {
	return filepath.Join(at.directory, backupsDirectory, backupName(owner))
}

func baselineOf(directory, id string) string {
	return filepath.Join(directory, "baseline", backupName(id))
}

// loadBackups are the files kept in directory, empty when there are none or the record is broken.
func loadBackups(directory string) map[string]fileRecord {
	var record backupRecord
	if ok, err := readJSON(filepath.Join(directory, recordFile), &record); !ok || err != nil || record.Version != 0 || record.Files == nil {
		return map[string]fileRecord{}
	}
	return record.Files
}

func storeBackups(directory string, files map[string]fileRecord) error {
	path := filepath.Join(directory, recordFile)
	if len(files) > 0 {
		return writeJSON(path, backupRecord{Files: files})
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// taken is a backup of one file made for a change of it.
type taken struct {
	library       *Library
	directory, id string
	// before is the record of the file before, nil without one; baseline is set when this change made it.
	before            *fileRecord
	baseline, history string
}

// backUp keeps original before a file is changed to edited. A nil original is no file, a nil edited
// one that is removed.
func (l *Library) backUp(at *place, owner, id string, original, edited []byte) (*taken, error) {
	directory := at.backupsOf(owner)
	files := loadBackups(directory)
	if len(files) == 0 {
		l.remove(filepath.Join(directory, createdFile))
	}
	made := &taken{library: l, directory: directory, id: id}
	file, known := files[id]
	if known {
		before := file
		made.before = &before
	} else {
		file = fileRecord{Existed: original != nil, SavedAtMs: time.Now().UnixMilli()}
		if original != nil {
			made.baseline = baselineOf(directory, id)
			if err := writePrivate(made.baseline, original); err != nil {
				return nil, err
			}
		}
	}
	var err error
	if made.history, err = l.keepHistory(directory, backupName(id), original); err == nil {
		file.Written = contentMark(edited)
		files[id] = file
		err = storeBackups(directory, files)
	}
	if err != nil {
		made.forget()
		return nil, err
	}
	return made, nil
}

func (t *taken) forget() {
	for _, path := range []string{t.baseline, t.history} {
		if path != "" {
			t.library.remove(path)
		}
	}
}

// undo takes the backup of a file back that was not changed after all.
func (t *taken) undo() {
	files := loadBackups(t.directory)
	if delete(files, t.id); t.before != nil {
		files[t.id] = *t.before
	}
	t.library.leftBehind(storeBackups(t.directory, files))
	t.forget()
}

// write writes the file the backup is of. It takes note of the directories it has to make.
func (t *taken) write(path string, data []byte) error {
	var made []string
	for parent := filepath.Dir(path); !exists(parent); parent = filepath.Dir(parent) {
		made = append(made, parent)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if len(made) > 0 {
		created, noted := createdIn(t.directory), []string(nil)
		for _, directory := range made {
			noted = append(noted, directoryMark(directory))
		}
		if err := writeJSON(filepath.Join(t.directory, createdFile), slices.Concat(created, noted)); err != nil {
			return err
		}
	}
	return replaceFile(path, data)
}

func createdIn(directory string) []string {
	var created []string
	if ok, err := readJSON(filepath.Join(directory, createdFile), &created); !ok || err != nil {
		return nil // the directories stay with the user then
	}
	return created
}

func directoryMark(path string) string {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}
	return digest([]byte(real))
}

// removeCreated removes the empty directories above path that were made for it.
func removeCreated(directory, path string) {
	created := createdIn(directory)
	for parent := filepath.Dir(path); slices.Contains(created, directoryMark(parent)); parent = filepath.Dir(parent) {
		if os.Remove(parent) != nil {
			return // something of the user is in it
		}
	}
}

// revert puts the file back as it was before the change, for a later step that failed. Nobody else
// may have changed it.
func (t *taken) revert(path string, original []byte) error {
	files := loadBackups(t.directory)
	now, err := readFile(path, maxConfigurationFile)
	if err != nil {
		return readRefused(err)
	}
	if files[t.id].Written != contentMark(now) {
		return fileChanged()
	}
	if original != nil {
		err = replaceFile(path, original)
	} else if err = os.Remove(path); err == nil {
		removeCreated(t.directory, path)
	}
	if err != nil {
		return writeFailed()
	}
	t.undo()
	return nil
}

func writePrivate(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

var historyCount atomic.Uint64

// keepHistory adds an entry and drops the oldest ones. The names sort by time.
func (l *Library) keepHistory(directory, name string, data []byte) (string, error) {
	history := filepath.Join(directory, "history")
	if err := os.MkdirAll(history, 0o700); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(history)
	if err != nil {
		return "", err
	}
	// A new entry comes after the others, even when the clock went back.
	now := time.Now().UnixMilli()
	for _, entry := range entries {
		stamp, _, _ := strings.Cut(entry.Name(), "-")
		if last, err := strconv.ParseInt(stamp, 10, 64); err == nil && last >= now {
			now = last + 1
		}
	}
	if data == nil {
		name += absentSuffix
	}
	path := filepath.Join(history, fmt.Sprintf("%016d-%010d-%06d-%s", now, os.Getpid(), historyCount.Add(1)%1_000_000, name))
	if err := writePrivate(path, data); err != nil {
		l.remove(path)
		return "", err
	}
	for i := range max(0, len(entries)+1-maxHistory) {
		l.remove(filepath.Join(history, entries[i].Name()))
	}
	return path, nil
}

func sameContent(a, b []byte) bool { return (a == nil) == (b == nil) && bytes.Equal(a, b) }

// original is the file as it was before the first change, nil when there was none.
func (f fileRecord) original(directory, id string) ([]byte, error) {
	if !f.Existed {
		return nil, nil
	}
	data, err := readFile(baselineOf(directory, id), maxConfigurationFile)
	if err == nil && data == nil {
		err = os.ErrNotExist
	}
	return data, err
}

// kept is a backed-up file with what is there now. It is restored when it already is as it was before
// the first change, and changed when somebody else changed it since.
type kept struct {
	id, path          string
	current, original []byte
	restored, changed bool
}

func compare(directory, id, path string, file fileRecord) (kept, error) {
	real, err := realFile(path)
	if err != nil {
		return kept{}, err
	}
	current, err := readFile(real, maxConfigurationFile)
	original, lost := file.original(directory, id)
	if err := errors.Join(err, lost); err != nil {
		return kept{}, err
	}
	restored := sameContent(current, original)
	return kept{id, real, current, original, restored, !restored && contentMark(current) != file.Written}, nil
}

// backup tells about the backups of an agent, nil for none.
func (to *target) backup() *agents.ConfigBackup {
	directory := to.at.backupsOf(to.agent.Key)
	var answer *agents.ConfigBackup
	for id, file := range loadBackups(directory) {
		if answer == nil {
			answer = &agents.ConfigBackup{CanSkipUnresolved: true, SavedAtMs: file.SavedAtMs}
		}
		answer.SavedAtMs = min(answer.SavedAtMs, file.SavedAtMs)
		if path := to.backupPath(id); path != "" {
			found, err := compare(directory, id, path, file)
			answer.ModifiedSince = answer.ModifiedSince || err != nil || found.changed
		}
	}
	return answer
}

func restoreFailed() error {
	return agents.Refuse(coreapi.CodePermissionDenied, "agentProviders.restoreFailed", "The configuration file could not be restored from its backup.")
}

func backupFailed() error {
	return agents.Refuse(coreapi.CodePermissionDenied, "agentLibrary.backupFailed", "The file could not be backed up, so it was not changed.")
}

type restoreRequest struct {
	Agent string `json:"agent"`
	agents.RestoreOptions
}

// restore puts back the files of an agent as they were before the first change. It looks at all of them
// before it touches one, and one that was interrupted can be asked for again.
func (l *Library) restore(at *place, asked restoreRequest) (answer agents.ConfigRestored, err error) {
	agent, err := l.agent(asked.Agent)
	if err != nil {
		return answer, err
	}
	to := at.target(agent)
	l.renaming.RLock()
	defer l.renaming.RUnlock()
	defer l.activation(agent.Key)()
	l.writing.Lock()
	defer l.writing.Unlock()
	directory := at.backupsOf(agent.Key)
	files := loadBackups(directory)
	if len(files) == 0 {
		return answer, agents.Refuse(coreapi.CodeEntryNotFound, "agentProviders.noBackup", "Lithe has no backup of this agent's configuration to restore.")
	}
	var targets []kept
	answer.SkippedBackupIDs = []string{}
	for _, id := range slices.Sorted(maps.Keys(files)) {
		path := to.backupPath(id)
		if path == "" {
			if !asked.SkipUnresolved {
				return answer, restoreFailed()
			}
			answer.SkippedBackupIDs = append(answer.SkippedBackupIDs, id)
			continue
		}
		found, err := compare(directory, id, path, files[id])
		if err != nil {
			return answer, restoreFailed()
		}
		if found.changed && !asked.DiscardLaterChanges {
			return answer, agents.Refuse(coreapi.CodeInvalidRequest, "agentProviders.changedSinceApply",
				"The configuration file changed after Lithe's last change; restoring would discard that.")
		}
		targets = append(targets, found)
	}
	for _, file := range targets {
		if !file.restored {
			if now, err := readFile(file.path, maxConfigurationFile); err != nil || !sameContent(now, file.current) {
				return answer, restoreFailed()
			}
			if _, err := l.keepHistory(directory, backupName(file.id), file.current); err != nil {
				return answer, restoreFailed()
			}
		}
		if to.instructions != "" && file.id == to.backupID(to.instructions, instructionsBackup) {
			// Otherwise the next save would write the library's text into the restored file again.
			unfollowed, err := at.stopFollowing(agent.Key)
			if err != nil {
				return answer, restoreFailed()
			}
			answer.Unfollowed = unfollowed
		}
		if !file.restored && file.original != nil {
			if os.MkdirAll(filepath.Dir(file.path), 0o755) != nil || replaceFile(file.path, file.original) != nil {
				return answer, restoreFailed()
			}
		} else if !file.restored && os.Remove(file.path) != nil {
			return answer, restoreFailed()
		}
		if file.original == nil {
			removeCreated(directory, file.path)
		}
		delete(files, file.id)
		if storeBackups(directory, files) != nil {
			return answer, restoreFailed()
		}
		l.remove(baselineOf(directory, file.id))
	}
	// The files whose place is not known any more go into the history, where they can still be found.
	for _, id := range answer.SkippedBackupIDs {
		original, err := files[id].original(directory, id)
		if err == nil {
			_, err = l.keepHistory(directory, "skipped-"+backupName(id), original)
		}
		if delete(files, id); cmp.Or(err, storeBackups(directory, files)) != nil {
			return answer, restoreFailed()
		}
		l.remove(baselineOf(directory, id))
	}
	l.remove(filepath.Join(directory, createdFile))
	answer.RestoredCount, answer.Restored = len(targets), len(targets) > 0
	return answer, nil
}
