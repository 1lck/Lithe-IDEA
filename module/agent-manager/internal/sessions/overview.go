package sessions

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"maps"
	"math"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

// Calendar is the local days of the user. TodayMs is the start of the day that still changes.
type Calendar struct {
	TodayMs int64
	// InitialOffset is in seconds east of UTC, until the first of Offsets, which are in order.
	InitialOffset int
	Offsets       []CalendarOffset
}

// CalendarOffset is a new offset from UTC, as at a change to summer time.
type CalendarOffset struct {
	AtMs    int64 `json:"atMs"`
	Seconds int   `json:"seconds"`
}

// Valid reports whether the offsets are less than a day and in order.
func (c *Calendar) Valid() bool {
	offset := func(seconds int) bool { return -86400 < seconds && seconds < 86400 }
	return len(c.Offsets) <= 4096 && offset(c.InitialOffset) && !slices.ContainsFunc(c.Offsets, func(o CalendarOffset) bool { return !offset(o.Seconds) }) &&
		slices.IsSortedFunc(c.Offsets, func(a, b CalendarOffset) int { return cmp.Or(cmp.Compare(a.AtMs, b.AtMs), -1) })
}

// day is the local day of a time: its date, its start and the start of the next one. Changes of the
// offset make some days longer or shorter than others.
func (c *Calendar) day(at int64) (start, end int64, date string) {
	index, _ := slices.BinarySearchFunc(c.Offsets, at, func(o CalendarOffset, at int64) int {
		if o.AtMs <= at {
			return -1
		}
		return 1
	})
	offset := func(at int) int {
		if at == 0 {
			return c.InitialOffset
		}
		return c.Offsets[at-1].Seconds
	}
	midnight := func(at int64, offset int) int64 {
		return at - ((at%dayMs+int64(offset)*1000)%dayMs+dayMs)%dayMs
	}
	date = dateOf(at, offset(index))
	start = midnight(at, offset(index))
	for i := index; i > 0; i-- {
		change := c.Offsets[i-1].AtMs
		if start > change {
			break
		}
		if dateOf(change-1, offset(i-1)) != date {
			start = change
			break
		}
		start = midnight(change-1, offset(i-1))
	}
	end = midnight(at, offset(index)) + dayMs
	for _, change := range c.Offsets[index:] {
		if end < change.AtMs {
			break
		}
		if dateOf(change.AtMs, change.Seconds) != date {
			end = change.AtMs
			break
		}
		end = midnight(change.AtMs, change.Seconds) + dayMs
	}
	return start, end, date
}

// OverviewQuery asks for an overview of the calls that Filter and Select keep. Group is by hour or
// day of Calendar, and Split one of Labels.
type OverviewQuery struct {
	Filter   CallFilter
	Select   CallSelector
	Prices   *PriceTable
	Group    Grouping
	Split    string
	Calendar *Calendar
}

// Overview is the usage of the same calls in all, by Split, and by time and Split. Totals is empty
// without calls.
type Overview struct {
	Totals, Groups, Series []Summary
	Speeds                 []SpeedRank
	// CacheError is why the figures of finished days could not be kept for the next time.
	CacheError error
}

// cell adds up the calls of a day that have the same labels.
type cell struct {
	Labels labels `json:"labels"`
	Tally  *tally `json:"tally"`
	// Speeds is how many of the samples of the day are of this cell.
	Speeds int `json:"speeds,omitempty"`
}

func cellsOf(tallies map[labels]*tally) []cell {
	cells := make([]cell, 0, len(tallies))
	for _, labels := range slices.SortedFunc(maps.Keys(tallies), labels.compare) {
		cells = append(cells, cell{labels, tallies[labels], len(tallies[labels].Speeds)})
	}
	return cells
}

// usageDay is a finished day in the cache.
type usageDay struct {
	agent                   string
	start, end              int64
	prices, counts, samples []byte
}

// cells are the figures of the day, or false when they were made with other prices or are damaged.
func (d *usageDay) cells(s *Store, prices *PriceTable) ([]cell, bool) {
	var cells []cell
	if json.Unmarshal(d.counts, &cells) != nil {
		return nil, false
	}
	speeds := make([]float64, len(d.samples)/8)
	if binary.Read(bytes.NewReader(d.samples), binary.LittleEndian, speeds) != nil {
		return nil, false
	}
	for _, cell := range cells {
		if cell.Tally == nil || cell.Speeds < 0 || cell.Speeds > len(speeds) {
			return nil, false
		}
		cell.Tally.Speeds, speeds = speeds[:cell.Speeds:cell.Speeds], speeds[cell.Speeds:]
	}
	return cells, bytes.Equal(d.prices, s.priceKey(prices, cells))
}

// priceKey changes with what the cost of the cells depends on: the prices of their models, whether
// from the table or the user, and the gateways. New prices of other models change nothing.
func (s *Store) priceKey(prices *PriceTable, cells []cell) []byte {
	type used struct {
		Agent, Provider, Model string
		Price                  *ModelPrice
	}
	// The version changes with the form of the cells.
	key := struct {
		Version  int
		Priced   bool
		Gateways []string
		Aliases  []string
		Used     []used
	}{Version: 2, Priced: prices != nil}
	if marked := s.gateways.Load(); marked != nil {
		key.Gateways = slices.Sorted(maps.Keys(*marked))
	}
	if aliases := s.aliases.Load(); aliases != nil && len(aliases.exact) > 0 {
		for _, from := range slices.Sorted(maps.Keys(aliases.exact)) {
			key.Aliases = append(key.Aliases, from+"="+aliases.exact[from])
		}
	}
	if prices != nil {
		seen := map[used]bool{}
		for _, cell := range cells {
			model := used{Agent: cell.Labels.Agent, Provider: cell.Labels.Provider, Model: cell.Labels.Model}
			if !seen[model] {
				seen[model] = true
				model.Price = prices.find(model.Agent, model.Provider, model.Model)
				key.Used = append(key.Used, model)
			}
		}
	}
	text, _ := json.Marshal(key)
	sum := sha256.Sum256(text)
	return sum[:]
}

// overviewRead reads an overview in one transaction, so its figures agree.
type overviewRead struct {
	*Store
	OverviewQuery
	ctx context.Context
	tx  *sql.Tx
	// add takes the figures of some calls of a day or an hour.
	add func(time GroupKey, cell cell)
	// missing are the finished days that were not in the cache.
	missing []usageDay
}

// Overview reads an overview. It keeps the figures of finished days, so that later ones need only
// read the calls of today.
func (s *Store) Overview(ctx context.Context, query OverviewQuery) (Overview, error) {
	const failed = "Could not read the agent usage"
	if query.Calendar == nil || !query.Calendar.Valid() || query.Group.By != ByHour && query.Group.By != ByDay || !slices.Contains(Labels, query.Split) {
		return Overview{}, failure(coreapi.CodeInvalidRequest, "Invalid usage overview grouping or calendar.", "")
	}
	query.Group.Calendar = query.Calendar
	totals, split, series, models := groups{}, groups{}, groups{}, groups{}
	// It writes the missing days at the end. The transaction begins as a reading one, so it neither
	// waits for a sync nor holds it up, and only one that no sync has overtaken can write.
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Overview{}, dbError(failed, err)
	}
	defer tx.Rollback()
	read := &overviewRead{Store: s, OverviewQuery: query, ctx: ctx, tx: tx, add: func(time GroupKey, cell cell) {
		key := cell.Labels.group(query.Split)
		totals.of(GroupKey{Kind: ByAll}, GroupKey{}).merge(cell.Tally)
		split.of(key, GroupKey{}).merge(cell.Tally)
		series.of(time, key).merge(cell.Tally)
		models.of(cell.Labels.group(ByModel), GroupKey{}).merge(cell.Tally)
	}}
	if err := read.run(); err != nil {
		return Overview{}, dbError(failed, err)
	}
	overview := Overview{Totals: totals.summaries(query.Prices, true), Groups: split.summaries(query.Prices, true), Series: series.summaries(query.Prices, true), Speeds: models.ranks()}
	if len(read.missing) > 0 {
		if err := read.keep(); ctx.Err() == nil {
			overview.CacheError = dbError(writeCache, err)
		}
	}
	return overview, nil
}

func (r *overviewRead) run() error {
	text := func(rows *sql.Rows, value *string) error { return rows.Scan(value) }
	agents := slices.Clone(r.Filter.Agents)
	if len(agents) == 0 {
		var err error
		if agents, err = collect(r.ctx, r.tx, text, "SELECT DISTINCT agent FROM selected_calls"); err != nil {
			return err
		}
	}
	// What counts of a gateway's history depends on the other agents that are asked for, so its days
	// are not kept.
	gateways, err := collect(r.ctx, r.tx, text, "SELECT DISTINCT f.agent FROM sessions s JOIN files f ON f.id = s.file_id WHERE s.session_id GLOB 'gateway:?*:?*'")
	if err != nil {
		return err
	}
	// The figures of a day are kept by its labels alone, whatever was selected.
	reusable := r.Group.By == ByDay && len(r.Select.Cwds) == 0 && r.Select.Search == "" && r.Filter.SessionID == "" && len(r.Filter.SessionIDs) == 0
	slices.Sort(agents)
	for _, agent := range slices.Compact(agents) {
		if err := r.agent(agent, reusable && !slices.Contains(gateways, agent)); err != nil {
			return err
		}
	}
	return nil
}

func (r *overviewRead) agent(agent string, reusable bool) error {
	since, until := r.Filter.bounds()
	kept := map[int64]usageDay{}
	if reusable {
		days, err := collect(r.ctx, r.tx, func(rows *sql.Rows, day *usageDay) error {
			return rows.Scan(&day.start, &day.end, &day.prices, &day.counts, &day.samples)
		}, "SELECT start_ms, end_ms, CAST(prices AS BLOB), CAST(counts AS BLOB), samples FROM usage_days WHERE agent = ?1 AND start_ms >= ?2 AND end_ms <= ?3", agent, since, until)
		if err != nil {
			return err
		}
		for _, day := range days {
			kept[day.start] = day
		}
	}
	next, err := r.tx.PrepareContext(r.ctx, "SELECT MIN(started_at_ms) FROM selected_calls WHERE agent = ?1 AND started_at_ms >= ?2 AND started_at_ms < ?3")
	if err != nil {
		return err
	}
	defer next.Close()
	for from := since; from < until; {
		var at *int64
		if err := next.QueryRowContext(r.ctx, agent, from, until).Scan(&at); err != nil {
			return err
		}
		if at == nil {
			return nil
		}
		start, end, date := r.Calendar.day(*at)
		if end <= *at {
			return nil
		}
		from = end
		time := GroupKey{Kind: ByDay, Date: date}
		finished := reusable && start >= since && end <= until && end <= r.Calendar.TodayMs
		if day, ok := kept[start]; finished && ok && day.end == end {
			if cells, ok := day.cells(r.Store, r.Prices); ok {
				r.addSelected(time, cells)
				continue
			}
		}
		if err := r.day(agent, time, max(start, since), min(end, until), finished); err != nil {
			return err
		}
	}
	return nil
}

// day adds up the calls of a day, or of a part of it. It keeps a finished day.
func (r *overviewRead) day(agent string, date GroupKey, since, until int64, finished bool) error {
	filter := r.Filter
	filter.Agents, filter.SinceMs, filter.UntilMs = []string{agent}, &since, &until
	keeps := r.Select.Matcher()
	times := map[GroupKey]map[labels]*tally{}
	if err := r.eachCall(r.ctx, r.tx, filter, r.Filter.Agents, func(entry CallEntry) error {
		if !finished && !keeps(&entry) {
			return nil
		}
		time := date
		if r.Group.By == ByHour {
			time = r.Group.of(&entry)
		}
		if times[time] == nil {
			times[time] = map[labels]*tally{}
		}
		labels := labelsOf(&entry)
		if times[time][labels] == nil {
			times[time][labels] = newTally()
		}
		times[time][labels].add(&entry, r.Prices)
		return nil
	}); err != nil {
		return err
	}
	for _, time := range slices.SortedFunc(maps.Keys(times), GroupKey.compare) {
		cells := cellsOf(times[time])
		if finished {
			var samples []byte
			for _, cell := range cells {
				for _, speed := range cell.Tally.Speeds {
					samples = binary.LittleEndian.AppendUint64(samples, math.Float64bits(speed))
				}
			}
			counts, err := json.Marshal(cells)
			if err != nil {
				return err
			}
			r.missing = append(r.missing, usageDay{agent, since, until, r.priceKey(r.Prices, cells), counts, samples})
		}
		r.addSelected(time, cells)
	}
	return nil
}

func (r *overviewRead) addSelected(time GroupKey, cells []cell) {
	for _, cell := range cells {
		if r.Select.keepsLabels(cell.Labels) {
			r.add(time, cell)
		}
	}
}

func (r *overviewRead) keep() error {
	tx := &transaction{Tx: r.tx, ctx: r.ctx, statements: map[string]*sql.Stmt{}}
	for _, day := range r.missing {
		if _, err := tx.exec("DELETE FROM usage_days WHERE agent = ?1 AND start_ms < ?3 AND end_ms > ?2", day.agent, day.start, day.end); err != nil {
			return err
		}
		if day.samples == nil {
			day.samples = []byte{}
		}
		if _, err := tx.exec("INSERT INTO usage_days (agent, start_ms, end_ms, prices, counts, samples) VALUES (?1, ?2, ?3, ?4, ?5, ?6)",
			day.agent, day.start, day.end, day.prices, day.counts, day.samples); err != nil {
			return err
		}
	}
	return tx.Commit()
}
