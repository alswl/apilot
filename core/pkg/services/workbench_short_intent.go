package services

import (
	"context"
	"strings"
	"unicode"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

func (intent workbenchBYOKIntent) actionQuestion(question, chineseQuestion string) *common.WorkbenchIntentQuestion {
	if intent.shortIntentChinese {
		return &common.WorkbenchIntentQuestion{Question: chineseQuestion, Options: []string{"完成选中的任务", "重开选中的任务", "取消"}}
	}
	return &common.WorkbenchIntentQuestion{Question: question, Options: []string{"Complete the selected task", "Reopen the selected task", "Cancel"}}
}

func setWorkbenchIntentQuestion(run *common.WorkbenchBYOKRun, question *common.WorkbenchIntentQuestion) {
	run.Status, run.Code, run.Question = "needs_input", "intent_clarification", question
}

func (s *Service) prepareWorkbenchShortIntent(input common.WorkbenchBYOKRunInput) (workbenchBYOKIntent, error) {
	state := workbenchIntentState(input.Intent)
	intent := workbenchBYOKIntent{input: input, shortIntentState: state,
		shortIntentChinese: strings.ContainsFunc(input.Intent, func(r rune) bool { return unicode.Is(unicode.Han, r) })}
	intent.input.Intent = ""
	switch {
	case input.DelegationID == "" || input.ObjectID == "":
		intent.question = &common.WorkbenchIntentQuestion{Question: "Which authorized Obsidian task should this intent apply to?", Options: []string{"Select one authorized task", "Cancel"}}
	case state == "":
		intent.question = intent.actionQuestion("Should the task be completed or reopened?", "要完成还是重开选中的任务？")
	default:
		facts, err := s.byokTaskFacts(input)
		if err != nil {
			switch common.ProtocolError(err).Code {
			case "STALE_REVISION", "NOT_FOUND":
				intent.question = &common.WorkbenchIntentQuestion{Question: "What is the task's current verified state?", Options: []string{"Refresh the selected task", "Select one authorized task", "Cancel"}}
				return intent, nil
			default:
				return intent, err
			}
		}
		intent.facts = facts
	}
	return intent, nil
}

func (s *Service) finishWorkbenchShortIntent(ctx context.Context, run *common.WorkbenchBYOKRun, output string, intent workbenchBYOKIntent) {
	var state string
	switch output {
	case "complete":
		state = "done"
	case "reopen":
		state = "open"
	case "clarify":
		setWorkbenchIntentQuestion(run, intent.actionQuestion("The proposed action is unclear. What should happen to the task?", "暂无法确定动作。要完成还是重开选中的任务？"))
		return
	default:
		run.Code = string(integrations.BYOKInvalidResponse)
		return
	}
	if state != intent.shortIntentState || state == intent.facts.State {
		setWorkbenchIntentQuestion(run, intent.actionQuestion("The proposed action conflicts with the stated intent. Which action is intended?", "模型提议与原意冲突。要完成还是重开选中的任务？"))
		return
	}
	current, err := s.byokTaskFacts(intent.input)
	if err != nil || current != intent.facts {
		setWorkbenchIntentQuestion(run, &common.WorkbenchIntentQuestion{Question: "The task facts or access changed during inference. What should be reviewed?", Options: []string{"Refresh the selected task", "Select one authorized task", "Cancel"}})
		return
	}
	id := "byok-" + run.ID
	boundary := &agentControlIntentBoundary{connectionID: current.ConnectionID, targetVersion: current.targetVersion, connectionVersion: current.connectionVersion, audit: run.Audit}
	actions := []common.WorkbenchAgentStateAction{{ObjectID: intent.input.ObjectID, State: state}}
	_, err = s.proposeWorkbenchAgentControl(ctx, intent.input.DelegationID, id, actions, "", false, "Interpreted short intent", boundary)
	if err != nil {
		if common.ProtocolError(err).Code == "STALE_REVISION" {
			setWorkbenchIntentQuestion(run, &common.WorkbenchIntentQuestion{Question: "The source changed before operation review.", Options: []string{"Refresh the selected task", "Cancel"}})
			return
		}
		run.Code = "proposal_rejected"
		return
	}
	run.Status, run.ProposalID = "succeeded", id
}
