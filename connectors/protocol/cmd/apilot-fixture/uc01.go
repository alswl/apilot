package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
)

type fixtureConfig struct {
	InventoryBarrier  bool   `json:"inventory_barrier"`
	InventoryFixture  bool   `json:"inventory_fixture"`
	CloseBeforeSubmit string `json:"close_before_submit"`
	FullOnlyScope     string `json:"full_only_scope"`
	TemporaryScope    string `json:"temporary_scope"`
	ReadOnlyTask      string `json:"read_only_task"`
	RateLimitedScope  string `json:"rate_limited_scope"`
	PartialScope      string `json:"partial_scope"`
	DetailError       string `json:"detail_error"`
	RemovedField      string `json:"removed_field"`
	WriteResult       string `json:"write_result"`
	RejectWriteTask   string `json:"reject_write_task"`
	LoseWriteTask     string `json:"lose_write_task"`
	LoginDelayMS      int    `json:"login_delay_ms"`
	BrowserURL        string `json:"browser_url"`
	LoginResult       string `json:"login_result"`
	Account           string `json:"account"`
	DeniedScope       string `json:"denied_scope"`
	FailSecondPage    string `json:"fail_second_page"`
	VerificationCase  string `json:"verification_case"`
	ResolveTemporary  string `json:"resolve_temporary"`
	UnverifiedScope   string `json:"unverified_scope"`
	EmptyScope        string `json:"empty_scope"`

	InventoryCatalogStatus protocol.FieldCatalogStatus `json:"inventory_catalog_status"`
	CatalogHiddenField     string                      `json:"catalog_hidden_field"`

	InventoryCatalogEmpty bool `json:"inventory_catalog_empty"`

	InventoryLabel       *string `json:"inventory_label"`
	InventoryHideCatalog bool    `json:"inventory_hide_catalog"`
}

const fixtureEndpoint = "fixture.local"

func fixtureHandler(ctx context.Context, req protocol.Request, notify protocol.Notify) (any, *protocol.RPCError) {
	config := fixtureConfig{LoginDelayMS: 50, Account: "fixture-account"}
	data, err := os.ReadFile(filepath.Join(os.Getenv("APILOT_CONNECTOR_DATA_DIR"), "fixture.json"))
	if (err == nil && json.Unmarshal(data, &config) != nil) || (err != nil && !errors.Is(err, os.ErrNotExist)) {
		return nil, protocol.Problem(protocol.InvalidConfig, "", "Invalid local fixture configuration")
	}
	if fixtureConnectorID != "fixture" || config.VerificationCase != "" {
		file, err := os.OpenFile(filepath.Join(os.Getenv("APILOT_CONNECTOR_DATA_DIR"), "requests.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return nil, protocol.Problem(protocol.Temporary, "", "Fixture request log unavailable")
		}
		err = json.NewEncoder(file).Encode(req)
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			return nil, protocol.Problem(protocol.Temporary, "", "Fixture request log unavailable")
		}
	}
	switch req.Method {
	case protocol.Login:
		var p protocol.LoginParams
		if problem := protocol.DecodeParams(req, &p); problem != nil {
			return nil, problem
		}
		if p.EndpointRef != "" && p.EndpointRef != fixtureEndpoint {
			return nil, protocol.Problem(protocol.InvalidConfig, "endpoint", "Unknown fixture endpoint")
		}
		verification := config.BrowserURL
		if verification == "" {
			verification = "https://localhost:8421/fixture-login"
		}
		target, err := url.Parse(verification)
		if err != nil || target.Scheme != "https" || target.User != nil || target.Path != "/fixture-login" ||
			(target.Hostname() != "localhost" && !net.ParseIP(target.Hostname()).IsLoopback()) {
			return nil, protocol.Problem(protocol.InvalidConfig, "", "Fixture verification URL must use loopback HTTPS")
		}
		if config.LoginResult == "manual" {
			if !validApprovalID(req.ID) {
				return nil, protocol.Problem(protocol.InvalidConfig, "", "Fixture approval request ID is invalid")
			}
			dir := os.Getenv("APILOT_CONNECTOR_DATA_DIR")
			pending := filepath.Join(dir, "pending-"+req.ID)
			if err := os.WriteFile(pending, nil, 0600); err != nil {
				return nil, protocol.Problem(protocol.Temporary, "account", "Fixture login is unavailable")
			}
			defer os.Remove(pending)
			approval := filepath.Join(dir, "approved-"+req.ID)
			defer os.Remove(approval)
			target.RawQuery = url.Values{"id": {req.ID}}.Encode()
			if err := notify("open_browser", protocol.BrowserNotification{RequestID: req.ID, URL: target.String(), UserCode: "FIXT-URE1"}); err != nil {
				return nil, protocol.Problem(protocol.Temporary, "account", "Login notification failed")
			}
			tick := time.NewTicker(50 * time.Millisecond)
			defer tick.Stop()
			for {
				if _, err := os.Stat(approval); err == nil {
					break
				}
				select {
				case <-ctx.Done():
					return nil, protocol.Problem(protocol.Temporary, "account", "Fixture login interrupted")
				case <-tick.C:
				}
			}
		} else if err := notify("open_browser", protocol.BrowserNotification{RequestID: req.ID, URL: target.String(), UserCode: "FIXT-URE1"}); err != nil {
			return nil, protocol.Problem(protocol.Temporary, "", "Login notification failed")
		}
		timer := time.NewTimer(time.Duration(config.LoginDelayMS) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, protocol.Problem(protocol.Temporary, "account", "Fixture login interrupted")
		case <-timer.C:
		}
		switch config.LoginResult {
		case "expired":
			return nil, protocol.ExpiredAuthorization("Fixture authorization expired")
		case "denied":
			return nil, protocol.Problem(protocol.AccessDenied, "account", "Fixture authorization declined")
		}
		if p.AccountRef != "" && p.AccountRef != config.Account {
			return nil, protocol.Problem(protocol.AccessDenied, "account", "Original fixture account is required")
		}
		return protocol.Account{AccountRef: config.Account, EndpointRef: fixtureEndpoint, DisplayName: "Fixture Account"}, nil
	case protocol.Options:
		var p protocol.OptionsParams
		if problem := protocol.DecodeParams(req, &p); problem != nil {
			return nil, problem
		}
		if problem := config.checkAccount(p.AccountRef, p.EndpointRef); problem != nil {
			return nil, problem
		}
		if p.Field != "project" {
			return nil, protocol.Problem(protocol.InvalidConfig, "scope", "Unknown fixture option field")
		}
		result := protocol.ConfigOptions{Items: []protocol.ConfigOption{}}
		switch {
		case p.Search != "":
			for _, name := range []string{"PAY", "OPS"} {
				if strings.Contains(name, strings.ToUpper(p.Search)) {
					result.Items = append(result.Items, protocol.ConfigOption{Value: name, Label: name})
				}
			}
		case p.Page == "":
			result.Items = append(result.Items, protocol.ConfigOption{Value: "PAY", Label: "PAY"})
			result.NextPage = "ops"
		case p.Page == "ops":
			result.Items = append(result.Items, protocol.ConfigOption{Value: "OPS", Label: "OPS"})
		default:
			return nil, protocol.Problem(protocol.InvalidConfig, "scope", "Unknown fixture option page")
		}
		return result, nil
	case protocol.Validate:
		var p protocol.ValidateParams
		if problem := protocol.DecodeParams(req, &p); problem != nil {
			return nil, problem
		}
		if problem := config.checkAccount(p.AccountRef, p.EndpointRef); problem != nil {
			return nil, problem
		}
		var scope struct {
			Project string `json:"project"`
		}
		var endpointConfig map[string]json.RawMessage
		if json.Unmarshal(p.EndpointConfig, &endpointConfig) != nil || endpointConfig == nil || len(endpointConfig) != 0 ||
			(p.Mode != "static" && p.Mode != "access") ||
			json.Unmarshal(p.ScopeConfig, &scope) != nil || (scope.Project != "PAY" && scope.Project != "OPS") || p.ScopeSchemaVersion != 1 || p.EndpointSchemaVersion != 1 {
			return nil, protocol.Problem(protocol.InvalidConfig, "scope", "Choose PAY or OPS")
		}
		return protocol.ValidatedScope{ScopeRef: scope.Project, EndpointRef: fixtureEndpoint, Label: scope.Project}, nil
	case protocol.EditMetadata:
		var p protocol.DetailParams
		if err := protocol.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		if err := config.checkScope(p.ScopeContext); err != nil {
			return nil, err
		}
		if p.SourceID == "" && config.WriteResult == "late_create" {
			meta := fixtureEditMetadata(fixtureRecord(p.ScopeRef, "2", nil))
			meta.Create = true
			return meta, nil
		}
		if p.SourceID == "" {
			return protocol.EditMetadataResult{Fields: []protocol.FieldDefinition{}, Actions: []protocol.StateAction{}}, nil
		}
		if p.SourceID != "1" && p.SourceID != "2" {
			return nil, protocol.Problem(protocol.AccessDenied, "object", "Fixture task unavailable")
		}
		if config.ReadOnlyTask == p.ScopeRef+"-"+p.SourceID {
			return protocol.EditMetadataResult{Fields: []protocol.FieldDefinition{}, Actions: []protocol.StateAction{}}, nil
		}
		record := fixtureCurrent(p.ScopeRef, p.SourceID)
		if config.CloseBeforeSubmit == p.ScopeRef+"-"+p.SourceID {
			record.State, record.StateID, record.StateLabel, record.SourceVersion = "done", "closed", "Closed", "changed-before-submit"
		}
		meta := protocol.ConnectorEditMetadataResult{EditMetadataResult: fixtureEditMetadata(record)}
		meta.Observation = &protocol.DetailPage{Version: record.SourceVersion, Fields: map[string]protocol.FieldValue{
			"state": protocol.Value(protocol.FieldText, record.StateID),
		}}
		return meta, nil
	case protocol.Mutate, protocol.Reconcile:
		var p protocol.MutationParams
		if err := protocol.DecodeParams(req, &p); err != nil {
			return nil, err
		}
		if req.Method == protocol.Mutate && config.WriteResult == "late_create" && len(p.Create) != 0 {
			return config.lateCreate(ctx, p, notify)
		}
		return config.mutation(ctx, p, req.Method == protocol.Reconcile)
	case protocol.FieldsDescribe:
		var p protocol.ScopeContext
		if problem := protocol.DecodeParams(req, &p); problem != nil {
			return nil, problem
		}
		if problem := config.checkScope(p); problem != nil {
			return nil, problem
		}
		if config.InventoryCatalogEmpty {
			return protocol.FieldCatalog{CatalogStatus: config.InventoryCatalogStatus, Fields: []protocol.FieldDefinition{}}, nil
		}
		catalog := fixtureCatalog()
		catalog.CatalogStatus = config.InventoryCatalogStatus
		if config.InventoryFixture {
			catalog.Fields = append(catalog.Fields, fixtureInventoryDefinitions(config.InventoryLabel)...)
			if config.InventoryHideCatalog {
				catalog.Fields = slices.DeleteFunc(catalog.Fields, func(f protocol.FieldDefinition) bool { return f.ID == "inventory_note" })
			}
		}
		if config.CatalogHiddenField != "" {
			catalog.Fields = slices.DeleteFunc(catalog.Fields, func(f protocol.FieldDefinition) bool { return f.ID == config.CatalogHiddenField })
		}
		if config.RemovedField != "" {
			catalog.Fields = slices.DeleteFunc(catalog.Fields, func(f protocol.FieldDefinition) bool { return f.ID == config.RemovedField })
			for id, rule := range catalog.Defaults {
				if rule.Field == config.RemovedField {
					delete(catalog.Defaults, id)
				}
			}
		}
		return catalog, nil
	case protocol.TaskDetail:
		var p protocol.DetailParams
		if problem := protocol.DecodeParams(req, &p); problem != nil {
			return nil, problem
		}
		if config.InventoryBarrier && p.Segment == "fields" {
			dir := os.Getenv("APILOT_CONNECTOR_DATA_DIR")
			if err := os.WriteFile(filepath.Join(dir, "inventory-entered"), nil, 0600); err != nil {
				return nil, protocol.Problem(protocol.Temporary, "", "Fixture barrier unavailable")
			}
			for {
				if _, err := os.Stat(filepath.Join(dir, "inventory-release")); err == nil {
					break
				}
				select {
				case <-ctx.Done():
					return nil, protocol.Problem(protocol.Temporary, "", "Fixture barrier cancelled")
				case <-time.After(10 * time.Millisecond):
				}
			}
		}
		return config.detail(p)
	case protocol.Sync:
		var p protocol.SyncParams
		if problem := protocol.DecodeParams(req, &p); problem != nil {
			return nil, problem
		}
		return config.sync(p)
	case protocol.Resolve:
		var p protocol.ResolveParams
		if problem := protocol.DecodeParams(req, &p); problem != nil {
			return nil, problem
		}
		if problem := config.checkScope(p.ScopeContext); problem != nil {
			return nil, problem
		}
		if p.ScopeRef == "PAY" && config.VerificationCase == "auth_resolve" {
			return nil, protocol.Problem(protocol.AuthRequired, "account", "Fixture authorization expired during resolve")
		}
		if p.ScopeRef == config.ResolveTemporary {
			return nil, protocol.Problem(protocol.Temporary, "scope", "Fixture resolve interrupted")
		}
		result := protocol.ResolveResult{Items: []protocol.Resolution{}, Usage: protocol.Usage{Requests: 1}}
		for _, id := range p.SourceIDs {
			resolved := protocol.Resolution{SourceID: id, Status: "out_of_scope"}
			if p.ScopeRef == config.UnverifiedScope {
				resolved.Status = "unverified"
			}
			if p.ScopeRef != config.EmptyScope && (id == "1" || id == "2") {
				record := fixtureSyncRecord(p.ScopeRef, id, p.Fields)
				config.addInventoryFields(&record, p.ScopeContext)
				resolved.Status, resolved.Record = "present", &record
				result.Usage.Received++
			}
			if p.ScopeRef == "PAY" && id == "2" {
				switch config.VerificationCase {
				case "pending", "selective":
					resolved.Status, resolved.Record = "unverified", nil
				case "deleted", "out_of_scope", "access_denied":
					resolved.Status, resolved.Record = config.VerificationCase, nil
				case "invalid":
					continue
				}
			}
			result.Items = append(result.Items, resolved)
		}
		return result, nil
	default:
		return nil, protocol.Problem(protocol.Unsupported, "", "Method not supported")
	}
}

func (c fixtureConfig) checkAccount(account, endpoint string) *protocol.RPCError {
	allowedAccount := account == c.Account || c.InventoryFixture && (account == "inventory-a" || account == "inventory-b")
	if !allowedAccount || endpoint != fixtureEndpoint {
		return protocol.Problem(protocol.AuthRequired, "account", "Fixture authorization is unavailable")
	}
	return nil
}

func (c fixtureConfig) checkScope(p protocol.ScopeContext) *protocol.RPCError {
	if problem := c.checkAccount(p.AccountRef, p.EndpointRef); problem != nil {
		return problem
	}
	knownScope := p.ScopeRef == "PAY" || p.ScopeRef == "OPS"
	if fixtureScopeMode != "" {
		knownScope = p.ScopeRef == "alpha" || p.ScopeRef == "beta"
	}
	if !knownScope {
		return protocol.Problem(protocol.InvalidConfig, "scope", "Unknown fixture scope")
	}
	if p.ScopeRef == c.DeniedScope {
		return protocol.Problem(protocol.AccessDenied, "scope", "Fixture scope access revoked")
	}
	return nil
}

func (c fixtureConfig) sync(p protocol.SyncParams) (any, *protocol.RPCError) {
	if problem := c.checkScope(p.ScopeContext); problem != nil {
		problem.Data.Usage = &protocol.Usage{Requests: 1}
		return nil, problem
	}
	if p.ScopeRef == c.TemporaryScope {
		return nil, protocol.Problem(protocol.Temporary, "account", "Fixture OAuth temporarily unavailable")
	}
	if (fixtureConnectorID != "fixture" || p.ScopeRef == c.FullOnlyScope) && p.Mode == "delta" {
		return nil, protocol.Problem(protocol.Unsupported, "scope", "Fixture supports only full sync")
	}
	if p.ScopeRef == c.RateLimitedScope {
		retry := time.Now().UTC().Add(30 * time.Second)
		problem := protocol.Problem(protocol.RateLimited, "scope", "Fixture scope rate limited")
		problem.Data.RetryAt = &retry
		problem.Data.RateLimitBucket = "fixture-read"
		problem.Data.Usage = &protocol.Usage{Requests: 1, RateLimits: 1}
		return nil, problem
	}
	if p.ScopeRef == c.PartialScope && p.Page != "" {
		return nil, protocol.Problem(protocol.Temporary, "scope", "Fixture read interrupted without complete usage")
	}
	if p.Mode != "full" && p.Mode != "delta" {
		return nil, protocol.Problem(protocol.InvalidConfig, "scope", "Unknown fixture sync mode")
	}
	checkpoint := "checkpoint-" + p.ScopeRef
	watermark := time.Now().UTC()
	var previous time.Time
	if p.Mode == "delta" {
		switch {
		case p.Checkpoint == checkpoint:
		case strings.HasPrefix(p.Checkpoint, checkpoint+"@"):
			parsed, err := time.Parse(time.RFC3339Nano, strings.TrimPrefix(p.Checkpoint, checkpoint+"@"))
			if err != nil {
				return nil, protocol.Problem(protocol.InvalidCheckpoint, "scope", "Fixture checkpoint is invalid")
			}
			previous = parsed
		default:
			return nil, protocol.Problem(protocol.InvalidCheckpoint, "scope", "Fixture checkpoint is invalid")
		}
	}
	usage := protocol.Usage{Requests: 1, Pages: 1}
	result := protocol.SyncPage{Records: []protocol.SourceRecord{}, Coverage: p.Mode, NextCheckpoint: checkpoint + "@" + watermark.Format(time.RFC3339Nano), Usage: usage}
	if p.ScopeRef == c.EmptyScope {
		if p.ScopeRef == c.FullOnlyScope {
			result.NextCheckpoint = ""
		}
		return result, nil
	}
	switch {
	case p.Mode == "delta":
		for _, id := range []string{"1", "2"} {
			record := c.syncRecord(p, id)
			if record.SourceVersion != "v1" && record.UpdatedAt.After(previous) && !record.UpdatedAt.After(watermark) {
				result.Records = append(result.Records, record)
			}
		}
	case p.Page == "":
		result.Records = append(result.Records, c.syncRecord(p, "1"))
		result.NextPage, result.Coverage, result.NextCheckpoint = "second@"+watermark.Format(time.RFC3339Nano), "", ""
	case strings.HasPrefix(p.Page, "second@"):
		from, err := time.Parse(time.RFC3339Nano, strings.TrimPrefix(p.Page, "second@"))
		if err != nil {
			return nil, protocol.Problem(protocol.InvalidConfig, "scope", "Unknown fixture sync page")
		}
		if p.ScopeRef == c.FailSecondPage {
			problem := protocol.Problem(protocol.Temporary, "scope", "Fixture page temporarily unavailable")
			problem.Data.Usage = &usage
			return nil, problem
		}
		result.NextCheckpoint = checkpoint + "@" + from.Format(time.RFC3339Nano)
		switch {
		case p.ScopeRef == "PAY" && c.VerificationCase == "selective":
			result.Records = append(result.Records, c.syncRecord(p, "3"))
		case p.ScopeRef == "PAY" && slices.Contains([]string{"pending", "deleted", "out_of_scope", "access_denied", "invalid", "auth_resolve", "present"}, c.VerificationCase):
		default:
			result.Records = append(result.Records, c.syncRecord(p, "2"))
		}
	default:
		return nil, protocol.Problem(protocol.InvalidConfig, "scope", "Unknown fixture sync page")
	}
	if p.ScopeRef == c.FullOnlyScope {
		result.NextCheckpoint = ""
	}
	result.Usage.Received = len(result.Records)
	return result, nil
}

func fixtureRecord(scope, id string, fields []string) protocol.SourceRecord {
	record := protocol.SourceRecord{
		SourceID: id, SourceVersion: "v1", Number: scope + "-" + id, Title: fmt.Sprintf("%s task %s", scope, id),
		State: "open", StateID: "todo", StateLabel: "To do", UpdatedAt: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC),
	}
	record.Fields = map[string]protocol.FieldValue{
		"title":       protocol.Value(protocol.FieldText, record.Title),
		"description": protocol.Value(protocol.FieldRichText, "Fixture task **description**"),
		"notes":       protocol.Value(protocol.FieldRichText, "Alternate description"),
		"assignees":   protocol.Value(protocol.FieldAccounts, []protocol.Option{{ID: "alice", Label: "Alice"}}),
		"priority":    protocol.Value(protocol.FieldNumber, 2),
		"due_date":    protocol.Value(protocol.FieldDate, nil),
		"promised":    protocol.Value(protocol.FieldDate, "2026-12-01"),
		"labels":      protocol.Value(protocol.FieldLabels, []string{"fixture"}),
		"status":      protocol.Value(protocol.FieldText, "todo"),
	}
	if id == "1" {
		record.Fields["due_date"] = protocol.Value(protocol.FieldDate, "2026-12-15")
	}
	if len(fields) > 0 {
		for key := range record.Fields {
			if key == "status" || key == "title" {
				continue
			}
			if !slices.Contains(fields, key) {
				delete(record.Fields, key)
			}
		}
	}
	return record
}

func fixtureSyncRecord(scope, id string, fields []string) protocol.SourceRecord {
	record := fixtureCurrent(scope, id)
	if len(fields) > 0 {
		for key := range record.Fields {
			if key != "status" && key != "title" && !slices.Contains(fields, key) {
				delete(record.Fields, key)
			}
		}
	}
	return record
}

func (c fixtureConfig) syncRecord(p protocol.SyncParams, id string) protocol.SourceRecord {
	record := fixtureSyncRecord(p.ScopeRef, id, p.Fields)
	c.addInventoryFields(&record, p.ScopeContext)
	if p.ScopeRef == "PAY" && c.VerificationCase == "selective" && id == "1" {
		record.Title = "A updated"
		record.SourceVersion = "v209"
		record.Fields["title"] = protocol.Value(protocol.FieldText, record.Title)
	}
	return record
}
