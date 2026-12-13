package services

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

type workbenchDetailStore interface {
	RevokeWorkbenchTaskDetail(common.WorkbenchConnectorStoredScope, string, string, string) error
}

func connectorTaskCallError(err error) error {
	if _, ok := errors.AsType[*common.Error](err); ok {
		return err
	}
	return publicConnectorError(err)
}

func pendingConnectorAccess() error {
	return common.Err("FORBIDDEN", "Task source verification is pending")
}

func (s *Service) connectorTaskSendGuard(scope common.WorkbenchConnectorStoredScope, process *integrations.WorkbenchConnectorProcess, id string) func(func() error) error {
	return func(send func() error) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		current, currentProcess, err := s.readableConnectorScope(scope.ScopeID)
		if err != nil {
			return err
		}
		if id != "" {
			task, err := s.WorkbenchTask(id)
			if err != nil {
				return err
			}
			if task.SourceVerificationPending {
				return pendingConnectorAccess()
			}
		}
		if currentProcess != process || current.SnapshotVersion != scope.SnapshotVersion ||
			current.AuthGeneration != scope.AuthGeneration || current.ConfigRevision != scope.ConfigRevision || current.MappingRevision != scope.MappingRevision {
			return common.Err("STALE_REVISION", "Connector availability changed")
		}
		return send()
	}
}

func (s *Service) readableConnectorScope(id string) (common.WorkbenchConnectorStoredScope, *integrations.WorkbenchConnectorProcess, error) {
	store, err := s.managedConnectorStore()
	if err != nil {
		return common.WorkbenchConnectorStoredScope{}, nil, err
	}
	scope, err := store.WorkbenchConnectorScope(id)
	if err != nil {
		return scope, nil, err
	}
	if scope.Config.Paused || scope.AuthState != "authorized" || scope.AccessState != "available" {
		return scope, nil, common.Err("FORBIDDEN", "Connector scope is unavailable")
	}
	process, err := s.managedConnector(scope.ConnectorID)
	return scope, process, err
}

func (s *Service) WorkbenchConnectorTaskDetail(ctx context.Context, id, segment, page string, expectedScope ...string) (common.WorkbenchTaskDetail, error) {
	result := common.WorkbenchTaskDetail{TaskID: id, Segment: segment}
	switch segment {
	case "fields", "description", "comments", "attachments", "links", "history":
	case "top_fields":
		if page != "" {
			return result, common.Err("INVALID_ARGUMENT", "Task top fields do not accept a page cursor")
		}
	case "field_inventory":
		if page != "" || len(expectedScope) == 0 || expectedScope[0] == "" {
			return result, common.Err("INVALID_ARGUMENT", "Field inventory requires a scope and does not accept a page cursor")
		}
	default:
		return result, common.Err("INVALID_ARGUMENT", "Unknown detail segment")
	}
	task, err := s.WorkbenchTask(id)
	if err != nil {
		return result, err
	}
	if task.SourceVerificationPending {
		return result, pendingConnectorAccess()
	}
	if len(expectedScope) != 0 && expectedScope[0] != "" && expectedScope[0] != task.ConnectionID {
		return result, common.Err("FORBIDDEN", "Task belongs to a different scope")
	}
	result.ScopeID = task.ConnectionID
	if task.Kind == common.WorkbenchLocal || task.Kind == common.WorkbenchObsidianTasks || task.Kind == common.WorkbenchGitHubRepository || task.Kind == common.WorkbenchGitHubIssues {
		if page != "" {
			return result, common.Err("INVALID_ARGUMENT", "Task detail segment is not paginated")
		}
		result.CapturedAt = time.Now().UTC()
		result.Version = task.TargetVersion
		switch segment {
		case "field_inventory":
			result.Inventory = builtinTaskFieldInventory(task)
		case "fields":
			result.Fields = map[string]protocol.FieldValue{}
			for k, v := range task.NativeFields {
				result.Fields[k] = protocol.Value(protocol.FieldText, v)
			}
		case "description":
			result.Items = []protocol.DetailItem{{ID: "summary", Label: "Description", Text: &protocol.RichText{Format: "markdown", Content: protocol.Value(protocol.FieldText, task.Summary).Value}}}
		}
		return result, nil
	}
	// Keep live observations for one task in publication order, including
	// field omissions that do not change the account authorization generation.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	release, err := s.connectorDetailReads.lock(ctx, id)
	if err != nil {
		return result, publicConnectorError(err)
	}
	defer release()
	scope, process, err := s.readableConnectorScope(task.ConnectionID)
	if err != nil {
		return result, err
	}
	store, ok := s.store.(workbenchDetailStore)
	if !ok {
		return result, common.Err("INTERNAL", "Task detail storage unavailable")
	}
	version := task.NativeFields["source_version"]
	connector := s.registeredConnector(scope.ConnectorID)
	if connector == nil || connector.process != process {
		return result, common.Err("CONFLICT", "Connector release changed")
	}
	// Connector responses are the live evidence. Snapshot revisions bind that
	// evidence to this task and scope but cannot authorize any field.
	binding := detailCursorBinding{
		Profile: s.dir, Task: id, Source: task.SourceKey, Scope: task.ConnectionID,
		Connection: scope.ConnectionID, Connector: scope.ConnectorID, Segment: segment,
		Snapshot: task.TargetVersion, Release: connector.release.PackageDigest, Authorization: scope.AuthGeneration,
		Config: scope.ConfigRevision, Mapping: scope.MappingRevision, ScopeSnapshot: scope.SnapshotVersion,
	}
	cursor, cursorErr := decodeConnectorDetailCursor(binding, page)
	if cursorErr != nil {
		return result, cursorErr
	}
	guard := s.connectorTaskSendGuard(scope, process, id)
	var catalog protocol.FieldCatalog
	switch segment {
	case "field_inventory", "fields", "top_fields", "description":
		if segment != "top_fields" || len(connector.description.TaskTopFields) != 0 {
			catalog, err = callWorkbenchConnectorGuarded[protocol.FieldCatalog](ctx, process, common.ID(), protocol.FieldsDescribe, scope.Context, nil, guard)
		}
	}
	mappedDescription := ""
	if segment == "description" {
		mappedDescription = effectiveConnectorRules(catalog, scope)["description"].Field
	}
	params := protocol.DetailParams{ScopeContext: scope.Context, SourceID: task.SourceKey, Number: task.NativeID, Segment: segment}
	read := func(params protocol.DetailParams) (protocol.DetailPage, error) {
		return callWorkbenchConnectorGuarded[protocol.DetailPage](ctx, process, common.ID(), protocol.TaskDetail, params, nil, guard)
	}
	var body protocol.DetailPage
	var inventory *common.WorkbenchTaskFieldInventory
	mapped := mappedDescription != ""
	switch {
	case err != nil:
		// Handle a provider authorization failure at the common boundary below.
	case segment == "field_inventory" || segment == "fields" || segment == "top_fields" || mapped:
		if mapped && page != "" {
			return result, common.Err("INVALID_ARGUMENT", "Mapped description does not accept a page cursor")
		}
		if segment == "top_fields" && len(connector.description.TaskTopFields) == 0 {
			result.Version, result.CapturedAt = version, time.Now().UTC()
			return result, nil
		}
		params.Segment = "fields"
		var chain connectorDetailChain
		var authorized *common.WorkbenchTaskFieldInventory
		chain, authorized, err = readConnectorFieldInventory(read, params, catalog, scope, task, connector.description.TaskTopFields)
		if err == nil {
			allowed := make(map[string]protocol.FieldValue, len(authorized.Originals))
			for _, row := range authorized.Originals {
				allowed[row.ID] = row.Value
			}
			body.Version = chain.pages[0].Version
			switch {
			case segment == "field_inventory":
				inventory = authorized
			case segment == "top_fields":
				result.TopFields = connectorTaskTopFields(connector.description.TaskTopFields, allowed)
			case mapped:
				field, ok := allowed[mappedDescription]
				if !ok || field.Type != protocol.FieldRichText || !protocol.ValidFieldValue(field) {
					err = common.Err("CONFLICT", "Mapped description is unavailable")
				} else {
					body.Items = []protocol.DetailItem{{ID: mappedDescription, Label: "Description", Text: &protocol.RichText{Format: "markdown", Content: field.Value}}}
				}
			default:
				for i := range chain.pages {
					maps.DeleteFunc(chain.pages[i].Fields, func(id string, _ protocol.FieldValue) bool {
						_, ok := allowed[id]
						return !ok
					})
					chain.pages[i].Items = nil
				}
				body, err = selectConnectorDetailPage(chain.pages, binding, cursor)
			}
		}
	default:
		var chain connectorDetailChain
		chain, err = collectConnectorDetail(read, params)
		if err == nil {
			for i := range chain.pages {
				chain.pages[i].Fields = nil
			}
			body, err = selectConnectorDetailPage(chain.pages, binding, cursor)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if currentTask, taskErr := s.WorkbenchTask(id); taskErr == nil && currentTask.SourceVerificationPending {
		return common.WorkbenchTaskDetail{}, pendingConnectorAccess()
	}
	if current, currentProcess, currentErr := s.readableConnectorScope(task.ConnectionID); currentErr != nil ||
		currentProcess != process || current.ConnectionID != scope.ConnectionID ||
		current.AuthGeneration != scope.AuthGeneration || current.ConfigRevision != scope.ConfigRevision ||
		current.MappingRevision != scope.MappingRevision || current.SnapshotVersion != scope.SnapshotVersion {
		return common.WorkbenchTaskDetail{}, common.Err("CONFLICT", "Connector availability changed")
	}
	if err != nil {
		result.TopFields = nil
		if _, ok := errors.AsType[*common.Error](err); ok {
			return result, err
		}
		var problem *protocol.RPCError
		if errors.As(err, &problem) && (problem.Data.Kind == protocol.AuthRequired || problem.Data.Kind == protocol.AccessDenied) {
			level := problem.Data.AffectedLevel
			if problem.Data.Kind == protocol.AuthRequired {
				level = "account"
			}
			revokeErr := store.RevokeWorkbenchTaskDetail(scope, id, version, level)
			if revokeErr == nil {
				s.volatileRevision.Add(1)
			}
			if revokeErr != nil {
				return result, revokeErr
			}
		}
		return result, publicConnectorError(err)
	}
	currentTask, err := s.WorkbenchTask(id)
	if err != nil || currentTask.ConnectionID != task.ConnectionID || currentTask.SourceKey != task.SourceKey ||
		currentTask.TargetVersion != task.TargetVersion {
		return common.WorkbenchTaskDetail{}, common.Err("CONFLICT", "Task changed during detail read")
	}
	for i := range body.Items {
		if body.Items[i].URL != "" {
			target, err := url.Parse(body.Items[i].URL)
			if err != nil || target.Scheme != "https" || target.Hostname() == "" || target.User != nil {
				body.Items[i].URL = ""
			}
		}
	}
	if inventory != nil {
		inventory.LocalLabels = currentTask.WorkbenchLabels
	}
	result.Inventory = inventory
	result.Version, result.Fields, result.Items, result.NextPage = body.Version, body.Fields, body.Items, body.NextPage
	if segment == "fields" {
		result.TopFields = connectorTaskTopFields(connector.description.TaskTopFields, body.Fields)
	}
	result.CapturedAt = time.Now().UTC()
	if err := ctx.Err(); err != nil {
		return common.WorkbenchTaskDetail{}, publicConnectorError(err)
	}
	return result, nil
}

const connectorDetailPageLimit = 16

var detailCursorCipher = sync.OnceValue(func() cipher.AEAD {
	key := make([]byte, 32)
	rand.Read(key)
	block, _ := aes.NewCipher(key)
	sealer, _ := cipher.NewGCMWithRandomNonce(block)
	return sealer
})

type detailCursorBinding struct {
	Profile, Task, Source, Scope, Connection, Connector, Segment string
	Snapshot, Release                                            string
	Authorization, Config, Mapping, ScopeSnapshot                int64
}

type detailCursor struct {
	Fingerprint string
	Index       int
}

func decodeConnectorDetailCursor(binding detailCursorBinding, token string) (detailCursor, error) {
	var cursor detailCursor
	if token == "" {
		return cursor, nil
	}
	sealer := detailCursorCipher()
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if len(token) > 2048 || err != nil || len(raw) <= sealer.Overhead() {
		return cursor, common.Err("INVALID_ARGUMENT", "Invalid task detail cursor")
	}
	aad, _ := json.Marshal(binding)
	payload, err := sealer.Open(nil, nil, raw, aad)
	if err != nil || json.Unmarshal(payload, &cursor) != nil || cursor.Index <= 0 || cursor.Fingerprint == "" {
		return cursor, common.Err("CONFLICT", "Task detail cursor is no longer valid")
	}
	return cursor, nil
}

func selectConnectorDetailPage(pages []protocol.DetailPage, binding detailCursorBinding, cursor detailCursor) (protocol.DetailPage, error) {
	fingerprint := workbenchFingerprint(pages)
	if cursor.Index >= len(pages) || cursor.Fingerprint != "" && cursor.Fingerprint != fingerprint {
		return protocol.DetailPage{}, common.Err("CONFLICT", "Task detail cursor is no longer valid")
	}
	body := pages[cursor.Index]
	body.NextPage = ""
	if cursor.Index+1 < len(pages) {
		aad, _ := json.Marshal(binding)
		payload, _ := json.Marshal(detailCursor{Fingerprint: fingerprint, Index: cursor.Index + 1})
		body.NextPage = base64.RawURLEncoding.EncodeToString(detailCursorCipher().Seal(nil, nil, payload, aad))
	}
	return body, nil
}

type connectorDetailChain struct {
	pages  []protocol.DetailPage
	fields map[string]protocol.FieldValue
}

func readConnectorFieldInventory(read func(protocol.DetailParams) (protocol.DetailPage, error),
	params protocol.DetailParams, catalog protocol.FieldCatalog, scope common.WorkbenchConnectorStoredScope,
	task common.WorkbenchTask, topFields []protocol.TaskTopField) (connectorDetailChain, *common.WorkbenchTaskFieldInventory, error) {
	if scope.Context.EndpointRef == "" || scope.Context.ScopeSchemaVersion <= 0 {
		return connectorDetailChain{}, nil, common.Err("SOURCE_UNAVAILABLE", "Connector field namespace is unavailable")
	}
	chain, err := collectConnectorDetail(read, params)
	if err != nil {
		return connectorDetailChain{}, nil, err
	}

	// Endpoint identity namespaces provider IDs without making credentials or
	// connection IDs part of a saved layout key.
	namespace := sha256.Sum256([]byte(scope.ConnectorID + "\x00" + scope.Context.EndpointRef))
	inventory := &common.WorkbenchTaskFieldInventory{
		Evidence: "live_connector", ConnectorID: scope.ConnectorID, Namespace: hex.EncodeToString(namespace[:]),
		SchemaVersion: scope.Context.ScopeSchemaVersion, SnapshotVersion: task.NativeFields["source_version"],
		AuthorizationGeneration: scope.AuthGeneration, Fields: []common.WorkbenchTaskInventoryField{},
		Common: map[string]protocol.FieldValue{},
	}
	definitions, complete, err := connectorOriginalFieldDefinitions(catalog, chain.fields, topFields)
	if err != nil {
		return connectorDetailChain{}, nil, err
	}
	inventory.Originals = []common.WorkbenchTaskInventoryField{}
	inventory.OriginalsComplete = complete
	rules := make(map[string]protocol.MappingRule, len(catalog.Defaults)+len(scope.Mapping))
	if len(catalog.Fields) > 0 {
		maps.Copy(rules, catalog.Defaults)
		maps.Copy(rules, scope.Mapping)
	}
	seen := make(map[string]bool, len(definitions))
	for _, definition := range definitions {
		if definition.ID == "" || seen[definition.ID] {
			return connectorDetailChain{}, nil, integrations.ErrWorkbenchConnectorProtocol
		}
		seen[definition.ID] = true
		live, confirmed := chain.fields[definition.ID]
		if !confirmed || live.Type != definition.Type || !validInventoryValue(live) {
			continue
		}
		row := common.WorkbenchTaskInventoryField{ID: definition.ID, Label: definition.Label, Value: live}
		var synchronized protocol.FieldValue
		row.Synchronized = json.Unmarshal([]byte(task.NativeFields["native."+definition.ID]), &synchronized) == nil &&
			synchronized.Type == live.Type && validInventoryValue(synchronized)
		blankLabel := strings.TrimSpace(row.Label) == ""
		if blankLabel {
			row.Label = row.ID
		}
		inventory.Originals = append(inventory.Originals, row)
		if !row.Synchronized && (blankLabel || catalog.CatalogStatus == protocol.FieldCatalogUnsupported) {
			continue
		}
		for target, rule := range rules {
			if rule.Field != row.ID || workbenchMappingTypes[target] != live.Type {
				continue
			}
			value := live
			if target == "state" {
				var native string
				if json.Unmarshal(live.Value, &native) != nil || !validWorkbenchState(rule.Values[native]) {
					continue
				}
				value = protocol.Value(protocol.FieldText, rule.Values[native])
			}
			row.CommonFields = append(row.CommonFields, target)
			inventory.Common[target] = value
		}
		slices.Sort(row.CommonFields)
		inventory.Fields = append(inventory.Fields, row)
	}
	byID := func(a, b common.WorkbenchTaskInventoryField) int { return strings.Compare(a.ID, b.ID) }
	slices.SortFunc(inventory.Fields, byID)
	slices.SortFunc(inventory.Originals, byID)
	return chain, inventory, nil
}

// A complete catalog can intentionally withdraw every field. Only an explicit
// unsupported signal transfers catalog authority to the successful live chain.
func connectorOriginalFieldDefinitions(catalog protocol.FieldCatalog, fields map[string]protocol.FieldValue,
	topFields []protocol.TaskTopField) ([]protocol.FieldDefinition, bool, error) {
	switch catalog.CatalogStatus {
	case protocol.FieldCatalogComplete:
		if catalog.Fields == nil {
			return nil, false, integrations.ErrWorkbenchConnectorProtocol
		}
		return catalog.Fields, true, nil
	case protocol.FieldCatalogUnsupported:
		if len(catalog.Fields) > 0 || len(catalog.Defaults) > 0 {
			return nil, false, integrations.ErrWorkbenchConnectorProtocol
		}
		titles := make(map[string]string, len(topFields))
		for _, field := range topFields {
			titles[field.ID] = field.Title
		}
		definitions := make([]protocol.FieldDefinition, 0, len(fields))
		for id, value := range fields {
			if strings.TrimSpace(id) == "" {
				return nil, false, integrations.ErrWorkbenchConnectorProtocol
			}
			definitions = append(definitions, protocol.FieldDefinition{ID: id, Label: titles[id], Type: value.Type})
		}
		return definitions, true, nil
	case "":
		if len(catalog.Fields) > 0 {
			return catalog.Fields, true, nil
		}
		var definitions []protocol.FieldDefinition
		if catalog.Fields != nil {
			// V1 cannot distinguish a placeholder from an intentional empty list.
			// Only independently declared headers can supply eligibility here.
			for _, field := range connectorTaskTopFields(topFields, fields) {
				definitions = append(definitions, protocol.FieldDefinition{
					ID: field.ID, Label: field.Title, Type: field.Value.Type,
				})
			}
		}
		return definitions, false, nil
	default:
		return nil, false, integrations.ErrWorkbenchConnectorProtocol
	}
}

func collectConnectorDetail(read func(protocol.DetailParams) (protocol.DetailPage, error),
	params protocol.DetailParams) (connectorDetailChain, error) {
	chain := connectorDetailChain{fields: make(map[string]protocol.FieldValue)}
	seen := make(map[string]bool)
	items := make(map[string]protocol.DetailItem)
	var version string
	for range connectorDetailPageLimit {
		body, err := read(params)
		if err != nil {
			return connectorDetailChain{}, err
		}
		if body.Version == "" || version != "" && body.Version != version {
			return connectorDetailChain{}, common.Err("CONFLICT", "Connector task detail pages have inconsistent versions")
		}
		version = body.Version
		for id, field := range body.Fields {
			if previous, exists := chain.fields[id]; exists && !protocol.FieldEqual(previous, field) {
				return connectorDetailChain{}, common.Err("CONFLICT", "Connector task detail contains conflicting fields")
			}
			chain.fields[id] = field
		}
		for _, item := range body.Items {
			if previous, exists := items[item.ID]; exists && !reflect.DeepEqual(previous, item) {
				return connectorDetailChain{}, common.Err("CONFLICT", "Connector task detail contains conflicting items")
			}
			items[item.ID] = item
		}
		chain.pages = append(chain.pages, body)
		if body.NextPage == "" {
			return chain, nil
		}
		if seen[body.NextPage] {
			return connectorDetailChain{}, common.Err("SOURCE_UNAVAILABLE", "Connector task detail repeated a page cursor")
		}
		seen[body.NextPage] = true
		params.Page = body.NextPage
	}
	return connectorDetailChain{}, common.Err("SOURCE_UNAVAILABLE", "Connector task detail exceeded the page limit")
}

func validInventoryValue(field protocol.FieldValue) bool {
	if !json.Valid(field.Value) {
		return false
	}
	switch field.Type {
	case protocol.FieldBoolean:
		var value bool
		return json.Unmarshal(field.Value, &value) == nil
	case protocol.FieldDateTime:
		var value time.Time
		return json.Unmarshal(field.Value, &value) == nil
	case protocol.FieldOption, protocol.FieldAccount:
		var value protocol.Option
		return string(field.Value) == "null" || json.Unmarshal(field.Value, &value) == nil && value.ID != ""
	case protocol.FieldOptions:
		var values []protocol.Option
		if json.Unmarshal(field.Value, &values) != nil {
			return false
		}
		for _, value := range values {
			if value.ID == "" {
				return false
			}
		}
		return true
	case protocol.FieldText, protocol.FieldRichText, protocol.FieldDate, protocol.FieldNumber, protocol.FieldAccounts, protocol.FieldLabels:
		return protocol.ValidFieldValue(field)
	default:
		return false
	}
}

func connectorTaskTopFields(declarations []protocol.TaskTopField, fields map[string]protocol.FieldValue) []common.WorkbenchTaskTopField {
	var result []common.WorkbenchTaskTopField
	for _, declaration := range declarations {
		field, ok := fields[declaration.ID]
		if !ok || !json.Valid(field.Value) || string(field.Value) == "null" {
			continue
		}
		switch field.Type {
		case protocol.FieldOption, protocol.FieldAccount, protocol.FieldOptions, protocol.FieldAccounts:
			many := field.Type == protocol.FieldOptions || field.Type == protocol.FieldAccounts
			options := make([]protocol.Option, 1)
			if many {
				if json.Unmarshal(field.Value, &options) != nil {
					continue
				}
			} else if json.Unmarshal(field.Value, &options[0]) != nil {
				continue
			}
			valid := true
			for i := range options {
				if options[i].ID == "" {
					valid = false
					break
				}
				if options[i].Label == "" {
					options[i].Label = options[i].ID
				}
			}
			if !valid {
				continue
			}
			if many {
				field = protocol.Value(field.Type, options)
			} else {
				field = protocol.Value(field.Type, options[0])
			}
		case protocol.FieldBoolean:
			var value bool
			if json.Unmarshal(field.Value, &value) != nil {
				continue
			}
		case protocol.FieldNumber:
			if field.Value[0] != '-' && (field.Value[0] < '0' || field.Value[0] > '9') {
				continue
			}
		case protocol.FieldDateTime:
			var value time.Time
			if json.Unmarshal(field.Value, &value) != nil {
				continue
			}
		default:
			if !protocol.ValidFieldValue(field) {
				continue
			}
		}
		result = append(result, common.WorkbenchTaskTopField{TaskTopField: declaration, Value: field})
	}
	return result
}
