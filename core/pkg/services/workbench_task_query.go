package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

type workbenchQueryStore interface {
	WorkbenchQuerySnapshot(context.Context, bool) (int64, []common.WorkbenchQueryScope, []common.WorkbenchTask, error)
}

func (s *Service) QueryWorkbenchTasks(ctx context.Context, input common.WorkbenchTaskQuery) (common.WorkbenchTaskQueryResult, error) {
	return s.queryWorkbenchTasks(ctx, input, time.Now)
}

func (s *Service) queryWorkbenchTasks(ctx context.Context, input common.WorkbenchTaskQuery, now func() time.Time) (common.WorkbenchTaskQueryResult, error) {
	var empty common.WorkbenchTaskQueryResult
	store, ok := s.store.(workbenchQueryStore)
	if !ok {
		return empty, common.Err("INTERNAL", "Workbench query storage unavailable")
	}
	zone, err := time.LoadLocation(input.Timezone)
	if err != nil || input.Timezone == "" || input.Timezone == "Local" {
		return empty, common.Err("INVALID_ARGUMENT", "An IANA workspace timezone is required")
	}
	if err := validateWorkbenchQuery(input); err != nil {
		return empty, err
	}
	if strings.TrimSpace(input.ListQuery) == "" {
		input.ListQuery = ""
	}
	syntax, err := parseWorkbenchTaskSyntax(input.QuerySyntax)
	if err != nil {
		return empty, err
	}
	listSyntax, err := parseTaskSyntax(input.ListQuery, true)
	if err != nil {
		return empty, err
	}
	directory, err := workbenchQueryFields(input.Fields)
	if err != nil {
		return empty, err
	}
	program, err := s.workbenchQueryPrograms.compile(input.Expression, input.Fields)
	if err != nil {
		return empty, err
	}
	calendar := workbenchQueryCalendar(now(), zone)
	date := calendar["today"].(string)
	if input.AsOfDate != "" && input.AsOfDate != date {
		return empty, staleWorkbenchQuery()
	}
	revision, sources, err := readWorkbenchQueryBoundary(ctx, store)
	if err != nil {
		return empty, err
	}
	if input.RequiredRevision != 0 && input.RequiredRevision != revision {
		return empty, staleWorkbenchQuery()
	}
	token := workbenchQueryToken(input, revision, sources, date)
	if input.PageToken != "" && input.PageToken != token {
		return empty, staleWorkbenchQuery()
	}
	prepared, err := s.workbenchQueryProjections.load(ctx, store, revision, sources, input, directory, zone)
	if err != nil {
		return empty, err
	}
	result, queryErr := calculateWorkbenchQuery(ctx, input, program, syntax, listSyntax, calendar, prepared)
	latest, currentSources, _, err := store.WorkbenchQuerySnapshot(ctx, true)
	if err != nil {
		return empty, err
	}
	if latest != revision || now().In(zone).Format(time.DateOnly) != date ||
		workbenchQueryToken(input, latest, currentSources, date) != token {
		return empty, staleWorkbenchQuery()
	}
	if queryErr != nil {
		return empty, queryErr
	}
	result.Revision, result.AsOfDate, result.PageToken = revision, date, token
	return result, nil
}

func staleWorkbenchQuery() error {
	return common.Err("STALE_REVISION", "Task snapshot, workspace date, or query settings changed. Restart at offset zero.")
}

func validateWorkbenchQuery(input common.WorkbenchTaskQuery) error {
	if input.Limit < 0 || input.Limit > 100 || input.Offset < 0 || input.RequiredRevision < 0 || utf8.RuneCountInString(input.Expression) > 16384 || utf8.RuneCountInString(input.QuerySyntax) > 16384 {
		return common.Err("INVALID_ARGUMENT", "Invalid task query limits")
	}
	if utf8.RuneCountInString(input.ListQuery) > 16384 {
		return common.Err("INVALID_ARGUMENT", "Invalid task query limits")
	}
	if input.Offset > 0 && (input.RequiredRevision == 0 || input.AsOfDate == "" || input.PageToken == "") {
		return common.Err("INVALID_ARGUMENT", "Continuation requires required_revision, as_of_date and page_token")
	}
	if input.AsOfDate != "" {
		if _, err := time.Parse(time.DateOnly, input.AsOfDate); err != nil {
			return common.Err("INVALID_ARGUMENT", "as_of_date must use YYYY-MM-DD")
		}
	}
	for _, state := range input.States {
		if !validWorkbenchState(state) {
			return common.Err("INVALID_ARGUMENT", "Invalid task status: "+state)
		}
	}
	for _, source := range input.SourceIDs {
		if source == "" || strings.TrimSpace(source) != source {
			return common.Err("INVALID_ARGUMENT", "Source constraints require stable scope IDs")
		}
	}
	if (input.IssueRepository == "") != (input.IssueNumber == "") {
		return common.Err("INVALID_ARGUMENT", "Issue lookup requires both repository and issue number")
	}
	if input.IssueRepository != "" {
		if _, ok := integrations.GitHubRepositoryParts(input.IssueRepository); !ok {
			return common.Err("INVALID_ARGUMENT", "Issue repository must use owner/repository form")
		}
	}
	if input.IssueNumber != "" {
		number, err := strconv.ParseUint(input.IssueNumber, 10, 64)
		if err != nil || number == 0 || strconv.FormatUint(number, 10) != input.IssueNumber {
			return common.Err("INVALID_ARGUMENT", "Issue number must be a positive canonical integer")
		}
	}
	if strings.TrimSpace(input.StableSourceID) != input.StableSourceID {
		return common.Err("INVALID_ARGUMENT", "Stable source ID must not contain surrounding whitespace")
	}
	return nil
}

func workbenchQueryCalendar(now time.Time, zone *time.Location) map[string]any {
	year, month, day := now.In(zone).Date()
	// Use UTC for date arithmetic after resolving the current local calendar day.
	today := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	week := today.AddDate(0, 0, -(int(today.Weekday())+6)%7)
	return map[string]any{
		"today": today.Format(time.DateOnly), "tomorrow": today.AddDate(0, 0, 1).Format(time.DateOnly),
		"week_start": week.Format(time.DateOnly), "next_week_start": week.AddDate(0, 0, 7).Format(time.DateOnly),
		"seven_days_end": today.AddDate(0, 0, 7).Format(time.DateOnly),
	}
}

func workbenchQueryToken(input common.WorkbenchTaskQuery, revision int64, sources []common.WorkbenchQueryScope, date string) string {
	input.Limit, input.Offset, input.RequiredRevision, input.AsOfDate, input.PageToken = 0, 0, 0, "", ""
	raw, _ := json.Marshal([]any{workbenchQueryEnvironment, input, revision, sources, date})
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func prepareWorkbenchQuery(ctx context.Context, input common.WorkbenchTaskQuery, directory map[string]common.WorkbenchQueryFieldInfo, zone *time.Location,
	sources []common.WorkbenchQueryScope, tasks []common.WorkbenchTask,
) (*workbenchPreparedQuery, error) {
	prepared := &workbenchPreparedQuery{directory: directory, sourceVersions: make(map[string]int64, len(sources)),
		sourceKinds: make(map[string]string, len(sources))}
	sourceByID := make(map[string]common.WorkbenchConnection, len(sources))
	for _, source := range sources {
		sourceByID[source.ID] = source.WorkbenchConnection
		prepared.sourceVersions[source.ID] = source.Version
		prepared.sourceKinds[source.ID] = source.Kind
	}
	connectors := make(map[string]WorkbenchConnector)
	for _, connector := range WorkbenchConnectors() {
		connectors[connector.Kind] = connector
	}
	connectors["github-issues"] = WorkbenchConnector{SearchAliases: connectors[common.WorkbenchGitHubRepository].SearchAliases}
	// The catalog reflects the visible summary snapshot, independent of the query
	// and sample constraints. Field capabilities never require a detail read.
	catalog := make(map[string]map[string]common.WorkbenchQueryFieldInfo)
	for _, source := range sources {
		catalog[source.ID] = make(map[string]common.WorkbenchQueryFieldInfo)
		for _, key := range connectors[source.Kind].nativeProjectionFields() {
			catalog[source.ID][key] = queryFieldInfo("native.", key, key, workbenchSearchFieldType(key))
		}
	}
	nativeByTask := make([]map[string]queryNativeValue, len(tasks))
	for i, task := range tasks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, visible := sourceByID[task.ConnectionID]; !visible {
			continue
		}
		nativeByTask[i] = workbenchQueryNative(task, connectors[task.Kind])
		for key, raw := range nativeByTask[i] {
			fields := catalog[task.ConnectionID]
			if existing, ok := fields[key]; !ok || (existing.Type != raw.kind && raw.reason == "") {
				kind := raw.kind
				if ok {
					kind = "text"
				}
				fields[key] = queryFieldInfo("native.", key, key, kind)
			}
		}
	}
	prepared.sources = make([]common.WorkbenchQuerySource, 0, len(sources))
	for _, source := range sources {
		info := common.WorkbenchQuerySource{ID: source.ID, Name: source.Name, NativeFields: []common.WorkbenchQueryFieldInfo{}}
		for _, key := range slices.Sorted(maps.Keys(catalog[source.ID])) {
			field := catalog[source.ID][key]
			info.NativeFields = append(info.NativeFields, field)
			if existing, found := directory[field.ID]; found && existing.Type != field.Type {
				field = queryFieldInfo("native.", key, key, "text")
			}
			directory[field.ID] = field
		}
		prepared.sources = append(prepared.sources, info)
	}
	for _, id := range slices.Sorted(maps.Keys(directory)) {
		prepared.fields = append(prepared.fields, directory[id])
	}
	prepared.rows = make([]workbenchPreparedRow, 0, len(tasks))
	for i, task := range tasks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		source, visible := sourceByID[task.ConnectionID]
		if !visible {
			continue
		}
		native := nativeByTask[i]
		for key, descriptor := range catalog[source.ID] {
			if _, found := native[key]; !found {
				native[key] = queryNativeValue{kind: descriptor.Type}
			}
		}
		projected := projectWorkbenchQueryTask(task, source, native, input.Fields, zone)
		prepared.rows = append(prepared.rows, workbenchPreparedRow{projected, source, connectors[task.Kind]})
	}
	return prepared, nil
}

func calculateWorkbenchQuery(ctx context.Context, input common.WorkbenchTaskQuery, program workbenchQueryProgram, syntax, listSyntax workbenchTaskSyntax,
	calendar map[string]any, prepared *workbenchPreparedQuery,
) (common.WorkbenchTaskQueryResult, error) {
	result := common.WorkbenchTaskQueryResult{FieldDependencies: append([]string{}, program.dependencies...)}
	display, err := validateWorkbenchQueryDisplay(input.Display, input.SliceValue, prepared.directory)
	if err != nil {
		return result, err
	}

	keyword := strings.ToLower(strings.TrimSpace(input.Keyword))
	matches := make([]common.WorkbenchQueryItem, 0)
	constraints := newWorkbenchQueryConstraints(input)
	if err := program.validateObsidianNativeReferences(prepared, constraints); err != nil {
		return result, err
	}
	for _, row := range prepared.rows {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		task := row.task.item.Task
		if !constraints.match(task, row.source) || !workbenchQueryKeyword(keyword, row.task, row.source, row.connector) {
			continue
		}
		if !syntax.match(task, row.source) || !listSyntax.matchRow(row) {
			continue
		}
		match, err := program.match(ctx, row.task, input.Fields, calendar)
		if err != nil {
			return result, err
		}
		if match {
			matches = append(matches, row.task.item)
		}
	}
	updatedDesc := syntax.updatedDesc || listSyntax.updatedDesc
	if input.ListQuery != "" && updatedDesc {
		result.SortOverride = "updated-desc"
	}
	aggregateWorkbenchQuery(&result, matches, display, input, updatedDesc)
	for i := range result.Items {
		item := &result.Items[i]
		item.Task.TargetVersion = workbenchTaskTargetVersion(item.Task)
		item.Task.ConnectionVersion = prepared.sourceVersions[item.Task.ConnectionID]
		copyWorkbenchQueryItem(item)
	}
	result.Fields = slices.Clone(prepared.fields)
	result.Sources = slices.Clone(prepared.sources)
	for i := range result.Sources {
		result.Sources[i].NativeFields = slices.Clone(result.Sources[i].NativeFields)
	}
	return result, ctx.Err()
}

type workbenchQueryConstraints struct {
	sources, states, watch, tasks          map[string]bool
	sourceID, issueRepository, issueNumber string
}

func newWorkbenchQueryConstraints(input common.WorkbenchTaskQuery) workbenchQueryConstraints {
	set := func(values []string) map[string]bool {
		result := make(map[string]bool, len(values))
		for _, value := range values {
			result[value] = true
		}
		return result
	}
	constraints := workbenchQueryConstraints{sources: set(input.SourceIDs), states: set(input.States),
		sourceID: input.StableSourceID, issueRepository: input.IssueRepository, issueNumber: input.IssueNumber}
	if input.WatchIDs != nil {
		constraints.watch = set(*input.WatchIDs)
	}
	if input.TaskIDs != nil {
		constraints.tasks = set(*input.TaskIDs)
	}
	return constraints
}

func (c workbenchQueryConstraints) match(task common.WorkbenchTask, source common.WorkbenchConnection) bool {
	state := task.State
	if !validWorkbenchState(state) {
		state = "unknown"
	}
	if c.sourceID != "" && (!isWorkbenchGitHubTask(task.Kind) || workbenchStableSourceID(task) != c.sourceID) {
		return false
	}
	if c.issueNumber != "" {
		repository := workbenchTaskRepository(task, source)
		if !isWorkbenchGitHubTask(task.Kind) || !strings.EqualFold(repository, c.issueRepository) || task.NativeID != c.issueNumber {
			return false
		}
	}
	return (len(c.sources) == 0 || c.sources[task.ConnectionID]) &&
		(len(c.states) == 0 || c.states[state]) &&
		(c.watch == nil || c.watch[task.ID]) && (c.tasks == nil || c.tasks[task.ID])
}

func workbenchTaskRepository(task common.WorkbenchTask, source common.WorkbenchConnection) string {
	if source.Repository != "" {
		return source.Repository
	}
	if repository := task.NativeFields["repository"]; repository != "" {
		return repository
	}
	if repository := task.NativeFields["repo"]; repository != "" {
		return repository
	}
	if !isWorkbenchGitHubTask(task.Kind) || task.Locator == "" {
		return ""
	}
	locator, err := url.Parse(task.Locator)
	if err != nil || locator.Scheme != "https" || !strings.EqualFold(locator.Host, "github.com") || locator.User != nil || locator.RawQuery != "" || locator.Fragment != "" || locator.RawPath != "" {
		return ""
	}
	parts := strings.Split(locator.Path, "/")
	if len(parts) != 5 || parts[0] != "" || parts[3] != "issues" || parts[4] != task.NativeID {
		return ""
	}
	repository := parts[1] + "/" + parts[2]
	if _, ok := integrations.GitHubRepositoryParts(repository); !ok {
		return ""
	}
	return repository
}

func isWorkbenchGitHubTask(kind string) bool {
	return kind == "github-issues" || kind == common.WorkbenchGitHubIssues || kind == common.WorkbenchGitHubRepository
}

func workbenchStableSourceID(task common.WorkbenchTask) string {
	if task.NativeFields["issue_id"] != "" {
		return task.NativeFields["issue_id"]
	}
	key, _, _ := strings.Cut(task.SourceKey, "\x00")
	if task.Kind == common.WorkbenchGitHubRepository {
		if id, ok := strings.CutPrefix(key, "issue:"); ok {
			return id
		}
	}
	return key
}

func workbenchQueryKeyword(keyword string, task queryTask, source common.WorkbenchConnection, connector WorkbenchConnector) bool {
	if keyword == "" {
		return true
	}
	t := task.item.Task
	values := []string{t.Title}
	values = append(values, task.item.Fields["task.labels"].Values...)
	values = append(values, t.Labels...)
	values = append(values, t.Assignees...)
	if t.Kind != common.WorkbenchObsidianTasks {
		values = append(values, t.NativeID, t.Locator, source.ID, source.Name, source.Kind, connector.Name)
		values = append(values, connector.SearchAliases...)
		for _, value := range task.native {
			values = append(values, value)
		}
	}
	return slices.ContainsFunc(values, func(value string) bool {
		return strings.Contains(strings.ToLower(value), keyword)
	})
}
