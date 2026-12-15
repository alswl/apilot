package workbench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"strings"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo"
)

// Only the explicit development scenario selects this simulated caller.
type devDelegationScenario struct {
	config common.WorkbenchBYOKStatus
	result common.WorkbenchAgentControlResult
	state  string
	writes int
	next   int
}

const delegationScenario = "workbench-delegation"
const scenarioTaskID = "synthetic-obsidian-task"

func newDevDelegationScenario() *mockup {
	m := newFramework()
	m.devDelegation = &devDelegationScenario{state: "open"}
	m.connectionsData = []connection{{ID: "synthetic-vault", Name: "Synthetic Obsidian", SourceKind: obsidianTasks, Status: "同步正常", Writable: true}}
	m.objects = []sourceObject{{ID: scenarioTaskID, ConnectionID: "synthetic-vault", Kind: obsidianTasks, Title: "Synthetic acceptance task", State: "open", Mode: "mock"}}
	m.page = tasksPage
	m.openTask(0)
	m.showDelegation(m.objects[0])
	return m
}

func (f *devDelegationScenario) updateTask(m *mockup) {
	m.objects[0].State = f.state
}

func (f *devDelegationScenario) Call(method string, input any) (json.RawMessage, error) {
	switch method {
	case "workbench.byok.status":
		return json.Marshal(f.config)
	case "workbench.byok.clear":
		f.config = common.WorkbenchBYOKStatus{State: "unconfigured"}
		return json.Marshal(f.config)
	case "workbench.byok.save":
		in := input.(common.WorkbenchBYOKConfigInput)
		f.config = common.WorkbenchBYOKStatus{State: "configured", Provider: in.Provider, Endpoint: in.Endpoint, Model: in.Model, TokenLimitField: in.TokenLimitField}
		return json.Marshal(f.config)
	case "workbench.agent.create":
		return json.Marshal(map[string]string{"id": "synthetic-delegation"})
	case "workbench.byok.start":
		return json.Marshal(f.start(input.(common.WorkbenchBYOKRunInput)))
	case "workbench.byok.run":
		return json.Marshal(f.config.LatestRun)
	case "workbench.agent.show", "workbench.agent.reconcile":
		return json.Marshal(f.result)
	case "workbench.agent.decide":
		body := input.(delegationProposalInput).Body.(map[string]any)
		if body["digest"] != f.result.Proposal.Digest || f.result.Proposal.Status != "review" {
			return nil, common.Err("CONFLICT", "Scenario review changed")
		}
		if body["approve"] == true {
			f.result.Proposal.Decision = "host_confirmed"
			f.apply()
		} else {
			f.result.Proposal.Status = "cancelled"
		}
		return json.Marshal(f.result)
	case "workbench.agent.revise":
		f.result.Proposal.ReviewStale = false
		f.result.Proposal.Revision++
		f.result.Proposal.Digest += "-revised"
		return json.Marshal(f.result)
	case "workbench.agent.recover":
		f.propose(f.result.Proposal.Items[0].Before)
		return json.Marshal(f.result)
	default:
		return nil, common.Err("INVALID_ARGUMENT", "Unknown scenario method")
	}
}

func (f *devDelegationScenario) start(input common.WorkbenchBYOKRunInput) common.WorkbenchBYOKRun {
	f.next++
	run := common.WorkbenchBYOKRun{ID: fmt.Sprintf("run-%d", f.next), Status: "succeeded"}
	if input.Purpose == "connection_check" && f.config.Model == "fixture-rejected" {
		run.Status, run.Code = "failed", "credential_invalid"
		run.Reply = "synthetic-private-diagnostic"
	}
	if input.Purpose == "short_intent" {
		run.Audit = &common.WorkbenchIntentAudit{Provider: f.config.Provider, ObservedState: f.state, SourceFields: []string{"state"}}
		var desired string
		switch strings.TrimSpace(input.Intent) {
		case "Complete this task.", "The work is finished; update this task.", "请完成这项任务。":
			desired = "done"
		case "Please reopen this task.", "请重开这项任务。":
			desired = "open"
		}
		if desired == "" || desired == f.state {
			run.Status = "needs_input"
			run.Audit = nil
			run.Question = &common.WorkbenchIntentQuestion{Options: []string{"complete", "reopen"}}
		} else {
			f.propose(desired)
			run.ProposalID = f.result.Proposal.ID
			if f.writes == 0 {
				f.apply()
			}
		}
	}
	f.config.LatestRun = &run
	return run
}

func (f *devDelegationScenario) propose(state string) {
	f.next++
	id := fmt.Sprintf("proposal-%d", f.next)
	impact := "low"
	if f.writes != 0 {
		impact = "high"
	}
	f.result = common.WorkbenchAgentControlResult{
		Proposal: common.WorkbenchAgentControlProposal{
			ID: id, Revision: 1, Digest: id, Status: "review", Impact: impact, CumulativeWrites: f.writes + 1,
			ExpiresAt: time.Now().Add(5 * time.Minute),
			Items: []common.WorkbenchAgentControlItem{{
				Action:       common.WorkbenchAgentStateAction{ObjectID: scenarioTaskID, State: state},
				ConnectionID: "synthetic-vault", Before: f.state, RequestID: id, Reversible: true,
			}},
		},
	}
}

func (f *devDelegationScenario) apply() {
	f.writes++
	item := f.result.Proposal.Items[0]
	f.state = item.Action.State
	f.result.Proposal.Status = "submitted"
	f.result.Outcomes = []common.WorkbenchAgentControlOutcome{{RequestID: item.RequestID, Status: "succeeded"}}
}

func runDevDelegationScenario() error {
	m := newDevDelegationScenario()
	language := os.Getenv("APILOT_DEV_LANGUAGE")
	dir := os.Getenv("APILOT_DEV_CAPTURE")
	if dir == "" {
		return runWorkspace(m, "", "", language)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	m.useAdaptiveLayout()
	return runWorkspaceWindow(m, "", language, func() error { return m.captureDevDelegation(dir) })
}

func (m *mockup) captureDevDelegation(dir string) error {
	for _, size := range [][2]int{{1190, 730}, {860, 580}, {680, 580}} {
		for _, stage := range []string{"provider", "clarify", "review", "result"} {
			ready := make(chan struct{})
			mygo.RunOnMain(func() {
				defer close(ready)
				m.win.SetSize(size[0], size[1])
				m.layout.detailExpanded = size[0] < 900
				d := &m.delegation
				f := m.devDelegation
				f.state, f.writes = "open", 0
				f.config = common.WorkbenchBYOKStatus{State: "configured", Provider: "Fixture Provider", Endpoint: "https://provider.example/v1", Model: "fixture-model"}
				m.objects[0].State = "open"
				s := &taskDelegation{intent: "Update this task."}
				d.tasks[scenarioTaskID] = s
				d.provider = f.config
				if stage == "provider" {
					d.settingsLoaded = false
					m.openProviderSettings()
				} else {
					if m.preferences != nil && !m.preferences.IsDestroyed() {
						m.preferences.Close()
					}
					if stage != "clarify" {
						s.intent = "Complete this task."
					}
					m.startShortIntent(m.objects[0], s)
					if stage == "review" || stage == "result" {
						s.intent = "Please reopen this task."
						m.startShortIntent(m.objects[0], s)
						if stage == "result" {
							p := s.result.Proposal
							m.actOnDelegation(s, "workbench.agent.decide", map[string]any{"digest": p.Digest, "approve": true})
						}
					}
				}
				m.win.Invalidate()
			})
			<-ready
			time.Sleep(220 * time.Millisecond)
			window := m.win
			if stage == "provider" {
				window = m.preferences
			}
			png, err := window.CapturePage()
			if err != nil {
				return err
			}
			name := fmt.Sprintf("%dx%d-%s.png", size[0], size[1], stage)
			if err := os.WriteFile(filepath.Join(dir, name), png, 0600); err != nil {
				return err
			}
		}
	}
	return nil
}
