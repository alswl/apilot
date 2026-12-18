package dal

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
)

func (s *Store) ReserveWorkbenchUsage(ctx context.Context, id string, start int64, provider, model, purpose, conversation string) error {
	// Resolve the foreign key in the same statement as the insert. A concurrent
	// conversation delete leaves a detached observation without a stale ID.
	_, err := s.db.ExecContext(ctx, `INSERT INTO workbench_usage_model_requests
		(id,started_at_ms,provider,model,purpose,conversation_id,had_conversation,dispatch)
		VALUES (?,?,?,?,?,(SELECT id FROM workbench_assistant_conversations WHERE id=?),? <> '','pending')`,
		id, start, provider, model, purpose, conversation, conversation)
	return err
}

func (s *Store) FinishWorkbenchUsage(ctx context.Context, id string, finish int64, usage common.WorkbenchProviderUsage) error {
	_, err := s.db.ExecContext(ctx, `UPDATE workbench_usage_model_requests
		SET finished_at_ms=?,dispatch=?,outcome=?,input_tokens=?,output_tokens=?
		WHERE id=? AND dispatch='pending'`, finish, usage.Dispatch, usage.Outcome, usage.Input, usage.Output, id)
	return err
}

type usageKey struct {
	kind, a, b, c string
}

type usageSample struct {
	total, count int64
}

func (s *usageSample) add(value *int64) error {
	if value == nil {
		return nil
	}
	if *value > math.MaxInt64-s.total {
		return errors.New("usage subtotal exceeds supported range")
	}
	s.total += *value
	s.count++
	return nil
}

func (s usageSample) result() common.WorkbenchUsageSamples {
	out := common.WorkbenchUsageSamples{Known: s.count}
	if s.count > 0 {
		out.Total = &s.total
	}
	return out
}

type usageObservation struct {
	start                   time.Time
	key                     usageKey
	dispatch, status        string
	input, output, duration *int64
	requests, changed       int64
	complete                bool
}

type usageTotals struct {
	requests, unknown, runs, success, failed, running, noChanges, partial int64
	input, output, duration, syncRequests                                 usageSample
}

func (t *usageTotals) add(row usageObservation) error {
	if row.dispatch != "" {
		if row.dispatch == "confirmed" {
			t.requests++
			if err := t.input.add(row.input); err != nil {
				return err
			}
			return t.output.add(row.output)
		}
		t.unknown++
		return nil
	}
	t.runs++
	switch row.status {
	case "success":
		t.success++
		if row.changed == 0 {
			t.noChanges++
		}
	case "running":
		t.running++
	default:
		t.failed++
	}
	if row.complete {
		if err := t.syncRequests.add(&row.requests); err != nil {
			return err
		}
	} else {
		t.partial++
	}
	return t.duration.add(row.duration)
}

func (t usageTotals) metrics(view string, from, to, since time.Time) common.WorkbenchUsageMetrics {
	if view == "sync" {
		requests := t.syncRequests.result()
		return common.WorkbenchUsageMetrics{
			Coverage: "retained_records_only", Requests: requests.Total,
			Sync: &common.WorkbenchUsageSync{Runs: t.runs, Success: t.success, Failed: t.failed,
				Running: t.running, NoChanges: t.noChanges, PartialRuns: t.partial,
				RequestsKnownRuns: requests.Known, DurationMS: t.duration.result()},
		}
	}
	input, output := t.input.result(), t.output.result()
	out := common.WorkbenchUsageMetrics{Coverage: "none", InputTokens: &input, OutputTokens: &output}
	if to.After(since) {
		out.Coverage = "complete"
		if from.Before(since) {
			out.Coverage = "partial"
		}
		out.Requests, out.DispatchUnknown = &t.requests, &t.unknown
	}
	return out
}

type usageSeries struct {
	totals usageTotals
	days   map[time.Time]usageTotals
}

func (s *usageSeries) add(row usageObservation) error {
	day := row.start.UTC().Truncate(24 * time.Hour)
	totals := s.days[day]
	if err := totals.add(row); err != nil {
		return err
	}
	s.days[day] = totals
	return s.totals.add(row)
}

func (s usageSeries) daily(view string, from, to, since time.Time) []common.WorkbenchUsageDay {
	days := make([]common.WorkbenchUsageDay, 0, 90)
	for day := from.Truncate(24 * time.Hour); day.Before(to); day = day.AddDate(0, 0, 1) {
		start, end := day, day.AddDate(0, 0, 1)
		if start.Before(from) {
			start = from
		}
		if end.After(to) {
			end = to
		}
		days = append(days, common.WorkbenchUsageDay{Day: day.Format(time.DateOnly), Metrics: s.days[day].metrics(view, start, end, since)})
	}
	return days
}

func (s *Store) WorkbenchUsage(ctx context.Context, q common.WorkbenchUsageQuery, from, to time.Time) (common.WorkbenchUsage, error) {
	out := common.WorkbenchUsage{View: q.View, From: from, To: to, Timezone: "UTC", Groups: []common.WorkbenchUsageGroup{}}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()

	var since time.Time
	if q.View != "sync" {
		var ms int64
		if err := tx.QueryRowContext(ctx, "SELECT model_capture_since_ms FROM workbench_usage_coverage WHERE id=1").Scan(&ms); err != nil {
			return out, err
		}
		since = time.UnixMilli(ms).UTC()
		out.ModelCaptureSince = &since
	}

	all := usageSeries{days: make(map[time.Time]usageTotals)}
	groups := make(map[usageKey]*usageSeries)
	add := func(row usageObservation) error {
		if row.start.Before(from) || !row.start.Before(to) {
			return nil
		}
		group := groups[row.key]
		if group == nil {
			group = &usageSeries{days: make(map[time.Time]usageTotals)}
			groups[row.key] = group
		}
		if err := group.add(row); err != nil {
			return err
		}
		return all.add(row)
	}
	if q.View == "sync" {
		err = readSyncUsage(ctx, tx, q, from, to, add)
	} else {
		err = readModelUsage(ctx, tx, q.View, from, to, add)
	}
	if err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, err
	}

	out.Totals = all.totals.metrics(q.View, from, to, since)
	out.Coverage = out.Totals.Coverage
	out.Days = all.daily(q.View, from, to, since)
	keys := make([]usageKey, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b usageKey) int {
		return cmp.Or(strings.Compare(a.kind, b.kind), strings.Compare(a.a, b.a), strings.Compare(a.b, b.b), strings.Compare(a.c, b.c))
	})
	out.TotalGroups = len(keys)
	keys = keys[min(q.Offset, len(keys)):]
	keys = keys[:min(q.Limit, len(keys))]
	for _, key := range keys {
		series := groups[key]
		group := common.WorkbenchUsageGroup{Kind: key.kind,
			Totals: series.totals.metrics(q.View, from, to, since), Days: series.daily(q.View, from, to, since)}
		switch q.View {
		case "models":
			group.Provider, group.Model = key.a, key.b
		case "sessions":
			group.ConversationID = key.a
		case "sync":
			group.ConnectorID, group.ConnectionID, group.ScopeID = key.a, key.b, key.c
		}
		out.Groups = append(out.Groups, group)
	}
	return out, nil
}

func readModelUsage(ctx context.Context, tx *sql.Tx, view string, from, to time.Time, add func(usageObservation) error) error {
	rows, err := tx.QueryContext(ctx, `SELECT started_at_ms, provider, model, conversation_id, had_conversation,
		dispatch, input_tokens, output_tokens FROM workbench_usage_model_requests
		WHERE started_at_ms>=? AND started_at_ms<=? AND dispatch<>'not_sent'`, from.UnixMilli(), to.UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var row usageObservation
		var ms int64
		var provider, model string
		var conversation *string
		var hadConversation bool
		if err := rows.Scan(&ms, &provider, &model, &conversation, &hadConversation, &row.dispatch, &row.input, &row.output); err != nil {
			return err
		}
		row.start = time.UnixMilli(ms).UTC()
		switch {
		case view == "models":
			row.key = usageKey{kind: "model", a: provider, b: model}
		case conversation != nil:
			row.key = usageKey{kind: "conversation", a: *conversation}
		case hadConversation:
			row.key.kind = "deleted"
		default:
			row.key.kind = "unassigned"
		}
		if err := add(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

func readSyncUsage(ctx context.Context, tx *sql.Tx, q common.WorkbenchUsageQuery, from, to time.Time, add func(usageObservation) error) error {
	filters := q.WorkbenchSyncQuery
	// SQLite julianday rounds sub-millisecond timestamps. Use it only as a
	// coarse prefilter and apply the exact half-open interval to parsed times.
	filters.From, filters.To = from.Add(-time.Second).Format(time.RFC3339Nano), to.Add(time.Second).Format(time.RFC3339Nano)
	rows, err := tx.QueryContext(ctx, `SELECT p.connector_id,p.id,r.scope_id,r.started_at,r.status,r.changed,
		r.duration_ms,r.requests,r.usage_complete`+connectorRunFrom+connectorRunFilter, connectorRunArgs(filters)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var row usageObservation
		var started, scope string
		row.key.kind = q.GroupBy
		if err := rows.Scan(&row.key.a, &row.key.b, &scope, &started, &row.status, &row.changed,
			&row.duration, &row.requests, &row.complete); err != nil {
			return err
		}
		if q.GroupBy == "scope" {
			row.key.c = scope
		}
		row.start, err = time.Parse(time.RFC3339Nano, started)
		if err != nil {
			row.start, err = time.Parse(time.DateOnly, started)
			if err != nil {
				return err
			}
		}
		if err := add(row); err != nil {
			return err
		}
	}
	return rows.Err()
}
